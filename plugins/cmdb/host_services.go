package cmdb

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"gorm.io/gorm"
)

// HostService 单机 / 本地服务发现与关联资产
type HostService struct {
	BaseModel
	HostID         string     `gorm:"size:36;index;uniqueIndex:idx_host_service_uniq" json:"host_id"`
	Host           *Host      `gorm:"foreignKey:HostID" json:"host,omitempty"`
	HostName       string     `gorm:"size:128" json:"host_name"`
	HostIP         string     `gorm:"size:64;index" json:"host_ip"`
	Name           string     `gorm:"size:128;uniqueIndex:idx_host_service_uniq" json:"name"`
	ServiceType    string     `gorm:"size:32;index" json:"service_type"` // service, gateway, database, cache, mq, container, system
	Source         string     `gorm:"size:32" json:"source"`             // listen_port, docker, manual
	Protocol       string     `gorm:"size:16;default:tcp" json:"protocol"`
	ListenAddr     string     `gorm:"size:64" json:"listen_addr"`
	Port           int        `gorm:"uniqueIndex:idx_host_service_uniq" json:"port"`
	PID            int        `json:"pid"`
	ProcessName    string     `gorm:"size:128" json:"process_name"`
	CommandLine    string     `gorm:"size:512" json:"command_line"`
	Status         string     `gorm:"size:32;default:running" json:"status"` // running, stopped
	Project        string     `gorm:"size:128;index" json:"project"`
	Environment    string     `gorm:"size:32" json:"environment"`
	LinkedApp      string     `gorm:"size:128" json:"linked_app"`
	LinkedTargets  string     `gorm:"type:text" json:"linked_targets"` // JSON []HostServiceLink
	TopologyNodeID string     `gorm:"size:36;index" json:"topology_node_id"`
	Remark         string     `gorm:"size:512" json:"remark"`
	DiscoveredAt   *time.Time `json:"discovered_at,omitempty"`
}

// HostServiceLink 服务关联的上下游目标（另一台主机服务、数据库、云资源等）
type HostServiceLink struct {
	Type     string `json:"type"`     // host_service | database | cloud_resource | custom
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	Protocol string `json:"protocol,omitempty"`
	Port     int    `json:"port,omitempty"`
	Auto     bool   `json:"auto,omitempty"` // 是否由活跃 TCP 连接自动发现
}

var (
	javaJarRe       = regexp.MustCompile(`(?i)([a-zA-Z0-9._-]+)\.jar\b`)
	catalinaBaseRe  = regexp.MustCompile(`-Dcatalina\.(?:base|home)=([^\s]+)`)
	springAppNameRe = regexp.MustCompile(`--spring\.application\.name=([^\s]+)`)
	dockerPortRe    = regexp.MustCompile(`(?:[\d.]+:)?(\d+)->(\d+)/(\w+)`)
)

// 忽略纯系统底层守护进程，避免污染业务服务发现列表
var ignoredLocalServiceProcs = map[string]bool{
	"sshd":             true,
	"rpcbind":          true,
	"rpc.statd":        true,
	"master":           true,
	"qmgr":             true,
	"dhclient":         true,
	"ntpd":             true,
	"chronyd":          true,
	"cupsd":            true,
	"avahi-daemon":     true,
	"systemd-resolved": true,
	"systemd-timesyn":  true,
	"aliyun-service":   true,
	"AliYunDun":        true,
	"AliYunDunUpdate":  true,
	"aegis_cli":        true,
	"argusagent":       true,
}

const hostServiceDiscoveryScript = `#!/bin/sh
if command -v ss >/dev/null 2>&1; then
  ss -tlpn 2>/dev/null | awk 'NR>1 {
    addr=$4; proc=$0;
    pid=""; pname="";
    if (match(proc, /pid=[0-9]+/)) {
      pid=substr(proc, RSTART+4, RLENGTH-4);
    }
    if (match(proc, /\(\("[^"]+"/)) {
      pname=substr(proc, RSTART+3, RLENGTH-4);
    }
    print "RAW_LISTEN|" addr "|" pid "|" pname
  }'
elif command -v netstat >/dev/null 2>&1; then
  netstat -tlpn 2>/dev/null | awk 'NR>2 && $1 ~ /^tcp/ {
    addr=$4; pp=$7;
    split(pp, a, "/");
    pid=a[1]; pname=a[2];
    if (pid == "-") pid="";
    print "RAW_LISTEN|" addr "|" pid "|" pname
  }'
fi | while IFS='|' read -r tag addr pid pname; do
  [ -z "$addr" ] && continue
  port="${addr##*:}"
  laddr="${addr%:*}"
  [ -z "$port" ] && continue
  case "$port" in *[!0-9]*) continue ;; esac
  cmd=""
  if [ -n "$pid" ] && [ -r "/proc/$pid/cmdline" ]; then
    cmd="$(tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null | tr '|' ' ' | cut -c1-320)"
  fi
  if [ -z "$pname" ] && [ -n "$pid" ] && [ -r "/proc/$pid/comm" ]; then
    pname="$(cat "/proc/$pid/comm" 2>/dev/null | tr -d '\r\n')"
  fi
  printf 'SVC|%s|%s|%s|%s|%s\n' "$laddr" "$port" "$pid" "$pname" "$cmd"
done

if command -v docker >/dev/null 2>&1; then
  docker ps --format 'DOCKER|{{.Names}}|{{.Image}}|{{.Ports}}|{{.Status}}' 2>/dev/null || true
fi

if command -v ss >/dev/null 2>&1; then
  ss -tnp state established 2>/dev/null | awk 'NR>1 {
    peer=$4; proc=$0;
    pid=""; pname="";
    if (match(proc, /pid=[0-9]+/)) pid=substr(proc, RSTART+4, RLENGTH-4);
    if (match(proc, /\(\("[^"]+"/)) pname=substr(proc, RSTART+3, RLENGTH-4);
    print "PEER|" pid "|" pname "|" peer
  }' | head -n 120
elif command -v netstat >/dev/null 2>&1; then
  netstat -tnp 2>/dev/null | awk '$6=="ESTABLISHED" {
    peer=$5; pp=$7;
    split(pp, a, "/");
    print "PEER|" a[1] "|" a[2] "|" peer
  }' | head -n 120
fi
`

type discoveredRawService struct {
	Name        string
	ServiceType string
	Source      string
	Protocol    string
	ListenAddr  string
	Port        int
	PID         int
	ProcessName string
	CommandLine string
	Status      string
}

type discoveredPeerConn struct {
	PID         int
	ProcessName string
	RemoteIP    string
	RemotePort  int
}

func classifyLocalService(procName, cmdLine string, port int) (serviceType, protocol string) {
	lowProc := strings.ToLower(strings.TrimSpace(procName))
	lowCmd := strings.ToLower(strings.TrimSpace(cmdLine))

	switch {
	case strings.Contains(lowProc, "nginx") || strings.Contains(lowProc, "haproxy") ||
		strings.Contains(lowProc, "envoy") || strings.Contains(lowProc, "traefik") ||
		strings.Contains(lowProc, "caddy") || strings.Contains(lowProc, "httpd") ||
		strings.Contains(lowProc, "apache") || strings.Contains(lowProc, "openresty"):
		if port == 443 || port == 8443 {
			return "gateway", "https"
		}
		return "gateway", "http"
	case strings.Contains(lowProc, "mysql") || strings.Contains(lowProc, "mariadb") || port == 3306:
		return "database", "mysql"
	case strings.Contains(lowProc, "postgres") || strings.Contains(lowProc, "postmaster") || port == 5432:
		return "database", "postgres"
	case strings.Contains(lowProc, "mongod") || port == 27017:
		return "database", "mongodb"
	case strings.Contains(lowProc, "clickhouse") || strings.Contains(lowProc, "oracle") || strings.Contains(lowProc, "tidb"):
		return "database", "tcp"
	case strings.Contains(lowProc, "redis") || port == 6379:
		return "cache", "redis"
	case strings.Contains(lowProc, "memcached") || port == 11211:
		return "cache", "tcp"
	case strings.Contains(lowProc, "kafka") || strings.Contains(lowCmd, "kafka.kafka") || port == 9092:
		return "mq", "kafka"
	case strings.Contains(lowProc, "rabbitmq") || strings.Contains(lowProc, "beam.smp") && strings.Contains(lowCmd, "rabbit") || port == 5672:
		return "mq", "amqp"
	case strings.Contains(lowProc, "rocketmq") || strings.Contains(lowCmd, "rocketmq") || strings.Contains(lowProc, "zookeeper") || strings.Contains(lowCmd, "quorumpeermain") || port == 2181:
		return "mq", "tcp"
	case strings.Contains(lowProc, "docker") || strings.Contains(lowProc, "containerd"):
		return "container", "tcp"
	case strings.Contains(lowProc, "java") || strings.Contains(lowProc, "node") ||
		strings.Contains(lowProc, "python") || strings.Contains(lowProc, "gunicorn") ||
		strings.Contains(lowProc, "uwsgi") || strings.Contains(lowProc, "php-fpm") ||
		strings.Contains(lowProc, "dotnet") || strings.Contains(lowProc, "ruby") ||
		strings.Contains(lowProc, "go") || strings.Contains(lowCmd, "catalina") ||
		strings.Contains(lowCmd, "spring"):
		if port == 443 || port == 8443 {
			return "service", "https"
		}
		if port == 80 || port == 8080 || port == 8081 || port == 8000 || port == 3000 || port == 9000 || (port >= 8000 && port <= 8999) {
			return "service", "http"
		}
		return "service", "tcp"
	default:
		if port == 80 || port == 8080 || port == 8000 {
			return "service", "http"
		}
		if port == 443 || port == 8443 {
			return "service", "https"
		}
		return "service", "tcp"
	}
}

func inferSmartServiceName(procName, cmdLine string, port int) string {
	proc := strings.TrimSpace(procName)
	cmd := strings.TrimSpace(cmdLine)
	lowProc := strings.ToLower(proc)
	lowCmd := strings.ToLower(cmd)

	// 1. Spring Boot --spring.application.name=xxx
	if m := springAppNameRe.FindStringSubmatch(cmd); len(m) > 1 {
		return trimRunes(m[1], 100)
	}
	// 2. Tomcat -Dcatalina.base=/opt/tomcat-weixin
	if m := catalinaBaseRe.FindStringSubmatch(cmd); len(m) > 1 {
		base := filepath.Base(strings.TrimRight(m[1], "/"))
		if base != "" && base != "." && base != "/" {
			return trimRunes(base, 100)
		}
	}
	// 3. Java -jar xxx.jar
	if lowProc == "java" || strings.Contains(lowCmd, "java") {
		if strings.Contains(lowCmd, "kafka.kafka") {
			return "kafka"
		}
		if strings.Contains(lowCmd, "quorumpeermain") {
			return "zookeeper"
		}
		if strings.Contains(lowCmd, "elasticsearch") {
			return "elasticsearch"
		}
		if strings.Contains(lowCmd, "nexus") {
			return "nexus"
		}
		if strings.Contains(lowCmd, "jira") {
			return "jira"
		}
		if m := javaJarRe.FindStringSubmatch(cmd); len(m) > 1 {
			jarName := m[1]
			if !strings.EqualFold(jarName, "bootstrap") && !strings.EqualFold(jarName, "tomcat-juli") {
				return trimRunes(jarName, 100)
			}
		}
	}
	// 4. Node / Python script name
	if lowProc == "node" || strings.HasPrefix(lowProc, "python") {
		fields := strings.Fields(cmd)
		for _, f := range fields[1:] {
			if strings.HasPrefix(f, "-") {
				continue
			}
			base := filepath.Base(f)
			if base != "" && base != "." && base != "/" {
				return trimRunes(fmt.Sprintf("%s:%s", proc, base), 100)
			}
			break
		}
	}

	if proc != "" {
		return trimRunes(proc, 100)
	}
	return fmt.Sprintf("svc-%d", port)
}

func parseHostServiceDiscoveryOutput(output string) ([]discoveredRawService, []discoveredPeerConn) {
	seenSvc := make(map[string]bool)
	var services []discoveredRawService
	var peers []discoveredPeerConn
	seenPeer := make(map[string]bool)

	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "SVC|") {
			parts := strings.SplitN(line, "|", 6)
			if len(parts) < 5 {
				continue
			}
			listenAddr := strings.TrimSpace(parts[1])
			port, err := strconv.Atoi(strings.TrimSpace(parts[2]))
			if err != nil || port <= 0 || port > 65535 {
				continue
			}
			pid, _ := strconv.Atoi(strings.TrimSpace(parts[3]))
			proc := strings.TrimSpace(parts[4])
			cmd := ""
			if len(parts) >= 6 {
				cmd = strings.TrimSpace(parts[5])
			}
			// 过滤系统底层守护进程和本地高端口随机监听
			if ignoredLocalServiceProcs[proc] {
				continue
			}
			// 忽略 systemd/init 占用但无真实进程名的回环高端口
			if proc == "" && port >= 32768 {
				continue
			}
			// 忽略纯 Tomcat shutdown port (8005) 以外可保留，保留所有真实业务端口
			svcName := inferSmartServiceName(proc, cmd, port)
			svcType, proto := classifyLocalService(proc, cmd, port)
			uniqKey := fmt.Sprintf("%s:%d", svcName, port)
			if seenSvc[uniqKey] {
				continue
			}
			seenSvc[uniqKey] = true
			services = append(services, discoveredRawService{
				Name:        svcName,
				ServiceType: svcType,
				Source:      "listen_port",
				Protocol:    proto,
				ListenAddr:  trimRunes(listenAddr, 60),
				Port:        port,
				PID:         pid,
				ProcessName: trimRunes(proc, 120),
				CommandLine: trimRunes(cmd, 500),
				Status:      "running",
			})
		} else if strings.HasPrefix(line, "DOCKER|") {
			parts := strings.SplitN(line, "|", 5)
			if len(parts) < 5 {
				continue
			}
			cName := strings.TrimSpace(parts[1])
			cImage := strings.TrimSpace(parts[2])
			cPorts := strings.TrimSpace(parts[3])
			if cName == "" {
				continue
			}
			port := 0
			if m := dockerPortRe.FindStringSubmatch(cPorts); len(m) > 1 {
				port, _ = strconv.Atoi(m[1])
			}
			svcName := trimRunes("docker:"+cName, 120)
			uniqKey := fmt.Sprintf("%s:%d", svcName, port)
			if seenSvc[uniqKey] {
				continue
			}
			seenSvc[uniqKey] = true
			svcType, proto := classifyLocalService(cImage+" "+cName, cImage, port)
			if svcType == "service" {
				svcType = "container"
			}
			services = append(services, discoveredRawService{
				Name:        svcName,
				ServiceType: svcType,
				Source:      "docker",
				Protocol:    proto,
				ListenAddr:  "docker",
				Port:        port,
				ProcessName: "docker",
				CommandLine: trimRunes(fmt.Sprintf("image=%s ports=%s", cImage, cPorts), 500),
				Status:      "running",
			})
		} else if strings.HasPrefix(line, "PEER|") {
			parts := strings.SplitN(line, "|", 4)
			if len(parts) < 4 {
				continue
			}
			pid, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
			proc := strings.TrimSpace(parts[2])
			peerAddr := strings.TrimSpace(parts[3])
			idx := strings.LastIndex(peerAddr, ":")
			if idx <= 0 {
				continue
			}
			rIP := strings.Trim(peerAddr[:idx], "[]")
			rPort, err := strconv.Atoi(peerAddr[idx+1:])
			if err != nil || rPort <= 0 || rPort >= 32768 {
				continue
			}
			if rIP == "" || rIP == "127.0.0.1" || rIP == "::1" || rIP == "0.0.0.0" {
				continue
			}
			if ignoredLocalServiceProcs[proc] || rPort == 22 || rPort == 7788 {
				continue
			}
			pk := fmt.Sprintf("%s:%d", rIP, rPort)
			if seenPeer[pk] {
				continue
			}
			seenPeer[pk] = true
			peers = append(peers, discoveredPeerConn{
				PID:         pid,
				ProcessName: proc,
				RemoteIP:    rIP,
				RemotePort:  rPort,
			})
		}
	}

	sort.Slice(services, func(i, j int) bool {
		if services[i].Port != services[j].Port {
			return services[i].Port < services[j].Port
		}
		return services[i].Name < services[j].Name
	})
	return services, peers
}

func inferHostProject(host *Host) string {
	if host == nil {
		return ""
	}
	if host.Group != nil && strings.TrimSpace(host.Group.Name) != "" && host.Group.Name != "云主机" {
		return strings.TrimSpace(host.Group.Name)
	}
	for _, part := range strings.Split(host.Tags, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(part), "project:") {
			return strings.TrimSpace(part[len("project:"):])
		}
	}
	return inferProjectFromText(host.Description, host.Name)
}

func mergeAutoLinks(existingJSON string, autoLinks []HostServiceLink) string {
	var existing []HostServiceLink
	if strings.TrimSpace(existingJSON) != "" {
		_ = json.Unmarshal([]byte(existingJSON), &existing)
	}
	seen := make(map[string]bool)
	var merged []HostServiceLink
	// 保留手动关联的条目
	for _, l := range existing {
		if !l.Auto {
			k := l.Type + "|" + l.Endpoint + "|" + l.Name
			if !seen[k] {
				seen[k] = true
				merged = append(merged, l)
			}
		}
	}
	for _, l := range autoLinks {
		k := l.Type + "|" + l.Endpoint + "|" + l.Name
		if !seen[k] {
			seen[k] = true
			merged = append(merged, l)
		}
	}
	if len(merged) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(merged)
	return string(b)
}

// ListHostServices 查询已发现/手动登记的单机本地服务列表
func (h *HostHandler) ListHostServices(c *gin.Context) {
	hostID := strings.TrimSpace(c.Query("host_id"))
	serviceType := strings.TrimSpace(c.Query("service_type"))
	project := strings.TrimSpace(c.Query("project"))
	keyword := strings.TrimSpace(c.Query("keyword"))

	query := h.db.Model(&HostService{}).Preload("Host")
	if hostID != "" {
		query = query.Where("host_id = ?", hostID)
	}
	if serviceType != "" && serviceType != "all" {
		query = query.Where("service_type = ?", serviceType)
	}
	if project != "" {
		query = query.Where("project = ?", project)
	}
	if keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where(
			"name LIKE ? OR host_name LIKE ? OR host_ip LIKE ? OR process_name LIKE ? OR project LIKE ? OR linked_app LIKE ? OR remark LIKE ? OR CAST(port AS CHAR) LIKE ?",
			like, like, like, like, like, like, like, like,
		)
	}

	var items []HostService
	if err := query.Order("host_name ASC, port ASC, name ASC").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	byType := map[string]int{
		"service":   0,
		"gateway":   0,
		"database":  0,
		"cache":     0,
		"mq":        0,
		"container": 0,
		"system":    0,
	}
	hostSet := make(map[string]struct{})
	syncedTopology := 0
	runningCount := 0
	for _, it := range items {
		byType[it.ServiceType]++
		if it.HostID != "" {
			hostSet[it.HostID] = struct{}{}
		}
		if it.TopologyNodeID != "" {
			syncedTopology++
		}
		if it.Status == "running" {
			runningCount++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"items": items,
			"summary": gin.H{
				"total":                 len(items),
				"hosts_count":           len(hostSet),
				"running_count":         runningCount,
				"synced_topology_count": syncedTopology,
				"by_type":               byType,
			},
		},
	})
}

// DiscoverHostServices 通过 SSH 自动扫描单一主机或批量主机上的本地监听服务、容器与活跃依赖
func (h *HostHandler) DiscoverHostServices(c *gin.Context) {
	var req struct {
		HostIDs []string `json:"host_ids"`
		HostID  string   `json:"host_id"`
	}
	_ = c.ShouldBindJSON(&req)

	targetIDs := append([]string{}, req.HostIDs...)
	if id := strings.TrimSpace(req.HostID); id != "" {
		targetIDs = append(targetIDs, id)
	}

	query := h.db.Preload("Credential").Preload("Group")
	if len(targetIDs) > 0 {
		query = query.Where("id IN ?", targetIDs)
	} else {
		query = query.Where("credential_id IS NOT NULL AND credential_id <> ''")
	}

	var hosts []Host
	if err := query.Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(hosts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未找到可扫描的主机（请先在云资源一键纳管并配置免密 SSH，或在主机管理绑定凭据）"})
		return
	}

	// 预加载已知 CMDB 主机/数据库/云资源，用于自动匹配活跃 TCP 下游依赖
	var allHosts []Host
	_ = h.db.Find(&allHosts).Error
	hostByIP := make(map[string]Host)
	for _, item := range allHosts {
		hostByIP[strings.TrimSpace(item.IP)] = item
	}
	var allCloud []CloudResource
	_ = h.db.Find(&allCloud).Error
	cloudByIP := make(map[string]CloudResource)
	for _, cr := range allCloud {
		if ip := strings.TrimSpace(cr.PublicIP); ip != "" {
			cloudByIP[ip] = cr
		}
		if ip := strings.TrimSpace(cr.PrivateIP); ip != "" {
			cloudByIP[ip] = cr
		}
	}
	var allDBs []DatabaseAsset
	_ = h.db.Find(&allDBs).Error
	dbByHost := make(map[string]DatabaseAsset)
	for _, d := range allDBs {
		dbByHost[strings.TrimSpace(d.Host)] = d
	}

	type hostScanResult struct {
		host     Host
		services []discoveredRawService
		peers    []discoveredPeerConn
		err      error
	}

	scanResults := make([]hostScanResult, len(hosts))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup

	for i := range hosts {
		wg.Add(1)
		go func(idx int, host Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res := hostScanResult{host: host}
			if host.Credential == nil {
				res.err = fmt.Errorf("未绑定 SSH 凭据")
				scanResults[idx] = res
				return
			}
			credCopy := *host.Credential
			if err := DecryptCredentialFields(h.secretKey, &credCopy); err != nil {
				res.err = fmt.Errorf("解密凭据失败: %w", err)
				scanResults[idx] = res
				return
			}
			port := host.Port
			if port <= 0 {
				port = 22
			}
			client := &core.SSHClient{
				Host:     host.IP,
				Port:     port,
				Username: firstNonEmpty(credCopy.Username, "root"),
				Password: credCopy.Password,
				Key:      credCopy.PrivateKey,
				Timeout:  12 * time.Second,
			}
			stdout, stderr, err := client.Execute(hostServiceDiscoveryScript)
			if err != nil && strings.TrimSpace(stdout) == "" {
				res.err = fmt.Errorf("SSH 扫描失败: %s", firstNonEmpty(strings.TrimSpace(stderr), err.Error()))
				scanResults[idx] = res
				return
			}
			svcs, peers := parseHostServiceDiscoveryOutput(stdout)
			res.services = svcs
			res.peers = peers
			scanResults[idx] = res
		}(i, hosts[i])
	}
	wg.Wait()

	now := time.Now()
	created := 0
	updated := 0
	hostsScanned := 0
	var errMsgs []string
	var touched []HostService

	for _, sr := range scanResults {
		if sr.err != nil {
			errMsgs = append(errMsgs, fmt.Sprintf("%s(%s): %v", sr.host.Name, sr.host.IP, sr.err))
			continue
		}
		hostsScanned++
		defaultProj := inferHostProject(&sr.host)

		// 根据出站连接匹配已知 CMDB 资产，形成自动依赖建议
		var hostAutoLinks []HostServiceLink
		for _, p := range sr.peers {
			if p.RemoteIP == sr.host.IP {
				continue
			}
			endpoint := fmt.Sprintf("%s:%d", p.RemoteIP, p.RemotePort)
			if dbAsset, ok := dbByHost[p.RemoteIP]; ok {
				hostAutoLinks = append(hostAutoLinks, HostServiceLink{
					Type:     "database",
					ID:       dbAsset.ID,
					Name:     dbAsset.Name,
					Endpoint: endpoint,
					Protocol: dbAsset.Type,
					Port:     p.RemotePort,
					Auto:     true,
				})
			} else if peerHost, ok := hostByIP[p.RemoteIP]; ok {
				if peerHost.ID == sr.host.ID {
					continue
				}
				hostAutoLinks = append(hostAutoLinks, HostServiceLink{
					Type:     "host_service",
					ID:       peerHost.ID,
					Name:     peerHost.Name,
					Endpoint: endpoint,
					Protocol: "tcp",
					Port:     p.RemotePort,
					Auto:     true,
				})
			} else if cr, ok := cloudByIP[p.RemoteIP]; ok {
				if strings.EqualFold(strings.TrimSpace(cr.Name), strings.TrimSpace(sr.host.Name)) || cr.PublicIP == sr.host.IP || cr.PrivateIP == sr.host.IP {
					continue
				}
				hostAutoLinks = append(hostAutoLinks, HostServiceLink{
					Type:     "cloud_resource",
					ID:       cr.ID,
					Name:     firstNonEmpty(cr.Name, cr.ResourceID),
					Endpoint: endpoint,
					Protocol: cr.Category,
					Port:     p.RemotePort,
					Auto:     true,
				})
			}
		}

		for _, raw := range sr.services {
			var existing HostService
			err := h.db.Where("host_id = ? AND name = ? AND port = ?", sr.host.ID, raw.Name, raw.Port).First(&existing).Error
			var linksToMerge []HostServiceLink
			if raw.ServiceType == "service" || raw.ServiceType == "gateway" || raw.ServiceType == "container" {
				linksToMerge = hostAutoLinks
			}

			if err == gorm.ErrRecordNotFound {
				rec := HostService{
					HostID:        sr.host.ID,
					HostName:      trimRunes(sr.host.Name, 120),
					HostIP:        sr.host.IP,
					Name:          trimRunes(raw.Name, 120),
					ServiceType:   raw.ServiceType,
					Source:        raw.Source,
					Protocol:      raw.Protocol,
					ListenAddr:    raw.ListenAddr,
					Port:          raw.Port,
					PID:           raw.PID,
					ProcessName:   raw.ProcessName,
					CommandLine:   raw.CommandLine,
					Status:        raw.Status,
					Project:       trimRunes(defaultProj, 120),
					LinkedTargets: mergeAutoLinks("", linksToMerge),
					DiscoveredAt:  &now,
				}
				if createErr := h.db.Create(&rec).Error; createErr != nil {
					log.Printf("[CMDB] create host service failed (%s/%s:%d): %v", sr.host.Name, raw.Name, raw.Port, createErr)
					continue
				}
				created++
				touched = append(touched, rec)
			} else if err == nil {
				updates := map[string]interface{}{
					"host_name":      trimRunes(sr.host.Name, 120),
					"host_ip":        sr.host.IP,
					"service_type":   raw.ServiceType,
					"source":         raw.Source,
					"protocol":       raw.Protocol,
					"listen_addr":    raw.ListenAddr,
					"pid":            raw.PID,
					"process_name":   raw.ProcessName,
					"command_line":   raw.CommandLine,
					"status":         raw.Status,
					"discovered_at":  &now,
					"linked_targets": mergeAutoLinks(existing.LinkedTargets, linksToMerge),
				}
				if strings.TrimSpace(existing.Project) == "" && defaultProj != "" {
					updates["project"] = trimRunes(defaultProj, 120)
				}
				if updErr := h.db.Model(&existing).Updates(updates).Error; updErr == nil {
					_ = h.db.First(&existing, "id = ?", existing.ID)
					updated++
					touched = append(touched, existing)
				}
			}
		}
	}

	if hostsScanned == 0 && len(errMsgs) > 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "扫描失败: " + errMsgs[0],
			"data": gin.H{
				"hosts_scanned": 0,
				"errors":        errMsgs,
			},
		})
		return
	}

	msg := fmt.Sprintf("服务发现完成：扫描主机 %d 台，新发现 %d 项，更新 %d 项", hostsScanned, created, updated)
	if len(errMsgs) > 0 {
		msg += fmt.Sprintf("（%d 台失败）", len(errMsgs))
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data": gin.H{
			"hosts_scanned": hostsScanned,
			"created":       created,
			"updated":       updated,
			"discovered":    created + updated,
			"errors":        errMsgs,
			"items":         touched,
		},
	})
}

// CreateHostService 手动登记单机本地服务
func (h *HostHandler) CreateHostService(c *gin.Context) {
	var req struct {
		HostID        string            `json:"host_id" binding:"required"`
		Name          string            `json:"name" binding:"required"`
		ServiceType   string            `json:"service_type"`
		Protocol      string            `json:"protocol"`
		ListenAddr    string            `json:"listen_addr"`
		Port          int               `json:"port"`
		Project       string            `json:"project"`
		Environment   string            `json:"environment"`
		LinkedApp     string            `json:"linked_app"`
		LinkedTargets []HostServiceLink `json:"linked_targets"`
		Remark        string            `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误，请填写所属主机与服务名称"})
		return
	}
	var host Host
	if err := h.db.Preload("Group").First(&host, "id = ?", req.HostID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "所属主机不存在"})
		return
	}
	now := time.Now()
	linksBytes, _ := json.Marshal(req.LinkedTargets)
	if len(req.LinkedTargets) == 0 {
		linksBytes = []byte("[]")
	}
	rec := HostService{
		HostID:        host.ID,
		HostName:      trimRunes(host.Name, 120),
		HostIP:        host.IP,
		Name:          trimRunes(req.Name, 120),
		ServiceType:   firstNonEmpty(req.ServiceType, "service"),
		Source:        "manual",
		Protocol:      firstNonEmpty(req.Protocol, "tcp"),
		ListenAddr:    firstNonEmpty(req.ListenAddr, "0.0.0.0"),
		Port:          req.Port,
		Status:        "running",
		Project:       trimRunes(firstNonEmpty(req.Project, inferHostProject(&host)), 120),
		Environment:   trimRunes(req.Environment, 30),
		LinkedApp:     trimRunes(req.LinkedApp, 120),
		LinkedTargets: string(linksBytes),
		Remark:        trimRunes(req.Remark, 500),
		DiscoveredAt:  &now,
	}
	if err := h.db.Create(&rec).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "创建本地服务失败（可能已存在同名同端口服务）: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "已登记本地服务", "data": rec})
}

// UpdateHostService 更新本地服务关联信息（项目、应用、上下游依赖、备注）
func (h *HostHandler) UpdateHostService(c *gin.Context) {
	id := c.Param("id")
	var svc HostService
	if err := h.db.First(&svc, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "本地服务不存在"})
		return
	}
	var req struct {
		Name          string             `json:"name"`
		ServiceType   string             `json:"service_type"`
		Protocol      string             `json:"protocol"`
		Project       string             `json:"project"`
		Environment   string             `json:"environment"`
		LinkedApp     string             `json:"linked_app"`
		LinkedTargets *[]HostServiceLink `json:"linked_targets"`
		Remark        string             `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	updates := map[string]interface{}{
		"project":     trimRunes(req.Project, 120),
		"environment": trimRunes(req.Environment, 30),
		"linked_app":  trimRunes(req.LinkedApp, 120),
		"remark":      trimRunes(req.Remark, 500),
	}
	if strings.TrimSpace(req.Name) != "" {
		updates["name"] = trimRunes(req.Name, 120)
	}
	if strings.TrimSpace(req.ServiceType) != "" {
		updates["service_type"] = strings.TrimSpace(req.ServiceType)
	}
	if strings.TrimSpace(req.Protocol) != "" {
		updates["protocol"] = strings.TrimSpace(req.Protocol)
	}
	if req.LinkedTargets != nil {
		b, _ := json.Marshal(*req.LinkedTargets)
		updates["linked_targets"] = string(b)
	}
	if err := h.db.Model(&svc).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	_ = h.db.First(&svc, "id = ?", id)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "已保存服务关联信息", "data": svc})
}

// DeleteHostService 删除本地服务记录
func (h *HostHandler) DeleteHostService(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&HostService{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "已删除"})
}

// ListHostServiceLinkCandidates 返回可供关联的下游候选目标（主机服务、数据库资产、云 RDS/Redis/SLB）
func (h *HostHandler) ListHostServiceLinkCandidates(c *gin.Context) {
	var candidates []HostServiceLink

	var hostSvcs []HostService
	_ = h.db.Order("host_name ASC, port ASC").Find(&hostSvcs).Error
	for _, s := range hostSvcs {
		candidates = append(candidates, HostServiceLink{
			Type:     "host_service",
			ID:       s.ID,
			Name:     fmt.Sprintf("%s @ %s", s.Name, s.HostName),
			Endpoint: fmt.Sprintf("%s:%d", s.HostIP, s.Port),
			Protocol: s.Protocol,
			Port:     s.Port,
		})
	}

	var dbs []DatabaseAsset
	_ = h.db.Find(&dbs).Error
	for _, d := range dbs {
		candidates = append(candidates, HostServiceLink{
			Type:     "database",
			ID:       d.ID,
			Name:     fmt.Sprintf("[DB] %s", d.Name),
			Endpoint: fmt.Sprintf("%s:%d", d.Host, d.Port),
			Protocol: d.Type,
			Port:     d.Port,
		})
	}

	var clouds []CloudResource
	_ = h.db.Where("category IN ?", []string{"rds", "redis", "slb"}).Find(&clouds).Error
	for _, cr := range clouds {
		ep := firstNonEmpty(cr.Endpoint, cr.PublicIP, cr.PrivateIP, cr.IP)
		port := 0
		switch cr.Category {
		case "rds":
			port = 3306
		case "redis":
			port = 6379
		case "slb":
			port = 80
		}
		candidates = append(candidates, HostServiceLink{
			Type:     "cloud_resource",
			ID:       cr.ID,
			Name:     fmt.Sprintf("[%s] %s", strings.ToUpper(cr.Category), firstNonEmpty(cr.Name, cr.ResourceID)),
			Endpoint: ep,
			Protocol: cr.Category,
			Port:     port,
		})
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "data": candidates})
}

// SyncHostServicesToTopology 将单机本地服务及其上下游关联一键同步到「服务拓扑」
func (h *HostHandler) SyncHostServicesToTopology(c *gin.Context) {
	if !h.db.Migrator().HasTable("service_nodes") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "服务拓扑模块表尚未初始化"})
		return
	}

	var req struct {
		ServiceIDs []string `json:"service_ids"`
		HostID     string   `json:"host_id"`
	}
	_ = c.ShouldBindJSON(&req)

	query := h.db.Model(&HostService{})
	if len(req.ServiceIDs) > 0 {
		query = query.Where("id IN ?", req.ServiceIDs)
	} else if strings.TrimSpace(req.HostID) != "" {
		query = query.Where("host_id = ?", strings.TrimSpace(req.HostID))
	}

	var services []HostService
	if err := query.Find(&services).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(services) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "暂无可同步的本地服务"})
		return
	}

	now := time.Now()
	nodesSynced := 0
	edgesSynced := 0
	hasEdgeTable := h.db.Migrator().HasTable("service_edges")

	upsertNode := func(name, nodeType, ns, cluster, endpoint, desc string, meta map[string]interface{}, idx int) (string, error) {
		name = trimRunes(name, 95)
		ns = trimRunes(firstNonEmpty(ns, "local"), 95)
		cluster = trimRunes(cluster, 95)
		var existingID string
		err := h.db.Table("service_nodes").
			Select("id").
			Where("deleted_at IS NULL AND name = ? AND namespace = ? AND cluster = ?", name, ns, cluster).
			Limit(1).
			Scan(&existingID).Error

		epJSON, _ := json.Marshal([]string{endpoint})
		metaJSON, _ := json.Marshal(meta)
		if err == nil && existingID != "" {
			_ = h.db.Table("service_nodes").Where("id = ?", existingID).Updates(map[string]interface{}{
				"type":        nodeType,
				"endpoints":   string(epJSON),
				"metadata":    string(metaJSON),
				"description": trimRunes(desc, 480),
				"status":      1,
				"updated_at":  now,
			}).Error
			return existingID, nil
		}

		newID := uuid.New().String()
		row := map[string]interface{}{
			"id":          newID,
			"created_at":  now,
			"updated_at":  now,
			"name":        name,
			"type":        nodeType,
			"icon":        nodeType,
			"description": trimRunes(desc, 480),
			"namespace":   ns,
			"cluster":     cluster,
			"endpoints":   string(epJSON),
			"metadata":    string(metaJSON),
			"status":      1,
			"x":           120 + (idx%4)*240,
			"y":           120 + (idx/4)*150,
		}
		if createErr := h.db.Table("service_nodes").Create(row).Error; createErr != nil {
			return "", createErr
		}
		return newID, nil
	}

	for idx, svc := range services {
		nodeName := svc.Name
		if svc.Port > 0 {
			nodeName = fmt.Sprintf("%s:%d", svc.Name, svc.Port)
		}
		clusterTag := "host:" + firstNonEmpty(svc.HostName, svc.HostIP)
		ns := firstNonEmpty(svc.Project, "local")
		endpoint := fmt.Sprintf("%s:%d", svc.HostIP, svc.Port)
		nodeType := svc.ServiceType
		if nodeType == "container" || nodeType == "system" || nodeType == "" {
			nodeType = "service"
		}
		desc := firstNonEmpty(svc.Remark, fmt.Sprintf("主机 %s(%s) 本地服务 %s", svc.HostName, svc.HostIP, svc.Name))
		meta := map[string]interface{}{
			"source":       "host_service",
			"host_id":      svc.HostID,
			"host_name":    svc.HostName,
			"host_ip":      svc.HostIP,
			"port":         svc.Port,
			"protocol":     svc.Protocol,
			"process_name": svc.ProcessName,
			"linked_app":   svc.LinkedApp,
		}
		nodeID, err := upsertNode(nodeName, nodeType, ns, clusterTag, endpoint, desc, meta, idx)
		if err != nil {
			log.Printf("[CMDB] sync host service to topology failed (%s): %v", nodeName, err)
			continue
		}
		nodesSynced++
		_ = h.db.Model(&HostService{}).Where("id = ?", svc.ID).Update("topology_node_id", nodeID).Error

		// 同步关联的下游目标为拓扑节点 + 连线
		if hasEdgeTable && strings.TrimSpace(svc.LinkedTargets) != "" {
			var links []HostServiceLink
			if json.Unmarshal([]byte(svc.LinkedTargets), &links) == nil {
				for lIdx, lk := range links {
					if strings.TrimSpace(lk.Name) == "" {
						continue
					}
					targetType := "service"
					switch strings.ToLower(lk.Protocol) {
					case "mysql", "postgres", "rds", "mongodb":
						targetType = "database"
					case "redis", "memcached":
						targetType = "cache"
					case "kafka", "amqp", "mq":
						targetType = "mq"
					case "slb", "http", "https":
						targetType = "gateway"
					}
					if lk.Type == "database" {
						targetType = "database"
					}
					targetID, tErr := upsertNode(
						lk.Name,
						targetType,
						ns,
						"linked:"+firstNonEmpty(lk.Type, "external"),
						firstNonEmpty(lk.Endpoint, lk.Name),
						fmt.Sprintf("由 %s 关联的下游目标", nodeName),
						map[string]interface{}{"source": "host_service_link", "endpoint": lk.Endpoint},
						idx+lIdx+1,
					)
					if tErr != nil || targetID == "" {
						continue
					}
					var edgeCnt int64
					h.db.Table("service_edges").
						Where("deleted_at IS NULL AND source_id = ? AND target_id = ?", nodeID, targetID).
						Count(&edgeCnt)
					if edgeCnt == 0 {
						edgeRow := map[string]interface{}{
							"id":          uuid.New().String(),
							"created_at":  now,
							"updated_at":  now,
							"source_id":   nodeID,
							"target_id":   targetID,
							"source_name": trimRunes(nodeName, 95),
							"target_name": trimRunes(lk.Name, 95),
							"type":        firstNonEmpty(lk.Protocol, "tcp"),
							"protocol":    strings.ToUpper(firstNonEmpty(lk.Protocol, "TCP")),
							"port":        lk.Port,
							"description": fmt.Sprintf("%s -> %s", nodeName, lk.Name),
						}
						if h.db.Table("service_edges").Create(edgeRow).Error == nil {
							edgesSynced++
						}
					}
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已同步 %d 个本地服务节点、%d 条依赖关系到「服务拓扑」", nodesSynced, edgesSynced),
		"data": gin.H{
			"nodes_synced": nodesSynced,
			"edges_synced": edgesSynced,
		},
	})
}
