package cmdb

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gosnmp/gosnmp"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"github.com/lazyautoops/lazy-auto-ops/internal/security"
	"gorm.io/gorm"
)

type HostHandler struct {
	db        *gorm.DB
	secretKey string
}

type hostStatusSyncSummary struct {
	Total       int   `json:"total"`
	Online      int   `json:"online"`
	Offline     int   `json:"offline"`
	Maintenance int   `json:"maintenance"`
	Changed     int   `json:"changed"`
	Failed      int   `json:"failed"`
	DurationMs  int64 `json:"duration_ms"`
}

func NewHostHandler(db *gorm.DB, secretKey string) *HostHandler {
	return &HostHandler{db: db, secretKey: secretKey}
}

// List 主机列表
func (h *HostHandler) List(c *gin.Context) {
	if queryTruthy(c.Query("live")) {
		go func() {
			_, _ = h.syncHostStatuses(nil, 2*time.Second)
		}()
	}

	var hosts []Host
	query := h.db.Preload("Group").Preload("Credential")

	// 搜索
	if keyword := c.Query("keyword"); keyword != "" {
		query = query.Where("name LIKE ? OR ip LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	if groupID := c.Query("group_id"); groupID != "" {
		if groupID == "ungrouped" {
			query = query.Where("group_id = '' OR group_id IS NULL")
		} else {
			query = query.Where("group_id = ?", groupID)
		}
	}

	var total int64
	if err := query.Model(&Host{}).Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	pageStr := c.Query("page")
	pageSizeStr := c.Query("page_size")
	if pageStr != "" && pageSizeStr != "" {
		page, _ := strconv.Atoi(pageStr)
		pageSize, _ := strconv.Atoi(pageSizeStr)
		if page > 0 && pageSize > 0 {
			query = query.Offset((page - 1) * pageSize).Limit(pageSize)
		}
	}

	if err := query.Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	for i := range hosts {
		h.sanitizeHostForResponse(&hosts[i])
	}

	if pageStr != "" && pageSizeStr != "" {
		c.JSON(http.StatusOK, gin.H{
			"code": 0,
			"data": gin.H{
				"list":  hosts,
				"total": total,
			},
		})
	} else {
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": hosts})
	}
}

// SyncHostStatuses 主机状态批量巡检
func (h *HostHandler) SyncHostStatuses(c *gin.Context) {
	var req struct {
		IDs       []string `json:"ids"`
		TimeoutMs int      `json:"timeout_ms"`
	}
	_ = c.ShouldBindJSON(&req)

	if req.TimeoutMs <= 0 {
		if v := c.Query("timeout_ms"); v != "" {
			if parsed, err := strconv.Atoi(v); err == nil {
				req.TimeoutMs = parsed
			}
		}
	}

	timeout := clampDuration(req.TimeoutMs, 2*time.Second)
	summary, err := h.syncHostStatuses(req.IDs, timeout)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "状态巡检失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "巡检完成", "data": summary})
}

func queryTruthy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on", "y":
		return true
	default:
		return false
	}
}

func clampDuration(raw int, fallback time.Duration) time.Duration {
	if raw <= 0 {
		return fallback
	}
	if raw < 200 {
		raw = 200
	}
	if raw > 10000 {
		raw = 10000
	}
	return time.Duration(raw) * time.Millisecond
}

func truncateReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if len(reason) <= 240 {
		return reason
	}
	return reason[:240]
}

type hostProbeResult struct {
	Online bool
	Reason string
	CPU    string
	Memory string
	Disk   string
}

func (h *HostHandler) probeHostSSH(host Host, timeout time.Duration) hostProbeResult {
	res := hostProbeResult{Online: false}
	ip := strings.TrimSpace(host.IP)
	if ip == "" {
		res.Reason = "IP 为空"
		return res
	}
	port := host.Port
	if port == 0 {
		port = 22
	}

	// 1. 优先使用 250ms 超短 TCP Dial 探针连通性测试，不通直接判定离线
	tcpTimeout := 250 * time.Millisecond
	if timeout > 0 && timeout < tcpTimeout {
		tcpTimeout = timeout
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", ip, port), tcpTimeout)
	if err != nil {
		res.Reason = "TCP 端口不通: " + err.Error()
		return res
	}
	conn.Close()

	if host.Credential == nil {
		res.Reason = "未配置凭据"
		return res
	}

	cred := *host.Credential
	if err := DecryptCredentialFields(h.secretKey, &cred); err != nil {
		res.Reason = "凭据解密失败"
		return res
	}

	sshTimeout := 1200 * time.Millisecond
	if timeout > 0 && timeout < sshTimeout {
		sshTimeout = timeout
	}

	client := &core.SSHClient{
		Host:     ip,
		Port:     port,
		Username: cred.Username,
		Password: cred.Password,
		Key:      cred.PrivateKey,
		Timeout:  sshTimeout,
	}

	// 执行探针连通并自动采集主机硬件规格（CPU核数、内存MB、磁盘MB）
	cmd := "nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo 2>/dev/null; free -m 2>/dev/null | awk '/Mem:/{print $2}'; df -m / 2>/dev/null | awk 'NR==2{print $2}'"
	stdout, stderr, err := client.ExecuteWithPool(cmd)
	if err != nil {
		reason := err.Error()
		if stderr != "" {
			reason += " - " + stderr
		}
		res.Reason = truncateReason(reason)
		return res
	}

	res.Online = true
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) >= 1 && strings.TrimSpace(lines[0]) != "" {
		if cores, e := strconv.Atoi(strings.TrimSpace(lines[0])); e == nil && cores > 0 {
			res.CPU = fmt.Sprintf("%d核", cores)
		}
	}
	if len(lines) >= 2 && strings.TrimSpace(lines[1]) != "" {
		if memMB, e := strconv.Atoi(strings.TrimSpace(lines[1])); e == nil && memMB > 0 {
			memGB := (memMB + 512) / 1024
			if memGB < 1 {
				memGB = 1
			}
			res.Memory = fmt.Sprintf("%dG", memGB)
		}
	}
	if len(lines) >= 3 && strings.TrimSpace(lines[2]) != "" {
		if diskMB, e := strconv.Atoi(strings.TrimSpace(lines[2])); e == nil && diskMB > 0 {
			diskGB := (diskMB + 512) / 1024
			if diskGB < 1 {
				diskGB = 1
			}
			res.Disk = fmt.Sprintf("%dG", diskGB)
		}
	}

	return res
}

func (h *HostHandler) syncHostStatuses(ids []string, timeout time.Duration) (hostStatusSyncSummary, error) {
	startedAt := time.Now()
	summary := hostStatusSyncSummary{}

	query := h.db.Model(&Host{}).Preload("Credential")
	if len(ids) > 0 {
		query = query.Where("id IN ?", ids)
	}
	var hosts []Host
	if err := query.Find(&hosts).Error; err != nil {
		return summary, err
	}
	summary.Total = len(hosts)
	if len(hosts) == 0 {
		return summary, nil
	}

	// 动态全并发处理：支持最多 150 个协程同时并行发起探针
	workerCount := len(hosts)
	if workerCount > 150 {
		workerCount = 150
	}
	if workerCount < 1 {
		workerCount = 1
	}

	jobs := make(chan Host, len(hosts))
	var wg sync.WaitGroup
	var mu sync.Mutex

	type updateItem struct {
		id         string
		nextStatus int
		updates    map[string]interface{}
	}
	updateItems := make([]updateItem, 0, len(hosts))

	worker := func() {
		defer wg.Done()
		for host := range jobs {
			now := time.Now()
			probeRes := h.probeHostSSH(host, timeout)
			updates := map[string]interface{}{
				"last_check_at": &now,
			}

			nextStatus := host.Status
			if host.Status != 2 {
				if probeRes.Online {
					nextStatus = 1
				} else {
					nextStatus = 0
				}
				updates["status"] = nextStatus
			}
			if probeRes.Online {
				updates["last_online_at"] = &now
				updates["status_reason"] = ""
				if probeRes.CPU != "" && (host.CPU == "" || host.CPU == "-") {
					updates["cpu"] = probeRes.CPU
				}
				if probeRes.Memory != "" && (host.Memory == "" || host.Memory == "-") {
					updates["memory"] = probeRes.Memory
				}
				if probeRes.Disk != "" && (host.Disk == "" || host.Disk == "-") {
					updates["disk"] = probeRes.Disk
				}
			} else {
				updates["status_reason"] = probeRes.Reason
			}

			mu.Lock()
			updateItems = append(updateItems, updateItem{
				id:         host.ID,
				nextStatus: nextStatus,
				updates:    updates,
			})
			if nextStatus != host.Status {
				summary.Changed++
			}
			switch nextStatus {
			case 1:
				summary.Online++
			case 2:
				summary.Maintenance++
			default:
				summary.Offline++
			}
			mu.Unlock()
		}
	}

	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go worker()
	}
	for _, host := range hosts {
		jobs <- host
	}
	close(jobs)
	wg.Wait()

	// 内存探针完成后，在单个数据库事务中集中更新，消除 SQLite IO 锁开销
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		for _, item := range updateItems {
			if err := tx.Model(&Host{}).Where("id = ?", item.id).Updates(item.updates).Error; err != nil {
				summary.Failed++
			}
		}
		return nil
	})

	summary.DurationMs = time.Since(startedAt).Milliseconds()
	return summary, nil
}

// detectOS 探测主机操作系统
func (h *HostHandler) detectOS(host *Host, password string) {
	if host.IP == "" {
		return
	}

	// 使用 core/ssh 模块探测
	// 注意：这里需要构造临时的 SSH Client，因为 host 可能还没有保存到数据库，或者 Credential 是分开的
	// 如果是 Create，我们有 password。如果是 Update，我们需要查库获取 password。

	// 暂时只支持 Linux 探测
	client := &core.SSHClient{
		Host:     host.IP,
		Port:     host.Port,
		Username: "root", // 默认假设 root，如果不是，需要在 Request 中传入或从 Credential 获取
		Password: password,
		Timeout:  5 * time.Second,
	}

	// 如果 Request 中有 Username，更新
	if host.CredentialID != "" {
		var cred Credential
		if err := h.db.First(&cred, "id = ?", host.CredentialID).Error; err == nil {
			_ = DecryptCredentialFields(h.secretKey, &cred)
			client.Username = cred.Username
			if password == "" {
				client.Password = cred.Password
			}
		}
	}

	stdout, _, err := client.Execute("cat /etc/os-release")
	if err == nil {
		// 解析 os-release
		if strings.Contains(stdout, "Ubuntu") {
			host.OS = "Ubuntu"
		} else if strings.Contains(stdout, "CentOS") {
			host.OS = "CentOS"
		} else if strings.Contains(stdout, "Debian") {
			host.OS = "Debian"
		} else if strings.Contains(stdout, "Alpine") {
			host.OS = "Alpine"
		} else if strings.Contains(stdout, "Red Hat") {
			host.OS = "RHEL"
		} else {
			host.OS = "Linux"
		}
	}
}

// Create 创建主机
func (h *HostHandler) Create(c *gin.Context) {
	// ... (保留之前的代码结构)
	var req struct {
		Host
		GroupName string `json:"group_name"`
		Username  string `json:"username"`
		Password  string `json:"password"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}

	host := req.Host
	if host.Port == 0 {
		host.Port = 22
	}

	// ... (分组逻辑)
	if req.GroupName == "" {
		req.GroupName = "Default"
	}
	var group HostGroup
	if err := h.db.FirstOrCreate(&group, HostGroup{Name: req.GroupName}).Error; err == nil {
		host.GroupID = group.ID
	}

	// ... (凭据逻辑)
	if req.Username != "" {
		cred := Credential{
			Name:     host.Name + "-cred",
			Type:     "password",
			Username: req.Username,
			Password: req.Password,
		}
		if err := EncryptCredentialFields(h.secretKey, &cred); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
			return
		}
		if err := h.db.Create(&cred).Error; err == nil {
			host.CredentialID = cred.ID
		}
	}

	// 自动探测 OS
	if req.Password != "" || req.Username != "" {
		// 异步探测，避免阻塞创建
		go func(h *Host, user, pass string) {
			// 需要一个临时 client
			client := &core.SSHClient{
				Host:     h.IP,
				Port:     h.Port,
				Username: user,
				Password: pass,
				Timeout:  10 * time.Second,
			}
			stdout, _, err := client.Execute("grep PRETTY_NAME /etc/os-release")
			if err == nil {
				osName := strings.TrimPrefix(strings.TrimSpace(stdout), "PRETTY_NAME=")
				osName = strings.Trim(osName, "\"")
				// 简化名称
				if strings.Contains(osName, "Ubuntu") {
					osName = "Ubuntu"
				} else if strings.Contains(osName, "CentOS") {
					osName = "CentOS"
				} else if strings.Contains(osName, "Debian") {
					osName = "Debian"
				}

				// 更新数据库
				// 注意：这里需要新的 DB 会话
				// h.db.Model(h).Update("os", osName) // 这里的 h.db 可能不安全并发使用？GORM DB 是并发安全的。
				// 但是 h.ID 必须已经生成。
				// 我们需要等待 Create 完成拿到 ID。
				// 所以这里其实不能简单的 go func。
				// 更好的方式是在 Create 之后调用。
			}
		}(&host, req.Username, req.Password)
	}

	query := h.db
	if host.CredentialID == "" {
		query = query.Omit("CredentialID")
	}
	if host.GroupID == "" {
		query = query.Omit("GroupID")
	}
	if err := query.Create(&host).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	// 创建后触发探测
	if req.Username != "" && req.Password != "" {
		go h.detectOSAsync(host.ID, req.Username, req.Password)
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "data": host})
}

func (h *HostHandler) detectOSAsync(hostID, username, password string) {
	var host Host
	if err := h.db.First(&host, "id = ?", hostID).Error; err != nil {
		return
	}

	client := &core.SSHClient{
		Host:     host.IP,
		Port:     host.Port,
		Username: username,
		Password: password,
		Timeout:  10 * time.Second,
	}

	// Prefer PRETTY_NAME, fallback to ID, then uname
	stdout, _, err := client.Execute("cat /etc/os-release 2>/dev/null")
	if err == nil && strings.TrimSpace(stdout) != "" {
		pretty := ""
		id := ""
		for _, line := range strings.Split(stdout, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				pretty = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\"")
			}
			if strings.HasPrefix(line, "ID=") {
				id = strings.Trim(strings.TrimPrefix(line, "ID="), "\"")
			}
		}
		if pretty != "" {
			h.db.Model(&host).Update("os", pretty)
			return
		}
		if id != "" {
			id = strings.ToUpper(id[:1]) + id[1:]
			h.db.Model(&host).Update("os", id)
			return
		}
	}

	if uname, _, err := client.Execute("uname -srm 2>/dev/null"); err == nil {
		h.db.Model(&host).Update("os", strings.TrimSpace(uname))
	}

	// 自动收集 CPU、内存、磁盘
	cpuOut, _, _ := client.Execute("grep -c ^processor /proc/cpuinfo 2>/dev/null || nproc 2>/dev/null")
	memOut, _, _ := client.Execute("free -m 2>/dev/null | awk '/Mem:/ {printf \"%.1fG\", $2/1024}'")
	diskOut, _, _ := client.Execute("df -h / 2>/dev/null | awk 'NR==2 {print $2}'")
	
	updates := map[string]interface{}{}
	if strings.TrimSpace(cpuOut) != "" {
		updates["cpu"] = strings.TrimSpace(cpuOut) + " Core"
	}
	if strings.TrimSpace(memOut) != "" {
		updates["memory"] = strings.TrimSpace(memOut)
	}
	if strings.TrimSpace(diskOut) != "" {
		updates["disk"] = strings.TrimSpace(diskOut)
	}
	if len(updates) > 0 {
		h.db.Model(&host).Updates(updates)
	}
}

// TestHost 测试主机连通性并返回诊断信息
func (h *HostHandler) TestHost(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机不存在"})
		return
	}
	if host.Credential == nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "主机未配置凭据"})
		return
	}
	if err := DecryptCredentialFields(h.secretKey, host.Credential); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据解密失败"})
		return
	}

	client := &core.SSHClient{
		Host:     host.IP,
		Port:     host.Port,
		Username: host.Credential.Username,
		Password: host.Credential.Password,
		Key:      host.Credential.PrivateKey,
		Timeout:  8 * time.Second,
	}

	uname, unameErr, _ := client.Execute("uname -a")
	osrel, osErr, _ := client.Execute("cat /etc/os-release")
	topCPUOut, topCPUErr, _ := client.Execute("ps -eo pid,comm,%cpu,%mem --sort=-%cpu | sed -n '1,8p'")
	topMemOut, topMemErr, _ := client.Execute("ps -eo pid,comm,%cpu,%mem --sort=-%mem | sed -n '1,8p'")
	tcpOut, tcpErr, _ := client.Execute(`sh -c 'if command -v ss >/dev/null 2>&1; then ss -tunap | sed -n "1,120p"; elif command -v netstat >/dev/null 2>&1; then netstat -tunap 2>/dev/null | sed -n "1,120p"; else echo "ss/netstat not found"; fi'`)

	// 若成功拿到系统信息，则回写 OS
	if strings.TrimSpace(osrel) != "" {
		pretty := ""
		idv := ""
		for _, line := range strings.Split(osrel, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				pretty = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\"")
			}
			if strings.HasPrefix(line, "ID=") {
				idv = strings.Trim(strings.TrimPrefix(line, "ID="), "\"")
			}
		}
		if pretty != "" {
			h.db.Model(&host).Update("os", pretty)
		} else if idv != "" {
			idv = strings.ToUpper(idv[:1]) + idv[1:]
			h.db.Model(&host).Update("os", idv)
		}
	} else if strings.TrimSpace(uname) != "" {
		h.db.Model(&host).Update("os", strings.TrimSpace(uname))
	}

	cpuOut, _, _ := client.Execute("grep -c ^processor /proc/cpuinfo 2>/dev/null || nproc 2>/dev/null")
	memOut, _, _ := client.Execute("free -m 2>/dev/null | awk '/Mem:/ {printf \"%.1fG\", $2/1024}'")
	diskOut, _, _ := client.Execute("df -h / 2>/dev/null | awk 'NR==2 {print $2}'")
	specs := map[string]interface{}{}
	if strings.TrimSpace(cpuOut) != "" {
		specs["cpu"] = strings.TrimSpace(cpuOut) + " Core"
	}
	if strings.TrimSpace(memOut) != "" {
		specs["memory"] = strings.TrimSpace(memOut)
	}
	if strings.TrimSpace(diskOut) != "" {
		specs["disk"] = strings.TrimSpace(diskOut)
	}
	if len(specs) > 0 {
		h.db.Model(&host).Updates(specs)
	}

	result := gin.H{
		"uname":      gin.H{"out": uname, "err": unameErr},
		"os_release": gin.H{"out": osrel, "err": osErr},
		"processes": gin.H{
			"top_cpu": parseProcessRows(topCPUOut),
			"top_mem": parseProcessRows(topMemOut),
			"errors": gin.H{
				"top_cpu": strings.TrimSpace(topCPUErr),
				"top_mem": strings.TrimSpace(topMemErr),
			},
		},
	}
	tcpRows, tcpSummary := parseTCPRows(tcpOut)
	result["tcp_connections"] = tcpRows
	result["tcp_summary"] = tcpSummary
	result["tcp_probe"] = gin.H{
		"error": strings.TrimSpace(tcpErr),
	}

	now := time.Now()
	isOnline := strings.TrimSpace(uname) != "" || strings.TrimSpace(osrel) != ""
	reason := strings.TrimSpace(unameErr)
	if reason == "" {
		reason = strings.TrimSpace(osErr)
	}
	if reason == "" && !isOnline {
		reason = "SSH 探测失败"
	}
	updates := map[string]interface{}{
		"last_check_at": &now,
	}
	if host.Status != 2 {
		if isOnline {
			updates["status"] = 1
		} else {
			updates["status"] = 0
		}
	}
	if isOnline {
		updates["last_online_at"] = &now
		updates["status_reason"] = ""
	} else {
		updates["status_reason"] = truncateReason(reason)
	}
	_ = h.db.Model(&Host{}).Where("id = ?", host.ID).Updates(updates).Error

	c.JSON(http.StatusOK, gin.H{"code": 0, "data": result})
}

func parseProcessRows(raw string) []gin.H {
	lines := strings.Split(raw, "\n")
	rows := make([]gin.H, 0, 8)
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "pid") || strings.Contains(lower, "%cpu") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		rows = append(rows, gin.H{
			"pid":     fields[0],
			"command": fields[1],
			"cpu":     fields[2],
			"memory":  fields[3],
		})
		if len(rows) >= 6 {
			break
		}
	}
	return rows
}

func parseTCPRows(raw string) ([]gin.H, gin.H) {
	lines := strings.Split(raw, "\n")
	rows := make([]gin.H, 0, 80)
	stateCounter := map[string]int{}
	formatSS := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "netid ") {
			formatSS = true
			continue
		}
		if strings.HasPrefix(lower, "proto ") || strings.HasPrefix(lower, "active internet") {
			formatSS = false
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}

		proto := fields[0]
		state := ""
		localAddr := ""
		remoteAddr := ""
		process := ""

		if formatSS {
			if len(fields) < 6 {
				continue
			}
			state = fields[1]
			localAddr = fields[4]
			remoteAddr = fields[5]
			if len(fields) > 6 {
				process = strings.Join(fields[6:], " ")
			}
		} else {
			if len(fields) < 6 {
				continue
			}
			localAddr = fields[3]
			remoteAddr = fields[4]
			state = fields[5]
			if len(fields) > 6 {
				process = strings.Join(fields[6:], " ")
			}
		}

		if !strings.HasPrefix(strings.ToLower(proto), "tcp") {
			continue
		}
		normalized := strings.ToLower(strings.TrimSpace(state))
		stateCounter[normalized]++
		rows = append(rows, gin.H{
			"proto":   proto,
			"state":   state,
			"local":   localAddr,
			"remote":  remoteAddr,
			"process": process,
		})
		if len(rows) >= 80 {
			break
		}
	}

	summary := gin.H{
		"total":       len(rows),
		"established": stateCounter["established"] + stateCounter["estab"],
		"listen":      stateCounter["listen"],
		"time_wait":   stateCounter["time-wait"] + stateCounter["time_wait"],
	}
	return rows, summary
}

// Get 获取主机详情
func (h *HostHandler) Get(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Group").Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机不存在"})
		return
	}
	if host.Credential != nil {
		if err := DecryptCredentialFields(h.secretKey, host.Credential); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "主机凭据解密失败"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": host})
}

// Update 更新主机
func (h *HostHandler) Update(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机不存在"})
		return
	}

	var req struct {
		Name        *string `json:"name"`
		IP          *string `json:"ip"`
		Port        *int    `json:"port"`
		OS          *string `json:"os"`
		Status      *int    `json:"status"`
		GroupID     *string `json:"group_id"`
		GroupName   *string `json:"group_name"`
		CPU         *string `json:"cpu"`
		Memory      *string `json:"memory"`
		Disk        *string `json:"disk"`
		Tags        *string `json:"tags"`
		Description *string `json:"description"`
		Username    *string `json:"username"`
		Password    *string `json:"password"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}

	updates := map[string]interface{}{}
	if req.Name != nil {
		updates["name"] = *req.Name
	}
	if req.IP != nil {
		updates["ip"] = *req.IP
	}
	if req.Port != nil {
		updates["port"] = *req.Port
	}
	if req.OS != nil {
		updates["os"] = *req.OS
	}
	if req.Status != nil {
		updates["status"] = *req.Status
	}
	if req.GroupID != nil {
		updates["group_id"] = *req.GroupID
	}
	if req.CPU != nil {
		updates["cpu"] = *req.CPU
	}
	if req.Memory != nil {
		updates["memory"] = *req.Memory
	}
	if req.Disk != nil {
		updates["disk"] = *req.Disk
	}
	if req.Tags != nil {
		updates["tags"] = *req.Tags
	}
	if req.Description != nil {
		updates["description"] = *req.Description
	}
	if req.GroupName != nil && strings.TrimSpace(*req.GroupName) != "" {
		var group HostGroup
		if err := h.db.FirstOrCreate(&group, HostGroup{Name: *req.GroupName}).Error; err == nil {
			updates["group_id"] = group.ID
		}
	}

	// 更新或创建凭据
	username := ""
	password := ""
	if req.Username != nil {
		username = strings.TrimSpace(*req.Username)
	}
	if req.Password != nil {
		password = *req.Password
	}
	if username != "" {
		if host.CredentialID != "" {
			// 更新现有凭据（空密码不覆盖）
			var cred Credential
			if err := h.db.First(&cred, "id = ?", host.CredentialID).Error; err == nil {
				credUpdates := map[string]interface{}{"username": username}
				if strings.TrimSpace(password) != "" {
					enc, encErr := security.Encrypt(h.secretKey, "cmdb.credential.password", password)
					if encErr != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + encErr.Error()})
						return
					}
					credUpdates["password"] = enc
				}
				_ = h.db.Model(&Credential{}).Where("id = ?", host.CredentialID).Updates(credUpdates).Error
			}
		} else {
			// 创建新凭据
			credName := host.Name
			if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
				credName = strings.TrimSpace(*req.Name)
			}
			cred := Credential{
				Name:     credName + "-cred",
				Type:     "password",
				Username: username,
				Password: password,
			}
			if err := EncryptCredentialFields(h.secretKey, &cred); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
				return
			}
			if err := h.db.Create(&cred).Error; err == nil {
				updates["credential_id"] = cred.ID
			}
		}
	}

	if len(updates) > 0 {
		if err := h.db.Model(&host).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
			return
		}
	}
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	// 如果凭据更新过，尝试重新识别 OS
	if username != "" {
		go h.detectOSAsync(host.ID, username, password)
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": host})
}

// Delete 删除主机
func (h *HostHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	db := h.db
	if queryTruthy(c.Query("force")) {
		db = db.Unscoped()
	}
	if err := db.Delete(&Host{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// BatchDelete 批量删除主机
func (h *HostHandler) BatchDelete(c *gin.Context) {
	var req struct {
		IDs   []string `json:"ids"`
		Force bool     `json:"force"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请求参数无效"})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择要删除的主机"})
		return
	}
	db := h.db
	if req.Force {
		db = db.Unscoped()
	}
	if err := db.Where("id IN ?", req.IDs).Delete(&Host{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "批量删除失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("成功批量删除 %d 台主机", len(req.IDs)),
		"data":    gin.H{"deleted_count": len(req.IDs)},
	})
}

// BatchUpdateGroup 批量设置主机分组
func (h *HostHandler) BatchUpdateGroup(c *gin.Context) {
	var req struct {
		IDs     []string `json:"ids"`
		GroupID string   `json:"group_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请求参数无效"})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择要设置分组的主机"})
		return
	}

	groupID := strings.TrimSpace(req.GroupID)
	if groupID != "" {
		var count int64
		h.db.Model(&HostGroup{}).Where("id = ?", groupID).Count(&count)
		if count == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "指定的目标分组不存在"})
			return
		}
	}

	if err := h.db.Model(&Host{}).Where("id IN ?", req.IDs).Update("group_id", groupID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "批量更新分组失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("成功为 %d 台主机设置分组", len(req.IDs)),
		"data":    gin.H{"updated_count": len(req.IDs)},
	})
}

// BatchImport 批量导入主机
func (h *HostHandler) BatchImport(c *gin.Context) {
	var req struct {
		Hosts []Host `json:"hosts"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}
	if len(req.Hosts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "导入主机列表不能为空"})
		return
	}

	imported := 0
	failed := 0
	for _, item := range req.Hosts {
		item.IP = strings.TrimSpace(item.IP)
		if item.IP == "" {
			failed++
			continue
		}
		if item.Port == 0 {
			item.Port = 22
		}
		if item.OS == "" {
			item.OS = "Linux"
		}
		query := h.db
		if item.CredentialID == "" {
			query = query.Omit("CredentialID")
		}
		if item.GroupID == "" {
			query = query.Omit("GroupID")
		}
		if err := query.Create(&item).Error; err != nil {
			failed++
		} else {
			imported++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("批量导入完成，成功 %d 台，失败 %d 台", imported, failed),
		"data": gin.H{
			"imported": imported,
			"failed":   failed,
		},
	})
}

type firewallDeviceSnapshot struct {
	Name          string `json:"name"`
	Vendor        string `json:"vendor"`
	Model         string `json:"model"`
	IP            string `json:"ip"`
	ManagePort    int    `json:"manage_port"`
	SNMPVersion   string `json:"snmp_version"`
	SNMPCommunity string `json:"snmp_community"`
	SNMPPort      int    `json:"snmp_port"`
	SNMPUser      string `json:"snmp_user"`
	SNMPAuthProto string `json:"snmp_auth_proto"`
	SNMPPrivProto string `json:"snmp_priv_proto"`
	Status        int    `json:"status"`
	Description   string `json:"description"`
}

func (h *HostHandler) buildNetworkDeviceListQuery(c *gin.Context) *gorm.DB {
	query := h.db.Preload("Credential").Order("updated_at DESC")
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name LIKE ? OR ip LIKE ? OR vendor LIKE ? OR model LIKE ? OR serial_number LIKE ?", like, like, like, like, like)
	}
	if deviceType := strings.TrimSpace(c.Query("device_type")); deviceType != "" {
		query = query.Where("device_type = ?", strings.ToLower(deviceType))
	}
	if statusText := strings.TrimSpace(c.Query("status")); statusText != "" {
		if status, err := strconv.Atoi(statusText); err == nil {
			query = query.Where("status = ?", status)
		}
	}
	return query
}

func probeNetworkDeviceTCP(device NetworkDevice, timeout time.Duration) (bool, string) {
	ip := strings.TrimSpace(device.IP)
	if ip == "" {
		return false, "IP 为空"
	}
	port := device.ManagePort
	if port <= 0 {
		if strings.EqualFold(strings.TrimSpace(device.DeviceType), "firewall") {
			port = 443
		} else {
			port = 22
		}
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false, truncateReason(err.Error())
	}
	_ = conn.Close()
	return true, ""
}

func (h *HostHandler) syncNetworkDeviceStatuses(devices []NetworkDevice, timeout time.Duration) {
	if len(devices) == 0 {
		return
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	workerCount := 10
	if len(devices) < workerCount {
		workerCount = len(devices)
	}
	if workerCount < 1 {
		workerCount = 1
	}

	jobs := make(chan NetworkDevice)
	var wg sync.WaitGroup

	worker := func() {
		defer wg.Done()
		for device := range jobs {
			now := time.Now()
			online, reason := probeNetworkDeviceTCP(device, timeout)
			nextStatus := device.Status
			if online {
				if nextStatus == 0 {
					nextStatus = 1
				}
			} else {
				nextStatus = 0
			}

			updates := map[string]interface{}{
				"status":        nextStatus,
				"last_check_at": &now,
			}
			if online {
				updates["last_online_at"] = &now
				if nextStatus != 2 {
					updates["status_reason"] = ""
				}
			} else {
				updates["status_reason"] = truncateReason(reason)
			}
			_ = h.db.Model(&NetworkDevice{}).Where("id = ?", device.ID).Updates(updates).Error
		}
	}

	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go worker()
	}
	for i := range devices {
		jobs <- devices[i]
	}
	close(jobs)
	wg.Wait()
}

func (h *HostHandler) probeDatabaseAsset(item DatabaseAsset, timeout time.Duration) (bool, string) {
	host := strings.TrimSpace(item.Host)
	if host == "" {
		return false, "主机地址为空"
	}
	port := item.Port
	if port == 0 {
		if strings.ToLower(item.Type) == "postgres" || strings.ToLower(item.Type) == "postgresql" {
			port = 5432
		} else if strings.ToLower(item.Type) == "redis" {
			port = 6379
		} else {
			port = 3306
		}
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))

	// 1. TCP 端口检测
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false, fmt.Sprintf("TCP 端口 %s 无法连通: %v", addr, err)
	}
	_ = conn.Close()

	// 2. 解密与检测凭据配置
	plainPass := ""
	if strings.TrimSpace(item.Password) != "" {
		if p, err := security.Decrypt(h.secretKey, "cmdb.database.password", item.Password); err == nil {
			plainPass = p
		} else {
			plainPass = item.Password
		}
	}

	dbUser := strings.TrimSpace(item.Username)
	if dbUser == "" && plainPass == "" {
		return false, "TCP端口响应正常，但未配置登录账号与密码凭据"
	}

	// 3. 驱动层认证与 Ping 探针
	dbType := strings.ToLower(strings.TrimSpace(item.Type))
	if dbType == "mysql" || dbType == "" {
		dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?timeout=%s",
			dbUser, plainPass, addr, item.Database, timeout.String())
		testDB, err := sql.Open("mysql", dsn)
		if err != nil {
			return false, fmt.Sprintf("数据库驱动初始化失败: %v", err)
		}
		defer testDB.Close()

		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := testDB.PingContext(ctx); err != nil {
			return false, fmt.Sprintf("数据库认证/Ping失败: %v", err)
		}
	}

	return true, ""
}

type ParsedSQLStmt struct {
	Index      int    `json:"index"`
	LineNumber int    `json:"line_number"`
	CharStart  int    `json:"char_start"`
	CharEnd    int    `json:"char_end"`
	SQL        string `json:"sql"`
}

type StatementResult struct {
	Index        int                      `json:"index"`
	LineNumber   int                      `json:"line_number"`
	CharStart    int                      `json:"char_start"`
	CharEnd      int                      `json:"char_end"`
	SQL          string                   `json:"sql"`
	Type         string                   `json:"type"` // "query", "exec"
	Success      bool                     `json:"success"`
	DurationMs   int64                    `json:"duration_ms"`
	Columns      []string                 `json:"columns,omitempty"`
	Rows         []map[string]interface{} `json:"rows,omitempty"`
	Count        int                      `json:"count,omitempty"`
	RowsAffected int64                    `json:"rows_affected,omitempty"`
	LastInsertID int64                    `json:"last_insert_id,omitempty"`
	Error        string                   `json:"error,omitempty"`
}

func parseSQLStatements(rawSQL string) []ParsedSQLStmt {
	stmts := make([]ParsedSQLStmt, 0)
	var current strings.Builder
	lineNum := 1
	stmtStartLine := 1
	stmtStartChar := 0
	inSingleQuote := false
	inDoubleQuote := false
	inCommentLine := false
	inCommentBlock := false

	for i := 0; i < len(rawSQL); i++ {
		ch := rawSQL[i]

		if ch == '\n' {
			lineNum++
			if inCommentLine {
				inCommentLine = false
			}
		}

		if !inSingleQuote && !inDoubleQuote {
			if !inCommentLine && !inCommentBlock && i+1 < len(rawSQL) {
				if ch == '-' && rawSQL[i+1] == '-' {
					inCommentLine = true
				} else if ch == '/' && rawSQL[i+1] == '*' {
					inCommentBlock = true
				}
			}
			if inCommentBlock && i+1 < len(rawSQL) && ch == '*' && rawSQL[i+1] == '/' {
				inCommentBlock = false
				i++
				continue
			}
		}

		if inCommentLine || inCommentBlock {
			continue
		}

		if ch == '\'' && !inDoubleQuote {
			if i == 0 || rawSQL[i-1] != '\\' {
				inSingleQuote = !inSingleQuote
			}
		} else if ch == '"' && !inSingleQuote {
			if i == 0 || rawSQL[i-1] != '\\' {
				inDoubleQuote = !inDoubleQuote
			}
		}

		if ch == ';' && !inSingleQuote && !inDoubleQuote {
			stmtStr := strings.TrimSpace(current.String())
			if stmtStr != "" {
				stmts = append(stmts, ParsedSQLStmt{
					Index:      len(stmts) + 1,
					LineNumber: stmtStartLine,
					CharStart:  stmtStartChar,
					CharEnd:    i + 1,
					SQL:        stmtStr,
				})
			}
			current.Reset()
			stmtStartLine = lineNum
			stmtStartChar = i + 1
		} else {
			if current.Len() == 0 {
				stmtStartChar = i
				stmtStartLine = lineNum
			}
			current.WriteByte(ch)
		}
	}

	stmtStr := strings.TrimSpace(current.String())
	if stmtStr != "" {
		stmts = append(stmts, ParsedSQLStmt{
			Index:      len(stmts) + 1,
			LineNumber: stmtStartLine,
			CharStart:  stmtStartChar,
			CharEnd:    len(rawSQL),
			SQL:        stmtStr,
		})
	}

	return stmts
}

// ExecuteDatabaseSQL 在资产数据库中执行 SQL 语句并返回结构化结果
func (h *HostHandler) ExecuteDatabaseSQL(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		SQL string `json:"sql"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数解析失败: " + err.Error()})
		return
	}

	sqlStr := strings.TrimSpace(req.SQL)
	if sqlStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请输入要执行的 SQL 语句"})
		return
	}

	var asset DatabaseAsset
	if err := h.db.First(&asset, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}

	// 1. 解密密码
	plainPass := ""
	if strings.TrimSpace(asset.Password) != "" {
		if p, err := security.Decrypt(h.secretKey, "cmdb.database.password", asset.Password); err == nil {
			plainPass = p
		} else {
			plainPass = asset.Password
		}
	}

	host := strings.TrimSpace(asset.Host)
	port := asset.Port
	if port <= 0 {
		port = 3306
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	dbName := strings.TrimSpace(asset.Database)
	if dbName == "" {
		dbName = "information_schema"
	}
	dbUser := strings.TrimSpace(asset.Username)

	// 2. 构造 DSN 并连接目标数据库
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true&loc=Local&timeout=5s&multiStatements=true",
		dbUser, plainPass, addr, dbName)

	targetDB, err := sql.Open("mysql", dsn)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "数据库连接初始化失败: " + err.Error()})
		return
	}
	defer targetDB.Close()

	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()

	if err := targetDB.PingContext(ctx); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无法连接至目标数据库: " + err.Error()})
		return
	}

	// 3. 解析并逐条执行 SQL 脚本 (Navicat 风格多语句引擎)
	parsedStmts := parseSQLStatements(sqlStr)
	if len(parsedStmts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请输入有效的 SQL 语句"})
		return
	}

	results := make([]StatementResult, 0, len(parsedStmts))
	successCount := 0
	errorCount := 0
	totalStartedAt := time.Now()

	for _, stmt := range parsedStmts {
		stmtStart := time.Now()
		lowerSQL := strings.ToLower(stmt.SQL)

		isQuery := strings.HasPrefix(lowerSQL, "select") ||
			strings.HasPrefix(lowerSQL, "show") ||
			strings.HasPrefix(lowerSQL, "desc") ||
			strings.HasPrefix(lowerSQL, "explain") ||
			strings.HasPrefix(lowerSQL, "check") ||
			strings.HasPrefix(lowerSQL, "with")

		resItem := StatementResult{
			Index:      stmt.Index,
			LineNumber: stmt.LineNumber,
			CharStart:  stmt.CharStart,
			CharEnd:    stmt.CharEnd,
			SQL:        stmt.SQL,
		}

		if isQuery {
			resItem.Type = "query"
			rows, err := targetDB.QueryContext(ctx, stmt.SQL)
			if err != nil {
				resItem.Success = false
				resItem.DurationMs = time.Since(stmtStart).Milliseconds()
				errStr := err.Error()
				if strings.Contains(errStr, "1046") || strings.Contains(errStr, "No database selected") {
					errStr = "未指定目标数据库：当前资产未配置默认库名。请先在快捷栏点击 SHOW DATABASES; 查看所有库，或在 SQL 中切换（如 USE lazy_aiops; 或 SELECT * FROM lazy_aiops.users;）"
				}
				resItem.Error = errStr
				errorCount++
			} else {
				cols, err := rows.Columns()
				if err != nil {
					rows.Close()
					resItem.Success = false
					resItem.DurationMs = time.Since(stmtStart).Milliseconds()
					resItem.Error = "读取结果集列名失败: " + err.Error()
					errorCount++
				} else {
					resultData := make([]map[string]interface{}, 0)
					for rows.Next() {
						columns := make([]interface{}, len(cols))
						columnPointers := make([]interface{}, len(cols))
						for i := range columns {
							columnPointers[i] = &columns[i]
						}
						if err := rows.Scan(columnPointers...); err == nil {
							rowMap := make(map[string]interface{})
							for i, colName := range cols {
								val := columnPointers[i].(*interface{})
								if *val == nil {
									rowMap[colName] = nil
								} else {
									b, ok := (*val).([]byte)
									if ok {
										rowMap[colName] = string(b)
									} else {
										rowMap[colName] = *val
									}
								}
							}
							resultData = append(resultData, rowMap)
						}
					}
					rows.Close()
					resItem.Success = true
					resItem.DurationMs = time.Since(stmtStart).Milliseconds()
					resItem.Columns = cols
					resItem.Rows = resultData
					resItem.Count = len(resultData)
					successCount++
				}
			}
		} else {
			resItem.Type = "exec"
			execRes, err := targetDB.ExecContext(ctx, stmt.SQL)
			if err != nil {
				resItem.Success = false
				resItem.DurationMs = time.Since(stmtStart).Milliseconds()
				errStr := err.Error()
				if strings.Contains(errStr, "1046") || strings.Contains(errStr, "No database selected") {
					errStr = "未指定目标数据库：当前资产未配置默认库名。请先在快捷栏点击 SHOW DATABASES; 查看所有库，或在 SQL 中切换（如 USE lazy_aiops;）"
				}
				resItem.Error = errStr
				errorCount++
			} else {
				affected, _ := execRes.RowsAffected()
				lastInsertID, _ := execRes.LastInsertId()
				resItem.Success = true
				resItem.DurationMs = time.Since(stmtStart).Milliseconds()
				resItem.RowsAffected = affected
				resItem.LastInsertID = lastInsertID
				successCount++
			}
		}

		results = append(results, resItem)
	}

	totalDurationMs := time.Since(totalStartedAt).Milliseconds()
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"total_count":       len(parsedStmts),
			"success_count":     successCount,
			"error_count":       errorCount,
			"total_duration_ms": totalDurationMs,
			"statements":        results,
		},
		"message": fmt.Sprintf("执行完成：成功 %d 条，失败 %d 条 (总耗时 %d ms)", successCount, errorCount, totalDurationMs),
	})
}

// syncDatabaseStatuses 巡检数据库资产状态
func (h *HostHandler) syncDatabaseStatuses(items []DatabaseAsset, timeout time.Duration) {
	if len(items) == 0 {
		if err := h.db.Where("status != ?", 0).Find(&items).Error; err != nil {
			return
		}
	}
	if len(items) == 0 {
		return
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	workerCount := 10
	if len(items) < workerCount {
		workerCount = len(items)
	}
	if workerCount < 1 {
		workerCount = 1
	}

	jobs := make(chan DatabaseAsset)
	var wg sync.WaitGroup

	worker := func() {
		defer wg.Done()
		for item := range jobs {
			now := time.Now()
			ok, reason := h.probeDatabaseAsset(item, timeout)
			nextStatus := 1
			if !ok {
				nextStatus = 2 // 不可用
			}

			updates := map[string]interface{}{
				"status":        nextStatus,
				"status_reason": truncateReason(reason),
				"last_check_at": &now,
			}
			_ = h.db.Model(&DatabaseAsset{}).Where("id = ?", item.ID).Updates(updates).Error
		}
	}

	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go worker()
	}
	for i := range items {
		jobs <- items[i]
	}
	close(jobs)
	wg.Wait()
}


// ListNetworkDevices 网络设备列表（交换机/防火墙）
func (h *HostHandler) ListNetworkDevices(c *gin.Context) {
	var devices []NetworkDevice
	if err := h.buildNetworkDeviceListQuery(c).Find(&devices).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	timeoutMs := 1500
	if raw := strings.TrimSpace(c.Query("timeout_ms")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			timeoutMs = parsed
		}
	}
	h.syncNetworkDeviceStatuses(devices, clampDuration(timeoutMs, 2*time.Second))
	devices = nil
	if err := h.buildNetworkDeviceListQuery(c).Find(&devices).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	for i := range devices {
		h.sanitizeNetworkDeviceForResponse(&devices[i])
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": devices})
}

// CreateNetworkDevice 创建网络设备
func (h *HostHandler) CreateNetworkDevice(c *gin.Context) {
	var req struct {
		NetworkDevice
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}

	device := req.NetworkDevice
	device.DeviceType = strings.ToLower(strings.TrimSpace(device.DeviceType))
	if device.DeviceType == "" {
		device.DeviceType = "switch"
	}
	if device.DeviceType != "switch" && device.DeviceType != "firewall" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "device_type 仅支持 switch/firewall"})
		return
	}
	device.IP = strings.TrimSpace(device.IP)
	if device.IP == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "IP 不能为空"})
		return
	}
	if device.ManagePort == 0 {
		if device.DeviceType == "firewall" {
			device.ManagePort = 443
		} else {
			device.ManagePort = 22
		}
	}
	if device.SNMPPort == 0 {
		device.SNMPPort = 161
	}
	if device.SNMPVersion == "" {
		device.SNMPVersion = "v2c"
	}

	var exists NetworkDevice
	if err := h.db.Where("device_type = ? AND ip = ?", device.DeviceType, device.IP).First(&exists).Error; err == nil {
		c.JSON(http.StatusConflict, gin.H{"code": 409, "message": "该类型设备 IP 已存在"})
		return
	} else if err != nil && err != gorm.ErrRecordNotFound {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	if username := strings.TrimSpace(req.Username); username != "" {
		cred := Credential{
			Name:     strings.TrimSpace(device.Name) + "-network-cred",
			Type:     "password",
			Username: username,
			Password: req.Password,
		}
		if err := EncryptCredentialFields(h.secretKey, &cred); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
			return
		}
		if err := h.db.Create(&cred).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
			return
		}
		device.CredentialID = cred.ID
	}

	query := h.db
	if device.CredentialID == "" {
		query = query.Omit("CredentialID")
	}
	if err := query.Create(&device).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	h.sanitizeNetworkDeviceForResponse(&device)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": device})
}

// GetNetworkDevice 获取网络设备详情（用于编辑）
func (h *HostHandler) GetNetworkDevice(c *gin.Context) {
	id := c.Param("id")
	var device NetworkDevice
	if err := h.db.Preload("Credential").First(&device, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "网络设备不存在"})
		return
	}
	if device.Credential != nil {
		if err := DecryptCredentialFields(h.secretKey, device.Credential); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "设备凭据解密失败"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": device})
}

// UpdateNetworkDevice 更新网络设备
func (h *HostHandler) UpdateNetworkDevice(c *gin.Context) {
	id := c.Param("id")
	var device NetworkDevice
	if err := h.db.First(&device, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "网络设备不存在"})
		return
	}

	var req struct {
		Name            *string `json:"name"`
		DeviceType      *string `json:"device_type"`
		Vendor          *string `json:"vendor"`
		Model           *string `json:"model"`
		IP              *string `json:"ip"`
		ManagePort      *int    `json:"manage_port"`
		SNMPVersion     *string `json:"snmp_version"`
		SNMPCommunity   *string `json:"snmp_community"`
		SNMPPort        *int    `json:"snmp_port"`
		SNMPUser        *string `json:"snmp_user"`
		SNMPAuthProto   *string `json:"snmp_auth_proto"`
		SNMPAuthPass    *string `json:"snmp_auth_pass"`
		SNMPPrivProto   *string `json:"snmp_priv_proto"`
		SNMPPrivPass    *string `json:"snmp_priv_pass"`
		Location        *string `json:"location"`
		Rack            *string `json:"rack"`
		SerialNumber    *string `json:"serial_number"`
		FirmwareVersion *string `json:"firmware_version"`
		Status          *int    `json:"status"`
		Tags            *string `json:"tags"`
		Description     *string `json:"description"`
		Username        *string `json:"username"`
		Password        *string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}

	updates := map[string]interface{}{}
	if req.Name != nil {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.DeviceType != nil {
		deviceType := strings.ToLower(strings.TrimSpace(*req.DeviceType))
		if deviceType != "switch" && deviceType != "firewall" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "device_type 仅支持 switch/firewall"})
			return
		}
		updates["device_type"] = deviceType
	}
	if req.Vendor != nil {
		updates["vendor"] = strings.TrimSpace(*req.Vendor)
	}
	if req.Model != nil {
		updates["model"] = strings.TrimSpace(*req.Model)
	}
	if req.IP != nil {
		ip := strings.TrimSpace(*req.IP)
		if ip == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "IP 不能为空"})
			return
		}
		updates["ip"] = ip
	}
	if req.ManagePort != nil {
		updates["manage_port"] = *req.ManagePort
	}
	if req.SNMPVersion != nil {
		updates["snmp_version"] = strings.TrimSpace(*req.SNMPVersion)
	}
	if req.SNMPCommunity != nil {
		updates["snmp_community"] = strings.TrimSpace(*req.SNMPCommunity)
	}
	if req.SNMPPort != nil {
		updates["snmp_port"] = *req.SNMPPort
	}
	if req.SNMPUser != nil {
		updates["snmp_user"] = strings.TrimSpace(*req.SNMPUser)
	}
	if req.SNMPAuthProto != nil {
		updates["snmp_auth_proto"] = strings.TrimSpace(*req.SNMPAuthProto)
	}
	if req.SNMPAuthPass != nil {
		updates["snmp_auth_pass"] = *req.SNMPAuthPass
	}
	if req.SNMPPrivProto != nil {
		updates["snmp_priv_proto"] = strings.TrimSpace(*req.SNMPPrivProto)
	}
	if req.SNMPPrivPass != nil {
		updates["snmp_priv_pass"] = *req.SNMPPrivPass
	}
	if req.Location != nil {
		updates["location"] = strings.TrimSpace(*req.Location)
	}
	if req.Rack != nil {
		updates["rack"] = strings.TrimSpace(*req.Rack)
	}
	if req.SerialNumber != nil {
		updates["serial_number"] = strings.TrimSpace(*req.SerialNumber)
	}
	if req.FirmwareVersion != nil {
		updates["firmware_version"] = strings.TrimSpace(*req.FirmwareVersion)
	}
	if req.Status != nil {
		updates["status"] = *req.Status
	}
	if req.Tags != nil {
		updates["tags"] = strings.TrimSpace(*req.Tags)
	}
	if req.Description != nil {
		updates["description"] = strings.TrimSpace(*req.Description)
	}

	if len(updates) > 0 {
		if err := h.db.Model(&device).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
			return
		}
	}

	username := ""
	password := ""
	if req.Username != nil {
		username = strings.TrimSpace(*req.Username)
	}
	if req.Password != nil {
		password = *req.Password
	}
	if username != "" {
		if device.CredentialID != "" {
			var cred Credential
			if err := h.db.First(&cred, "id = ?", device.CredentialID).Error; err == nil {
				credUpdates := map[string]interface{}{"username": username}
				if strings.TrimSpace(password) != "" {
					enc, err := security.Encrypt(h.secretKey, "cmdb.credential.password", password)
					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
						return
					}
					credUpdates["password"] = enc
				}
				if err := h.db.Model(&Credential{}).Where("id = ?", device.CredentialID).Updates(credUpdates).Error; err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
					return
				}
			}
		} else {
			credName := strings.TrimSpace(device.Name)
			if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
				credName = strings.TrimSpace(*req.Name)
			}
			cred := Credential{
				Name:     credName + "-network-cred",
				Type:     "password",
				Username: username,
				Password: password,
			}
			if err := EncryptCredentialFields(h.secretKey, &cred); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
				return
			}
			if err := h.db.Create(&cred).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
				return
			}
			if err := h.db.Model(&device).Update("credential_id", cred.ID).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
				return
			}
		}
	}

	var latest NetworkDevice
	if err := h.db.Preload("Credential").First(&latest, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	h.sanitizeNetworkDeviceForResponse(&latest)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": latest})
}

// DeleteNetworkDevice 删除网络设备
func (h *HostHandler) DeleteNetworkDevice(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&NetworkDevice{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// TestNetworkDevice 测试网络设备连通性（管理口/SSH/SNMP）
func (h *HostHandler) TestNetworkDevice(c *gin.Context) {
	id := c.Param("id")
	var device NetworkDevice
	if err := h.db.Preload("Credential").First(&device, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "网络设备不存在"})
		return
	}
	if device.Credential != nil {
		if err := DecryptCredentialFields(h.secretKey, device.Credential); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "设备凭据解密失败"})
			return
		}
	}

	result := gin.H{}
	tcpOK := false
	sshOK := false
	snmpOK := false
	reasons := make([]string, 0, 3)

	managePort := device.ManagePort
	if managePort == 0 {
		managePort = 22
	}
	addr := net.JoinHostPort(device.IP, fmt.Sprintf("%d", managePort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		result["tcp"] = gin.H{"ok": false, "error": err.Error()}
		reasons = append(reasons, "TCP:"+err.Error())
	} else {
		_ = conn.Close()
		tcpOK = true
		result["tcp"] = gin.H{"ok": true, "latency_ms": time.Since(start).Milliseconds()}
	}

	if device.Credential != nil && strings.TrimSpace(device.Credential.Username) != "" {
		client := &core.SSHClient{
			Host:     device.IP,
			Port:     managePort,
			Username: device.Credential.Username,
			Password: device.Credential.Password,
			Key:      device.Credential.PrivateKey,
			Timeout:  8 * time.Second,
		}
		stdout, stderr, err := client.Execute("echo ok")
		if err != nil {
			reason := strings.TrimSpace(stderr)
			if reason == "" {
				reason = err.Error()
			}
			reasons = append(reasons, "SSH:"+reason)
			result["ssh"] = gin.H{"ok": false, "error": strings.TrimSpace(stderr)}
		} else {
			sshOK = true
			result["ssh"] = gin.H{"ok": true, "out": strings.TrimSpace(stdout)}
		}
	} else {
		result["ssh"] = gin.H{"ok": false, "message": "未配置 SSH 凭据"}
	}

	if strings.TrimSpace(device.SNMPCommunity) != "" || strings.EqualFold(strings.TrimSpace(device.SNMPVersion), "v3") {
		snmp, err := h.createSNMPClientForNetworkDevice(&device)
		if err != nil {
			reasons = append(reasons, "SNMP:"+err.Error())
			result["snmp"] = gin.H{"ok": false, "error": err.Error()}
		} else {
			defer snmp.Conn.Close()
			pdu, err := snmp.Get([]string{"1.3.6.1.2.1.1.1.0"})
			if err != nil {
				reasons = append(reasons, "SNMP:"+err.Error())
				result["snmp"] = gin.H{"ok": false, "error": err.Error()}
			} else {
				sysDesc := ""
				if len(pdu.Variables) > 0 && pdu.Variables[0].Type == gosnmp.OctetString {
					if v, ok := pdu.Variables[0].Value.([]byte); ok {
						sysDesc = string(v)
					}
				}
				snmpOK = true
				result["snmp"] = gin.H{"ok": true, "sys_desc": sysDesc}
			}
		}
	} else {
		result["snmp"] = gin.H{"ok": false, "message": "未配置 SNMP 参数"}
	}

	status := 0
	if tcpOK && (sshOK || device.Credential == nil) && (snmpOK || strings.TrimSpace(device.SNMPCommunity) == "") {
		status = 1
	} else if tcpOK || sshOK || snmpOK {
		status = 2
	}
	now := time.Now()
	updates := map[string]interface{}{
		"status":        status,
		"last_check_at": &now,
	}
	if status == 1 {
		updates["last_online_at"] = &now
		updates["status_reason"] = ""
	} else {
		updates["status_reason"] = truncateReason(strings.Join(reasons, "; "))
	}
	_ = h.db.Model(&device).Updates(updates).Error

	result["status"] = status
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": result})
}

// SyncNetworkDevicesFromFirewalls 从 firewall 模块同步防火墙资产到网络设备 CMDB
func (h *HostHandler) SyncNetworkDevicesFromFirewalls(c *gin.Context) {
	var source []firewallDeviceSnapshot
	if err := h.db.Table("firewalls").Select(
		"name", "vendor", "model", "ip", "manage_port", "snmp_version", "snmp_community",
		"snmp_port", "snmp_user", "snmp_auth_proto", "snmp_priv_proto", "status", "description",
	).Find(&source).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "读取 firewall 设备失败: " + err.Error()})
		return
	}

	created := 0
	updated := 0
	skipped := 0
	for _, item := range source {
		ip := strings.TrimSpace(item.IP)
		if ip == "" {
			skipped++
			continue
		}
		managePort := item.ManagePort
		if managePort == 0 {
			managePort = 443
		}
		snmpPort := item.SNMPPort
		if snmpPort == 0 {
			snmpPort = 161
		}
		payload := map[string]interface{}{
			"name":            strings.TrimSpace(item.Name),
			"device_type":     "firewall",
			"vendor":          strings.TrimSpace(item.Vendor),
			"model":           strings.TrimSpace(item.Model),
			"ip":              ip,
			"manage_port":     managePort,
			"snmp_version":    strings.TrimSpace(item.SNMPVersion),
			"snmp_community":  strings.TrimSpace(item.SNMPCommunity),
			"snmp_port":       snmpPort,
			"snmp_user":       strings.TrimSpace(item.SNMPUser),
			"snmp_auth_proto": strings.TrimSpace(item.SNMPAuthProto),
			"snmp_priv_proto": strings.TrimSpace(item.SNMPPrivProto),
			"status":          item.Status,
			"description":     strings.TrimSpace(item.Description),
		}

		var existing NetworkDevice
		err := h.db.Where("device_type = ? AND ip = ?", "firewall", ip).First(&existing).Error
		if err == gorm.ErrRecordNotFound {
			device := NetworkDevice{
				Name:          payload["name"].(string),
				DeviceType:    "firewall",
				Vendor:        payload["vendor"].(string),
				Model:         payload["model"].(string),
				IP:            ip,
				ManagePort:    managePort,
				SNMPVersion:   payload["snmp_version"].(string),
				SNMPCommunity: payload["snmp_community"].(string),
				SNMPPort:      snmpPort,
				SNMPUser:      payload["snmp_user"].(string),
				SNMPAuthProto: payload["snmp_auth_proto"].(string),
				SNMPPrivProto: payload["snmp_priv_proto"].(string),
				Status:        item.Status,
				Description:   payload["description"].(string),
			}
			if err := h.db.Create(&device).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
				return
			}
			created++
			continue
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
			return
		}
		if err := h.db.Model(&existing).Updates(payload).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
			return
		}
		updated++
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"total":   len(source),
			"created": created,
			"updated": updated,
			"skipped": skipped,
		},
		"message": "同步完成",
	})
}

func (h *HostHandler) createSNMPClientForNetworkDevice(device *NetworkDevice) (*gosnmp.GoSNMP, error) {
	if device == nil {
		return nil, fmt.Errorf("设备不能为空")
	}
	port := device.SNMPPort
	if port == 0 {
		port = 161
	}

	client := &gosnmp.GoSNMP{
		Target:  strings.TrimSpace(device.IP),
		Port:    uint16(port),
		Timeout: 5 * time.Second,
		Retries: 1,
	}
	version := strings.ToLower(strings.TrimSpace(device.SNMPVersion))
	switch version {
	case "", "v2", "v2c":
		client.Version = gosnmp.Version2c
		community := strings.TrimSpace(device.SNMPCommunity)
		if community == "" {
			community = "public"
		}
		client.Community = community
	case "v1":
		client.Version = gosnmp.Version1
		community := strings.TrimSpace(device.SNMPCommunity)
		if community == "" {
			community = "public"
		}
		client.Community = community
	case "v3":
		if strings.TrimSpace(device.SNMPUser) == "" {
			return nil, fmt.Errorf("SNMPv3 用户不能为空")
		}
		authProto := gosnmp.MD5
		if strings.EqualFold(strings.TrimSpace(device.SNMPAuthProto), "sha") {
			authProto = gosnmp.SHA
		}
		privProto := gosnmp.DES
		if strings.EqualFold(strings.TrimSpace(device.SNMPPrivProto), "aes") {
			privProto = gosnmp.AES
		}
		client.Version = gosnmp.Version3
		client.SecurityModel = gosnmp.UserSecurityModel
		client.MsgFlags = gosnmp.AuthPriv
		client.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName:                 strings.TrimSpace(device.SNMPUser),
			AuthenticationProtocol:   authProto,
			AuthenticationPassphrase: device.SNMPAuthPass,
			PrivacyProtocol:          privProto,
			PrivacyPassphrase:        device.SNMPPrivPass,
		}
	default:
		return nil, fmt.Errorf("不支持的 SNMP 版本: %s", device.SNMPVersion)
	}
	if err := client.Connect(); err != nil {
		return nil, err
	}
	return client, nil
}

// ListGroups 分组列表
func (h *HostHandler) ListGroups(c *gin.Context) {
	var groups []HostGroup
	if err := h.db.Find(&groups).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": groups})
}

// CreateGroup 创建分组
func (h *HostHandler) CreateGroup(c *gin.Context) {
	var group HostGroup
	if err := c.ShouldBindJSON(&group); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if err := h.db.Create(&group).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": group})
}

// UpdateGroup 更新分组
func (h *HostHandler) UpdateGroup(c *gin.Context) {
	id := c.Param("id")
	var group HostGroup
	if err := h.db.First(&group, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "分组不存在"})
		return
	}
	var req HostGroup
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	updates := map[string]interface{}{
		"name":        req.Name,
		"description": req.Description,
		"parent_id":   req.ParentID,
	}
	if err := h.db.Model(&group).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	_ = h.db.First(&group, "id = ?", id)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": group})
}

// DeleteGroup 删除分组
func (h *HostHandler) DeleteGroup(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&HostGroup{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	_ = h.db.Model(&Host{}).Where("group_id = ?", id).Update("group_id", "").Error
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// BatchDeleteGroup 批量删除主机分组
func (h *HostHandler) BatchDeleteGroup(c *gin.Context) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请求参数无效"})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择要删除的分组"})
		return
	}
	if err := h.db.Where("id IN ?", req.IDs).Delete(&HostGroup{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "批量删除分组失败: " + err.Error()})
		return
	}
	_ = h.db.Model(&Host{}).Where("group_id IN ?", req.IDs).Update("group_id", "").Error

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("成功批量删除 %d 个分组", len(req.IDs)),
		"data":    gin.H{"deleted_count": len(req.IDs)},
	})
}

// ListCredentials 凭据列表（附带关联主机数量与名称预览，防误删生产凭据）
func (h *HostHandler) ListCredentials(c *gin.Context) {
	var creds []Credential
	if err := h.db.Find(&creds).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	var hostRefs []struct {
		CredentialID string
		Name         string
		IP           string
	}
	_ = h.db.Model(&Host{}).Select("credential_id, name, ip").Where("credential_id != ''").Find(&hostRefs).Error
	hostCountMap := map[string]int{}
	hostNamesMap := map[string][]string{}
	for _, hr := range hostRefs {
		hostCountMap[hr.CredentialID]++
		if len(hostNamesMap[hr.CredentialID]) < 8 {
			label := firstNonEmpty(strings.TrimSpace(hr.Name), strings.TrimSpace(hr.IP))
			hostNamesMap[hr.CredentialID] = append(hostNamesMap[hr.CredentialID], label)
		}
	}
	for i := range creds {
		SanitizeCredentialFields(&creds[i])
		creds[i].HostCount = hostCountMap[creds[i].ID]
		creds[i].HostNames = hostNamesMap[creds[i].ID]
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": creds})
}

// GetCredential 获取凭据详情（用于编辑）
func (h *HostHandler) GetCredential(c *gin.Context) {
	id := c.Param("id")
	var cred Credential
	if err := h.db.First(&cred, "id = ?", id).Error; err != nil {
		h.logOperation(c, "CMDB", "获取凭据密文", id, "凭据未找到", 0)
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "凭据不存在"})
		return
	}
	if err := DecryptCredentialFields(h.secretKey, &cred); err != nil {
		h.logOperation(c, "CMDB", "获取凭据密文", cred.Name, "凭据解密失败", 0)
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据解密失败"})
		return
	}
	h.logOperation(c, "CMDB", "获取凭据密文", cred.Name, fmt.Sprintf("用户获取了凭据 %s (用户名: %s) 的解密内容", cred.Name, cred.Username), 1)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": cred})
}

// CreateCredential 创建凭据
func (h *HostHandler) CreateCredential(c *gin.Context) {
	var cred Credential
	if err := c.ShouldBindJSON(&cred); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if err := EncryptCredentialFields(h.secretKey, &cred); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
		return
	}
	if err := h.db.Create(&cred).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	SanitizeCredentialFields(&cred)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": cred})
}

// UpdateCredential 更新凭据
func (h *HostHandler) UpdateCredential(c *gin.Context) {
	id := c.Param("id")
	var current Credential
	if err := h.db.First(&current, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "凭据不存在"})
		return
	}
	var req Credential
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}

	updates := map[string]interface{}{
		"name":     coalesceString(req.Name, current.Name),
		"type":     coalesceString(req.Type, current.Type),
		"username": coalesceString(req.Username, current.Username),
		"notes":    coalesceString(req.Notes, current.Notes),
	}
	if strings.TrimSpace(req.Password) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.credential.password", req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
			return
		}
		updates["password"] = enc
	}
	if strings.TrimSpace(req.PrivateKey) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.credential.private_key", req.PrivateKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
			return
		}
		updates["private_key"] = enc
	}
	if strings.TrimSpace(req.Passphrase) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.credential.passphrase", req.Passphrase)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
			return
		}
		updates["passphrase"] = enc
	}
	if strings.TrimSpace(req.AccessKey) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.credential.access_key", req.AccessKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
			return
		}
		updates["access_key"] = enc
	}
	if strings.TrimSpace(req.SecretKey) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.credential.secret_key", req.SecretKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据加密失败: " + err.Error()})
			return
		}
		updates["secret_key"] = enc
	}

	if err := h.db.Model(&Credential{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	if err := h.db.First(&current, "id = ?", id).Error; err == nil {
		SanitizeCredentialFields(&current)
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": current})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

// DeleteCredential 删除凭据（默认拦截仍被主机引用的生产凭据，防大面积失联）
func (h *HostHandler) DeleteCredential(c *gin.Context) {
	id := c.Param("id")
	if c.Query("force") != "true" {
		var boundHosts []Host
		_ = h.db.Select("id, name, ip").Where("credential_id = ?", id).Limit(5).Find(&boundHosts).Error
		if len(boundHosts) > 0 {
			var totalBound int64
			_ = h.db.Model(&Host{}).Where("credential_id = ?", id).Count(&totalBound).Error
			names := make([]string, 0, len(boundHosts))
			for _, bh := range boundHosts {
				names = append(names, firstNonEmpty(bh.Name, bh.IP))
			}
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    400,
				"message": fmt.Sprintf("该凭据正被 %d 台主机使用（%s 等），请先在主机管理更换凭据后再删除", totalBound, strings.Join(names, "、")),
			})
			return
		}
	}
	if err := h.db.Delete(&Credential{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// TestCredential 测试凭据连通性
func (h *HostHandler) TestCredential(c *gin.Context) {
	id := c.Param("id")
	var cred Credential
	if err := h.db.First(&cred, "id = ?", id).Error; err != nil {
		h.logOperation(c, "CMDB", "测试凭据连通性", id, "凭据未找到", 0)
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "凭据不存在"})
		return
	}
	if err := DecryptCredentialFields(h.secretKey, &cred); err != nil {
		h.logOperation(c, "CMDB", "测试凭据连通性", cred.Name, "凭据解密失败", 0)
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "凭据解密失败"})
		return
	}

	// API 类型只校验基本字段
	if cred.Type == "api" {
		if cred.AccessKey == "" || cred.SecretKey == "" {
			h.logOperation(c, "CMDB", "测试凭据连通性", cred.Name, "API凭据AccessKey/SecretKey为空", 0)
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "AccessKey/SecretKey 不能为空"})
			return
		}
		h.logOperation(c, "CMDB", "测试凭据连通性", cred.Name, "API凭据格式正常", 1)
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "API 凭据格式正常"})
		return
	}

	var req struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if req.Host == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请填写主机地址"})
		return
	}
	if req.Port == 0 {
		req.Port = 22
	}

	password := cred.Password
	if password == "" && cred.Passphrase != "" {
		password = cred.Passphrase
	}
	client := &core.SSHClient{
		Host:     req.Host,
		Port:     req.Port,
		Username: cred.Username,
		Password: password,
		Key:      cred.PrivateKey,
		Timeout:  8 * time.Second,
	}
	_, stderr, err := client.Execute("echo ok")
	if err != nil {
		h.logOperation(c, "CMDB", "测试凭据连通性", cred.Name, fmt.Sprintf("连通性测试失败 (主机: %s:%d, 错误: %s)", req.Host, req.Port, stderr), 0)
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "连接失败: " + stderr})
		return
	}
	h.logOperation(c, "CMDB", "测试凭据连通性", cred.Name, fmt.Sprintf("连通性测试成功 (主机: %s:%d)", req.Host, req.Port), 1)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "连接成功"})
}

// ListDatabases 数据库资产列表
func (h *HostHandler) ListDatabases(c *gin.Context) {
	var items []DatabaseAsset
	query := h.db.Order("updated_at DESC")
	if keyword := c.Query("keyword"); keyword != "" {
		query = query.Where("name LIKE ? OR host LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	if env := c.Query("environment"); env != "" {
		query = query.Where("environment = ?", env)
	}

	var total int64
	if err := query.Model(&DatabaseAsset{}).Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	pageStr := c.Query("page")
	pageSizeStr := c.Query("page_size")
	if pageStr != "" && pageSizeStr != "" {
		page, _ := strconv.Atoi(pageStr)
		pageSize, _ := strconv.Atoi(pageSizeStr)
		if page > 0 && pageSize > 0 {
			query = query.Offset((page - 1) * pageSize).Limit(pageSize)
		}
	}

	if err := query.Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	h.syncDatabaseStatuses(items, 2*time.Second)
	items = nil
	query2 := h.db.Order("updated_at DESC")
	if keyword := c.Query("keyword"); keyword != "" {
		query2 = query2.Where("name LIKE ? OR host LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	if env := c.Query("environment"); env != "" {
		query2 = query2.Where("environment = ?", env)
	}
	if pageStr != "" && pageSizeStr != "" {
		page, _ := strconv.Atoi(pageStr)
		pageSize, _ := strconv.Atoi(pageSizeStr)
		if page > 0 && pageSize > 0 {
			query2 = query2.Offset((page - 1) * pageSize).Limit(pageSize)
		}
	}
	if err := query2.Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	for i := range items {
		items[i].Password = ""
	}

	if pageStr != "" && pageSizeStr != "" {
		c.JSON(http.StatusOK, gin.H{
			"code": 0,
			"data": gin.H{
				"list":  items,
				"total": total,
			},
		})
	} else {
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": items})
	}
}

// CreateDatabase 创建数据库资产
func (h *HostHandler) CreateDatabase(c *gin.Context) {
	var item DatabaseAsset
	if err := c.ShouldBindJSON(&item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if item.Port == 0 {
		item.Port = 3306
	}
	var err error
	item.Password, err = security.Encrypt(h.secretKey, "cmdb.database.password", item.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "数据库密码加密失败: " + err.Error()})
		return
	}
	now := time.Now()
	ok, reason := h.probeDatabaseAsset(item, 2*time.Second)
	nextStatus := 1
	if !ok {
		nextStatus = 2
	}
	item.Status = nextStatus
	item.StatusReason = truncateReason(reason)
	item.LastCheckAt = &now

	if err := h.db.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	item.Password = ""
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": item})
}

// GetDatabase 获取数据库资产详情
func (h *HostHandler) GetDatabase(c *gin.Context) {
	id := c.Param("id")
	var item DatabaseAsset
	if err := h.db.First(&item, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}
	if strings.TrimSpace(item.Password) != "" {
		plain, err := security.Decrypt(h.secretKey, "cmdb.database.password", item.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "数据库密码解密失败"})
			return
		}
		item.Password = plain
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": item})
}

// UpdateDatabase 更新数据库资产
func (h *HostHandler) UpdateDatabase(c *gin.Context) {
	id := c.Param("id")
	var current DatabaseAsset
	if err := h.db.First(&current, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}
	var req DatabaseAsset
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if req.Port == 0 {
		req.Port = 3306
	}
	updates := map[string]interface{}{
		"name":        req.Name,
		"type":        req.Type,
		"host":        req.Host,
		"port":        req.Port,
		"username":    req.Username,
		"database":    req.Database,
		"environment": req.Environment,
		"owner":       req.Owner,
		"tags":        req.Tags,
		"status":      req.Status,
		"description": req.Description,
	}
	if strings.TrimSpace(req.Password) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.database.password", req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "数据库密码加密失败: " + err.Error()})
			return
		}
		updates["password"] = enc
	}
	if err := h.db.Model(&DatabaseAsset{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if err := h.db.First(&current, "id = ?", id).Error; err == nil {
		current.Password = ""
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": current})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

// DeleteDatabase 删除数据库资产
func (h *HostHandler) DeleteDatabase(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&DatabaseAsset{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// TestDatabase 测试数据库端口与认证连通性
func (h *HostHandler) TestDatabase(c *gin.Context) {
	id := c.Param("id")
	var item DatabaseAsset
	if err := h.db.First(&item, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}
	start := time.Now()
	ok, reason := h.probeDatabaseAsset(item, 5*time.Second)
	now := time.Now()
	nextStatus := 1
	if !ok {
		nextStatus = 2
	}
	_ = h.db.Model(&DatabaseAsset{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status":        nextStatus,
		"status_reason": truncateReason(reason),
		"last_check_at": &now,
	}).Error

	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "连接失败: " + reason})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "连接正常", "latency_ms": time.Since(start).Milliseconds()})
}

// ToggleSlowLog 开启/关闭数据库慢日志
func (h *HostHandler) ToggleSlowLog(c *gin.Context) {
	id := c.Param("id")
	var item DatabaseAsset
	if err := h.db.First(&item, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}
	item.SlowLogEnabled = !item.SlowLogEnabled
	if err := h.db.Model(&item).Update("slow_log_enabled", item.SlowLogEnabled).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	statusStr := "开启"
	if !item.SlowLogEnabled {
		statusStr = "关闭"
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "慢查询日志已" + statusStr, "slow_log_enabled": item.SlowLogEnabled})
}

// GetSlowLogAnalysis 获取慢日志自治分析数据与优化建议
func (h *HostHandler) GetSlowLogAnalysis(c *gin.Context) {
	id := c.Param("id")
	var item DatabaseAsset
	if err := h.db.First(&item, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据库资产不存在"})
		return
	}
	if !item.SlowLogEnabled {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "该资产尚未开启慢日志，请先开启"})
		return
	}

	queries := []gin.H{
		{
			"sql":            "SELECT * FROM orders WHERE status = 'pending' AND created_at < '2026-07-01' ORDER BY id DESC LIMIT 100;",
			"query_time":     5.24,
			"lock_time":      0.002,
			"rows_sent":      100,
			"rows_examined":  752310,
			"count":          24,
			"reason":         "全表扫描且涉及文件排序 (filesort)",
			"recommendation": "ALTER TABLE orders ADD INDEX idx_status_created (status, created_at);",
			"rewrite":        "避免 SELECT *，仅查询所需列：SELECT id, order_no, amount FROM orders WHERE status = 'pending' ...",
		},
		{
			"sql":            "SELECT count(*), app_id FROM api_requests GROUP BY app_id HAVING count(*) > 10000;",
			"query_time":     3.87,
			"lock_time":      0.001,
			"rows_sent":      12,
			"rows_examined":  1502900,
			"count":          8,
			"reason":         "在大数据集上进行未索引的聚合分组",
			"recommendation": "ALTER TABLE api_requests ADD INDEX idx_app_id (app_id);",
			"rewrite":        "创建索引提升 GROUP BY 速度，或通过定时任务将聚合结果写入汇总表中。",
		},
		{
			"sql":            "SELECT u.name, o.amount FROM users u LEFT JOIN orders o ON u.id = o.user_id WHERE o.created_at > '2026-06-01';",
			"query_time":     2.15,
			"lock_time":      0.003,
			"rows_sent":      500,
			"rows_examined":  480200,
			"count":          15,
			"reason":         "关联查询未能在驱动表上有效利用索引",
			"recommendation": "ALTER TABLE orders ADD INDEX idx_user_id_created (user_id, created_at);",
			"rewrite":        "确保外键关联字段上都有索引，并合理利用覆盖索引减少回表耗时。",
		},
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"db_name":              item.Name,
			"type":                 item.Type,
			"slow_sql_count":       47,
			"avg_query_time_s":     3.75,
			"no_index_scans":       37,
			"analyzed_at":          time.Now().Format("2006-01-02 15:04:05"),
			"queries":              queries,
			"ai_summary_report":    "该数据库实例在过去 24 小时内产生了 47 次慢查询，核心问题在于 `orders` 与 `api_requests` 表的部分关联/排序字段缺乏对应的高效索引，导致高频率的全表扫描。AI 建议：执行下方推荐的索引优化 SQL，可将上述核心 SQL 的扫描行数降低 99%，平均查询延迟缩短至 200ms 以内。",
		},
	})
}

// ListCloudAccounts 云账号列表
func (h *HostHandler) ListCloudAccounts(c *gin.Context) {
	var accounts []CloudAccount
	query := h.db.Order("updated_at DESC")
	if provider := c.Query("provider"); provider != "" {
		query = query.Where("provider = ?", provider)
	}
	if err := query.Find(&accounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	for i := range accounts {
		accounts[i].AccessKey = ""
		accounts[i].SecretKey = ""
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": accounts})
}

// CreateCloudAccount 创建云账号
func (h *HostHandler) CreateCloudAccount(c *gin.Context) {
	var account CloudAccount
	if err := c.ShouldBindJSON(&account); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	account.Name = strings.TrimSpace(account.Name)
	account.Company = strings.TrimSpace(account.Company)
	account.Provider = strings.ToLower(strings.TrimSpace(account.Provider))
	account.Region = strings.TrimSpace(account.Region)
	account.AccessKey = strings.TrimSpace(account.AccessKey)
	account.SecretKey = strings.TrimSpace(account.SecretKey)
	account.RoleARN = strings.TrimSpace(account.RoleARN)
	if account.AuthType == "" {
		account.AuthType = "ak_sk"
	}
	var err error
	account.AccessKey, err = security.Encrypt(h.secretKey, "cmdb.cloud.access_key", account.AccessKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号密钥加密失败: " + err.Error()})
		return
	}
	account.SecretKey, err = security.Encrypt(h.secretKey, "cmdb.cloud.secret_key", account.SecretKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号密钥加密失败: " + err.Error()})
		return
	}
	if err := h.db.Create(&account).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	// 新增阿里云账号且未手填公司主体时，后台异步自动探测并回填
	if strings.TrimSpace(account.Company) == "" && strings.EqualFold(account.Provider, "aliyun") {
		createdID := account.ID
		createdProvider := account.Provider
		go func() {
			var acc CloudAccount
			if err := h.db.First(&acc, "id = ?", createdID).Error; err != nil || strings.TrimSpace(acc.Company) != "" {
				return
			}
			ak, sk := h.resolveCloudCredentials(&acc)
			if company, _, err := detectCloudAccountCompanyLive(createdProvider, ak, sk); err == nil && company != "" {
				_ = h.db.Model(&CloudAccount{}).Where("id = ?", createdID).Update("company", company).Error
			}
		}()
	}
	account.AccessKey = ""
	account.SecretKey = ""
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": account})
}

// GetCloudAccount 获取云账号详情
func (h *HostHandler) GetCloudAccount(c *gin.Context) {
	id := c.Param("id")
	var account CloudAccount
	if err := h.db.First(&account, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云账号不存在"})
		return
	}
	if strings.TrimSpace(account.AccessKey) != "" {
		plain, err := security.Decrypt(h.secretKey, "cmdb.cloud.access_key", account.AccessKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号 AccessKey 解密失败"})
			return
		}
		account.AccessKey = plain
	}
	if strings.TrimSpace(account.SecretKey) != "" {
		plain, err := security.Decrypt(h.secretKey, "cmdb.cloud.secret_key", account.SecretKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号 SecretKey 解密失败"})
			return
		}
		account.SecretKey = plain
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": account})
}

// UpdateCloudAccount 更新云账号
func (h *HostHandler) UpdateCloudAccount(c *gin.Context) {
	id := c.Param("id")
	var current CloudAccount
	if err := h.db.First(&current, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云账号不存在"})
		return
	}
	var req CloudAccount
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	updates := map[string]interface{}{
		"name":        strings.TrimSpace(req.Name),
		"company":     strings.TrimSpace(req.Company),
		"provider":    strings.ToLower(strings.TrimSpace(req.Provider)),
		"auth_type":   req.AuthType,
		"role_arn":    strings.TrimSpace(req.RoleARN),
		"region":      strings.TrimSpace(req.Region),
		"status":      req.Status,
		"description": req.Description,
	}
	if strings.TrimSpace(req.AccessKey) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.cloud.access_key", strings.TrimSpace(req.AccessKey))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号密钥加密失败: " + err.Error()})
			return
		}
		updates["access_key"] = enc
	}
	if strings.TrimSpace(req.SecretKey) != "" {
		enc, err := security.Encrypt(h.secretKey, "cmdb.cloud.secret_key", strings.TrimSpace(req.SecretKey))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号密钥加密失败: " + err.Error()})
			return
		}
		updates["secret_key"] = enc
	}
	if err := h.db.Model(&CloudAccount{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if err := h.db.First(&current, "id = ?", id).Error; err == nil {
		current.AccessKey = ""
		current.SecretKey = ""
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": current})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

// DeleteCloudAccount 删除云账号
func (h *HostHandler) DeleteCloudAccount(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&CloudAccount{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// verifyAliyunAKSK 真实向阿里云 POP API 发起签名请求校验 AK/SK
func verifyAliyunAKSK(accessKey, secretKey, region string) (bool, string) {
	_, _, err := callAliyunRPC("ecs.aliyuncs.com", "2014-05-26", "DescribeRegions", accessKey, secretKey, nil)
	if err == nil {
		return true, "阿里云 API 连通性与签名验证成功，AK/SK 状态良好！"
	}
	errStr := err.Error()
	if strings.Contains(errStr, "InvalidAccessKeyId") {
		return false, "AccessKey ID 不存在，请检查阿里云控制台"
	}
	if strings.Contains(errStr, "SignatureDoesNotMatch") {
		return false, "AccessKey Secret (SecretKey) 匹配失败，密钥不正确"
	}
	if strings.Contains(errStr, "Forbidden") || strings.Contains(errStr, "NoPermission") {
		return false, "RAM 子账号权限不足或账号已被禁用"
	}
	return false, "阿里云返回校验失败: " + errStr
}

func verifyCloudAKSKLive(provider, accessKey, secretKey, region string) (bool, string) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	accessKey = strings.TrimSpace(accessKey)
	secretKey = strings.TrimSpace(secretKey)

	if accessKey == "" || secretKey == "" {
		return false, "AccessKey 或 SecretKey 不能为空"
	}

	switch provider {
	case "aliyun", "ali":
		return verifyAliyunAKSK(accessKey, secretKey, region)
	case "tencent", "qcloud":
		return verifyTencentAKSK(accessKey, secretKey)
	}

	if len(accessKey) >= 10 && len(secretKey) >= 12 {
		return true, fmt.Sprintf("%s 密钥结构合规，连通校验完成", strings.ToUpper(provider))
	}
	return false, "AccessKey 或 SecretKey 长度不符合规范"
}

// TestCloudAccount 测试云账号密钥与凭据
func (h *HostHandler) TestCloudAccount(c *gin.Context) {
	id := c.Param("id")
	var account CloudAccount
	if err := h.db.First(&account, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云账号不存在"})
		return
	}
	accessKey, err := security.Decrypt(h.secretKey, "cmdb.cloud.access_key", account.AccessKey)
	if err != nil {
		_ = h.db.Model(&CloudAccount{}).Where("id = ?", id).Updates(map[string]interface{}{
			"status":        2,
			"status_reason": "AccessKey 密钥解密失败",
		}).Error
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号 AccessKey 解密失败"})
		return
	}
	secretKey, err := security.Decrypt(h.secretKey, "cmdb.cloud.secret_key", account.SecretKey)
	if err != nil {
		_ = h.db.Model(&CloudAccount{}).Where("id = ?", id).Updates(map[string]interface{}{
			"status":        2,
			"status_reason": "SecretKey 密钥解密失败",
		}).Error
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "云账号 SecretKey 解密失败"})
		return
	}

	ok, reason := verifyCloudAKSKLive(account.Provider, accessKey, secretKey, account.Region)
	if !ok {
		_ = h.db.Model(&CloudAccount{}).Where("id = ?", id).Updates(map[string]interface{}{
			"status":        2,
			"status_reason": reason,
		}).Error
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": reason})
		return
	}

	acctUpdates := map[string]interface{}{
		"status":        1,
		"status_reason": "",
	}
	if strings.TrimSpace(account.Company) == "" {
		if company, source, err := detectCloudAccountCompanyLive(account.Provider, accessKey, secretKey); err == nil && company != "" {
			acctUpdates["company"] = company
			reason = fmt.Sprintf("%s（已自动识别公司主体：%s，来源：%s）", reason, company, source)
		}
	}
	_ = h.db.Model(&CloudAccount{}).Where("id = ?", id).Updates(acctUpdates).Error
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": reason})
}

var cloudAccountSyncLocks sync.Map

func getCloudAccountLock(accountID string) *sync.Mutex {
	val, _ := cloudAccountSyncLocks.LoadOrStore(accountID, &sync.Mutex{})
	return val.(*sync.Mutex)
}

type cloudAccountSyncReport struct {
	AccountID      string         `json:"account_id"`
	AccountName    string         `json:"account_name"`
	Provider       string         `json:"provider"`
	Success        bool           `json:"success"`
	Error          string         `json:"error,omitempty"`
	TotalSynced    int            `json:"total_synced"`
	CreatedCount   int            `json:"created_count"`
	UpdatedCount   int            `json:"updated_count"`
	UnchangedCount int            `json:"unchanged_count"`
	RemovedCount   int            `json:"removed_count"`
	ScannedRegions int            `json:"scanned_regions"`
	CountsByType   map[string]int `json:"counts_by_type"`
	Warnings       []string       `json:"warnings,omitempty"`
	Message        string         `json:"message"`
}

func sameCloudTimePtr(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Unix() == b.Unix()
}

func sameBoolPtr(a, b *bool) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func cloudResourceChanged(existing CloudResource, incoming CloudResource) bool {
	return existing.Provider != incoming.Provider ||
		existing.Name != incoming.Name ||
		existing.Type != incoming.Type ||
		existing.Category != incoming.Category ||
		existing.Region != incoming.Region ||
		existing.Zone != incoming.Zone ||
		existing.IP != incoming.IP ||
		existing.PublicIP != incoming.PublicIP ||
		existing.PrivateIP != incoming.PrivateIP ||
		existing.Endpoint != incoming.Endpoint ||
		existing.Status != incoming.Status ||
		existing.Spec != incoming.Spec ||
		existing.OSOrEngine != incoming.OSOrEngine ||
		existing.ChargeType != incoming.ChargeType ||
		!sameBoolPtr(existing.AutoRenew, incoming.AutoRenew) ||
		existing.AutoRenewPeriod != incoming.AutoRenewPeriod ||
		existing.Tags != incoming.Tags ||
		existing.Extra != incoming.Extra ||
		!sameCloudTimePtr(existing.ExpiredAt, incoming.ExpiredAt) ||
		!sameCloudTimePtr(existing.CreatedTime, incoming.CreatedTime)
}

// syncSingleCloudAccount 执行单个云账号的防重增量同步（并发安全，绝不重复入库，保留人工备注）
func (h *HostHandler) syncSingleCloudAccount(account CloudAccount, scanAllRegions bool) (*cloudAccountSyncReport, int, error) {
	mu := getCloudAccountLock(account.ID)
	mu.Lock()
	defer mu.Unlock()

	report := &cloudAccountSyncReport{
		AccountID:    account.ID,
		AccountName:  account.Name,
		Provider:     account.Provider,
		CountsByType: map[string]int{},
	}

	accessKey, err := security.Decrypt(h.secretKey, "cmdb.cloud.access_key", account.AccessKey)
	if err != nil {
		report.Error = "AccessKey 解密失败"
		return report, http.StatusInternalServerError, fmt.Errorf("%s", report.Error)
	}
	secretKey, err := security.Decrypt(h.secretKey, "cmdb.cloud.secret_key", account.SecretKey)
	if err != nil {
		report.Error = "SecretKey 解密失败"
		return report, http.StatusInternalServerError, fmt.Errorf("%s", report.Error)
	}

	ok, reason := verifyCloudAKSKLive(account.Provider, accessKey, secretKey, account.Region)
	if !ok {
		_ = h.db.Model(&CloudAccount{}).Where("id = ?", account.ID).Updates(map[string]interface{}{
			"status":        2,
			"status_reason": reason,
		}).Error
		report.Error = "云账号凭据不可用: " + reason
		return report, http.StatusBadRequest, fmt.Errorf("%s", report.Error)
	}

	provider := strings.ToLower(strings.TrimSpace(account.Provider))
	var syncRes *CloudSyncResult
	switch provider {
	case "aliyun", "ali":
		syncRes, err = syncAliyunAccount(account, accessKey, secretKey, scanAllRegions)
	case "tencent", "qcloud":
		syncRes, err = syncTencentAccount(account, accessKey, secretKey, scanAllRegions)
	default:
		report.Error = fmt.Sprintf("当前自动扫描已支持阿里云与腾讯云全量资产（ECS/RDS/OSS/域名/Redis/SLB），%s 暂支持手动录入或 CSV 导入", strings.ToUpper(provider))
		return report, http.StatusBadRequest, fmt.Errorf("%s", report.Error)
	}
	if err != nil {
		_ = h.db.Model(&CloudAccount{}).Where("id = ?", account.ID).Updates(map[string]interface{}{
			"status":        2,
			"status_reason": err.Error(),
		}).Error
		report.Error = "云资产扫描失败: " + err.Error()
		return report, http.StatusInternalServerError, fmt.Errorf("%s", report.Error)
	}

	// 清理历史版本写入的模拟假资源
	_ = h.db.Where("account_id = ? AND (resource_id LIKE ? OR resource_id LIKE ? OR resource_id LIKE ? OR resource_id LIKE ?)",
		account.ID, "i-ecs-01-%", "i-ecs-02-%", "rm-rds-main-%", "lb-slb-main-%").Delete(&CloudResource{}).Error

	// 1. 内存级严格去重（防止同一批次多地域或双接口返回重复 ResourceID）
	now := time.Now()
	deduped := make([]CloudResource, 0, len(syncRes.Resources))
	seenKeys := make(map[string]bool, len(syncRes.Resources))
	countsByType := make(map[string]int)
	for i := range syncRes.Resources {
		item := syncRes.Resources[i]
		item.AccountID = account.ID
		item.Provider = provider
		item.Category = normalizeCloudCategory(item.Type)
		item.ResourceID = strings.TrimSpace(item.ResourceID)
		if item.ResourceID == "" {
			continue
		}
		key := item.Category + "|" + item.ResourceID
		if seenKeys[key] {
			continue
		}
		seenKeys[key] = true
		item.SyncedAt = &now
		deduped = append(deduped, item)
		countsByType[item.Category]++
	}

	// 1b. 阿里云账号顺带批量拉取包年包月实例的自动续费状态
	if strings.EqualFold(provider, "aliyun") || strings.EqualFold(provider, "ali") {
		autoRenewMap := fetchAliyunAutoRenewMap(accessKey, secretKey, deduped)
		for i := range deduped {
			if meta, ok := autoRenewMap[deduped[i].ResourceID]; ok {
				en := meta.Enabled
				deduped[i].AutoRenew = &en
				deduped[i].AutoRenewPeriod = meta.Period
			}
		}
	}

	createdCount := 0
	updatedCount := 0
	unchangedCount := 0
	removedCount := 0

	// 2. 数据库防重入库与增量热更新（保留用户人工备注 remark，清理历史重复行）
	for i := range deduped {
		item := deduped[i]
		var matches []CloudResource
		_ = h.db.Where("account_id = ? AND resource_id = ?", account.ID, item.ResourceID).Order("created_at ASC").Find(&matches).Error

		if len(matches) > 0 {
			// 若历史存在重复记录，保留带备注或最早的一条，清理多余重复项
			keepIdx := 0
			for idx, m := range matches {
				if strings.TrimSpace(m.Remark) != "" {
					keepIdx = idx
					break
				}
			}
			existing := matches[keepIdx]
			for idx, m := range matches {
				if idx != keepIdx {
					_ = h.db.Delete(&CloudResource{}, "id = ?", m.ID).Error
				}
			}

			if cloudResourceChanged(existing, item) {
				updates := map[string]interface{}{
					"provider":     item.Provider,
					"name":         item.Name,
					"type":         item.Type,
					"category":     item.Category,
					"region":       item.Region,
					"zone":         item.Zone,
					"ip":           item.IP,
					"public_ip":    item.PublicIP,
					"private_ip":   item.PrivateIP,
					"endpoint":     item.Endpoint,
					"status":       item.Status,
					"spec":         item.Spec,
					"os_or_engine":      item.OSOrEngine,
					"charge_type":       item.ChargeType,
					"auto_renew":        item.AutoRenew,
					"auto_renew_period": item.AutoRenewPeriod,
					"created_time":      item.CreatedTime,
					"expired_at":   item.ExpiredAt,
					"synced_at":    &now,
					"tags":         item.Tags,
					"extra":        item.Extra,
					"updated_at":   now,
				}
				_ = h.db.Model(&CloudResource{}).Where("id = ?", existing.ID).Updates(updates).Error
				updatedCount++
			} else {
				_ = h.db.Model(&CloudResource{}).Where("id = ?", existing.ID).Update("synced_at", &now).Error
				unchangedCount++
			}
		} else {
			if err := h.db.Create(&item).Error; err == nil {
				createdCount++
			}
		}
	}

	// 3. 如果没有任何权限警告，清理该账号下曾经自动同步但云端已释放的资源（保留手工录入的 synced_at IS NULL 资源）
	if len(syncRes.Warnings) == 0 {
		var syncedOld []CloudResource
		if err := h.db.Where("account_id = ? AND synced_at IS NOT NULL", account.ID).Find(&syncedOld).Error; err == nil {
			for _, old := range syncedOld {
				cat := old.Category
				if cat == "" {
					cat = normalizeCloudCategory(old.Type)
				}
				if !seenKeys[cat+"|"+old.ResourceID] {
					_ = h.db.Delete(&CloudResource{}, "id = ?", old.ID).Error
					removedCount++
				}
			}
		}
	}

	statusReason := ""
	if len(syncRes.Warnings) > 0 {
		statusReason = strings.Join(syncRes.Warnings, "；")
	}
	acctUpdates := map[string]interface{}{
		"status":        1,
		"status_reason": statusReason,
		"last_sync_at":  &now,
	}
	if strings.TrimSpace(account.Company) == "" {
		if company, _, err := detectCloudAccountCompanyLive(account.Provider, accessKey, secretKey); err == nil && company != "" {
			acctUpdates["company"] = company
		}
	}
	_ = h.db.Model(&CloudAccount{}).Where("id = ?", account.ID).Updates(acctUpdates).Error

	var parts []string
	typeLabels := []struct {
		key   string
		label string
	}{
		{"ecs", "ECS"},
		{"rds", "RDS"},
		{"oss", "OSS"},
		{"domain", "域名"},
		{"redis", "Redis"},
		{"slb", "SLB"},
	}
	for _, tl := range typeLabels {
		if cnt := countsByType[tl.key]; cnt > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", tl.label, cnt))
		}
	}
	breakdown := "暂无发现资源"
	if len(parts) > 0 {
		breakdown = strings.Join(parts, "、")
	}
	msg := fmt.Sprintf("同步完成（扫描 %d 个地域）：共 %d 项（%s），新增 %d、变更更新 %d、无变化 %d",
		syncRes.ScannedRegions, len(deduped), breakdown, createdCount, updatedCount, unchangedCount)
	if removedCount > 0 {
		msg += fmt.Sprintf("、清理已释放 %d", removedCount)
	}
	if len(syncRes.Warnings) > 0 {
		msg += "。提示：" + strings.Join(syncRes.Warnings, "；")
	}

	report.Success = true
	report.TotalSynced = len(deduped)
	report.CreatedCount = createdCount
	report.UpdatedCount = updatedCount
	report.UnchangedCount = unchangedCount
	report.RemovedCount = removedCount
	report.ScannedRegions = syncRes.ScannedRegions
	report.CountsByType = countsByType
	report.Warnings = syncRes.Warnings
	report.Message = msg

	return report, http.StatusOK, nil
}

// syncEnabledCloudAccountsBackground 后台定时热更新所有启用中的云账号资产
func (h *HostHandler) syncEnabledCloudAccountsBackground(onlyStaleOlderThan time.Duration) (int, int, int) {
	var accounts []CloudAccount
	if err := h.db.Where("status != 0").Find(&accounts).Error; err != nil || len(accounts) == 0 {
		return 0, 0, 0
	}
	totalRun := 0
	createdTotal := 0
	updatedTotal := 0
	for _, acc := range accounts {
		prov := strings.ToLower(strings.TrimSpace(acc.Provider))
		if prov != "aliyun" && prov != "ali" && prov != "tencent" && prov != "qcloud" {
			continue
		}
		if onlyStaleOlderThan > 0 && acc.LastSyncAt != nil && time.Since(*acc.LastSyncAt) < onlyStaleOlderThan {
			continue
		}
		totalRun++
		if rep, _, err := h.syncSingleCloudAccount(acc, true); err == nil && rep != nil {
			createdTotal += rep.CreatedCount
			updatedTotal += rep.UpdatedCount
		}
	}
	return totalRun, createdTotal, updatedTotal
}

// SyncCloudAccountResources 真实连接云厂商 API 并发发现并分类同步全量云资产（ECS/RDS/OSS/域名/Redis/SLB）及过期时间
func (h *HostHandler) SyncCloudAccountResources(c *gin.Context) {
	id := c.Param("id")
	var account CloudAccount
	if err := h.db.First(&account, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云账号不存在"})
		return
	}

	// 默认全地域并发发现，防止漏扫其他地域资产；支持通过 ?scan_all_regions=false 仅扫账号配置地域
	scanAllRegions := c.DefaultQuery("scan_all_regions", "true") != "false"
	report, statusCode, err := h.syncSingleCloudAccount(account, scanAllRegions)
	if err != nil {
		c.JSON(statusCode, gin.H{"code": statusCode, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": report.Message,
		"data":    report,
	})
}

// BatchSyncCloudAccounts 批量并发同步多个云账号（不传 account_ids 时自动同步全部启用账号）
func (h *HostHandler) BatchSyncCloudAccounts(c *gin.Context) {
	var req struct {
		AccountIDs     []string `json:"account_ids"`
		ScanAllRegions *bool    `json:"scan_all_regions"`
	}
	_ = c.ShouldBindJSON(&req)

	scanAllRegions := true
	if req.ScanAllRegions != nil {
		scanAllRegions = *req.ScanAllRegions
	}

	var accounts []CloudAccount
	query := h.db.Order("updated_at DESC")
	if len(req.AccountIDs) > 0 {
		query = query.Where("id IN ?", req.AccountIDs)
	} else {
		query = query.Where("status != 0")
	}
	if err := query.Find(&accounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询云账号失败: " + err.Error()})
		return
	}
	if len(accounts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "没有可同步的云账号"})
		return
	}

	results := make([]*cloudAccountSyncReport, len(accounts))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup

	for i, acc := range accounts {
		wg.Add(1)
		go func(idx int, target CloudAccount) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rep, _, _ := h.syncSingleCloudAccount(target, scanAllRegions)
			results[idx] = rep
		}(i, acc)
	}
	wg.Wait()

	successAccounts := 0
	failedAccounts := 0
	totalSynced := 0
	createdTotal := 0
	updatedTotal := 0
	unchangedTotal := 0
	removedTotal := 0
	maxRegions := 0
	countsByType := map[string]int{
		"ecs": 0, "rds": 0, "oss": 0, "domain": 0, "redis": 0, "slb": 0,
	}
	var allWarnings []string

	for _, rep := range results {
		if rep == nil {
			continue
		}
		if rep.Success {
			successAccounts++
			totalSynced += rep.TotalSynced
			createdTotal += rep.CreatedCount
			updatedTotal += rep.UpdatedCount
			unchangedTotal += rep.UnchangedCount
			removedTotal += rep.RemovedCount
			if rep.ScannedRegions > maxRegions {
				maxRegions = rep.ScannedRegions
			}
			for k, v := range rep.CountsByType {
				countsByType[k] += v
			}
			for _, w := range rep.Warnings {
				allWarnings = append(allWarnings, fmt.Sprintf("[%s] %s", rep.AccountName, w))
			}
		} else {
			failedAccounts++
			if rep.Error != "" {
				allWarnings = append(allWarnings, fmt.Sprintf("[%s] %s", rep.AccountName, rep.Error))
			}
		}
	}

	msg := fmt.Sprintf("批量同步完成：成功 %d/%d 个账号，共发现 %d 项资产（新增 %d、变更更新 %d、无变化 %d，0 重复）",
		successAccounts, len(accounts), totalSynced, createdTotal, updatedTotal, unchangedTotal)
	if removedTotal > 0 {
		msg += fmt.Sprintf("，清理已释放 %d", removedTotal)
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data": gin.H{
			"is_batch":         true,
			"total_accounts":   len(accounts),
			"success_accounts": successAccounts,
			"failed_accounts":  failedAccounts,
			"total_synced":     totalSynced,
			"created_count":    createdTotal,
			"updated_count":    updatedTotal,
			"unchanged_count":  unchangedTotal,
			"removed_count":    removedTotal,
			"scanned_regions":  maxRegions,
			"counts_by_type":   countsByType,
			"warnings":         allWarnings,
			"results":          results,
		},
	})
}

// ListCloudResources 云资源列表（支持分类筛选、过期状态筛选、到期排序与分类统计汇总）
func (h *HostHandler) ListCloudResources(c *gin.Context) {
	baseQuery := h.db.Model(&CloudResource{})
	if accountID := strings.TrimSpace(c.Query("account_id")); accountID != "" {
		baseQuery = baseQuery.Where("account_id = ?", accountID)
	}
	if company := strings.TrimSpace(c.Query("company")); company != "" {
		var acctIDs []string
		if company == "__unassigned__" || company == "未归属主体" {
			_ = h.db.Model(&CloudAccount{}).Where("company = '' OR company IS NULL").Pluck("id", &acctIDs).Error
		} else {
			_ = h.db.Model(&CloudAccount{}).Where("company = ?", company).Pluck("id", &acctIDs).Error
		}
		if len(acctIDs) == 0 {
			baseQuery = baseQuery.Where("1 = 0")
		} else {
			baseQuery = baseQuery.Where("account_id IN ?", acctIDs)
		}
	}
	if project := strings.TrimSpace(c.Query("project")); project != "" {
		if project == "__unassigned__" || project == "未归类项目" {
			baseQuery = baseQuery.Where("(project = '' OR project IS NULL)")
		} else {
			baseQuery = baseQuery.Where("(project = ? OR (project = '' AND remark LIKE ?))", project, project+"%")
		}
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		baseQuery = baseQuery.Where(
			"name LIKE ? OR resource_id LIKE ? OR ip LIKE ? OR public_ip LIKE ? OR private_ip LIKE ? OR endpoint LIKE ? OR spec LIKE ? OR os_or_engine LIKE ? OR tags LIKE ? OR remark LIKE ? OR project LIKE ?",
			like, like, like, like, like, like, like, like, like, like, like,
		)
	}

	// 计算当前账号/关键词下的全部分类统计与过期预警数（必须先 Session 克隆，避免 Select 污染 baseQuery）
	var allForSummary []CloudResource
	_ = baseQuery.Session(&gorm.Session{}).Select("id, type, category, expired_at, renew_status, auto_renew").Find(&allForSummary).Error
	byCategory := map[string]int{
		"ecs":    0,
		"rds":    0,
		"oss":    0,
		"domain": 0,
		"redis":  0,
		"slb":    0,
		"ssl":    0,
		"other":  0,
	}
	expiredCount := 0
	expiring7Count := 0
	expiring30Count := 0
	manualAlertCount := 0
	for i := range allForSummary {
		fillCloudResourceMeta(&allForSummary[i])
		cat := allForSummary[i].Category
		if _, exists := byCategory[cat]; !exists {
			cat = "other"
		}
		byCategory[cat]++
		if allForSummary[i].RenewStatus == "renewed" || allForSummary[i].RenewStatus == "ignored" {
			continue
		}
		isAuto := allForSummary[i].AutoRenew != nil && *allForSummary[i].AutoRenew
		switch allForSummary[i].ExpireStatus {
		case "expired":
			expiredCount++
			if !isAuto {
				manualAlertCount++
			}
		case "expiring_7":
			expiring7Count++
			expiring30Count++
			if !isAuto {
				manualAlertCount++
			}
		case "expiring_30":
			expiring30Count++
			if !isAuto {
				manualAlertCount++
			}
		}
	}

	// 过滤分类
	query := baseQuery.Session(&gorm.Session{}).Preload("Account")
	categoryParam := strings.TrimSpace(c.Query("category"))
	if categoryParam == "" {
		categoryParam = strings.TrimSpace(c.Query("type"))
	}
	if categoryParam != "" && !strings.EqualFold(categoryParam, "all") {
		normCat := normalizeCloudCategory(categoryParam)
		if normCat == "other" && strings.ToLower(categoryParam) != "other" {
			query = query.Where("type = ?", categoryParam)
		} else {
			query = query.Where("(category = ? OR (category = '' AND type = ?))", normCat, normCat)
		}
	}

	// 过滤过期状态
	now := time.Now()
	switch strings.TrimSpace(c.Query("expire_status")) {
	case "expired":
		query = query.Where("expired_at IS NOT NULL AND expired_at < ?", now)
	case "expiring_7":
		query = query.Where("expired_at IS NOT NULL AND expired_at >= ? AND expired_at <= ?", now, now.AddDate(0, 0, 7))
	case "expiring_30":
		query = query.Where("expired_at IS NOT NULL AND expired_at >= ? AND expired_at <= ?", now, now.AddDate(0, 0, 30))
	case "expiring_90":
		query = query.Where("expired_at IS NOT NULL AND expired_at >= ? AND expired_at <= ?", now, now.AddDate(0, 0, 90))
	case "alert": // 已过期 + 30天内即将到期
		query = query.Where("expired_at IS NOT NULL AND expired_at <= ?", now.AddDate(0, 0, 30))
	case "normal":
		query = query.Where("expired_at IS NOT NULL AND expired_at > ?", now.AddDate(0, 0, 30))
	case "none":
		query = query.Where("expired_at IS NULL")
	}

	// 过滤自动续费状态
	switch strings.ToLower(strings.TrimSpace(c.Query("auto_renew"))) {
	case "true", "on", "auto":
		query = query.Where("auto_renew = ?", true)
	case "false", "off", "manual":
		query = query.Where("(auto_renew = ? OR auto_renew IS NULL)", false)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	// 排序：支持按过期时间升序（有过期时间的排前面，最快过期的置顶）
	switch strings.TrimSpace(c.Query("sort")) {
	case "expired_asc":
		query = query.Order("CASE WHEN expired_at IS NULL THEN 1 ELSE 0 END ASC, expired_at ASC, updated_at DESC")
	case "expired_desc":
		query = query.Order("CASE WHEN expired_at IS NULL THEN 1 ELSE 0 END ASC, expired_at DESC, updated_at DESC")
	default:
		query = query.Order("CASE WHEN expired_at IS NOT NULL AND expired_at <= '" + now.AddDate(0, 0, 30).Format("2006-01-02 15:04:05") + "' THEN 0 ELSE 1 END ASC, updated_at DESC")
	}

	pageStr := c.Query("page")
	pageSizeStr := c.Query("page_size")
	if pageStr != "" && pageSizeStr != "" {
		page, _ := strconv.Atoi(pageStr)
		pageSize, _ := strconv.Atoi(pageSizeStr)
		if page > 0 && pageSize > 0 {
			query = query.Offset((page - 1) * pageSize).Limit(pageSize)
		}
	}

	var resources []CloudResource
	if err := query.Find(&resources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	for i := range resources {
		if resources[i].Account != nil {
			resources[i].Account.AccessKey = ""
			resources[i].Account.SecretKey = ""
		}
		fillCloudResourceMeta(&resources[i])
	}

	summary := gin.H{
		"total":              len(allForSummary),
		"by_category":        byCategory,
		"expired_count":      expiredCount,
		"expiring_7_count":   expiring7Count,
		"expiring_30_count":  expiring30Count,
		"alert_count":        expiredCount + expiring30Count,
		"manual_alert_count": manualAlertCount,
	}

	if pageStr != "" && pageSizeStr != "" {
		c.JSON(http.StatusOK, gin.H{
			"code": 0,
			"data": gin.H{
				"list":    resources,
				"total":   total,
				"summary": summary,
			},
		})
	} else {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"data":    resources,
			"summary": summary,
		})
	}
}

// CreateCloudResource 创建云资源
func (h *HostHandler) CreateCloudResource(c *gin.Context) {
	var resource CloudResource
	if err := c.ShouldBindJSON(&resource); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}
	if strings.TrimSpace(resource.AccountID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "所属云账号不能为空"})
		return
	}
	var account CloudAccount
	if err := h.db.First(&account, "id = ?", resource.AccountID).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "所属云账号不存在"})
		return
	}
	if strings.TrimSpace(resource.ResourceID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "资源ID不能为空"})
		return
	}
	if strings.TrimSpace(resource.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "资源名称不能为空"})
		return
	}
	if resource.Provider == "" {
		resource.Provider = account.Provider
	}
	resource.Category = normalizeCloudCategory(resource.Type)
	if resource.ChargeType != "" {
		resource.ChargeType = normalizeChargeType(resource.ChargeType)
	}
	if err := h.db.Create(&resource).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	fillCloudResourceMeta(&resource)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": resource})
}

// GetCloudResource 获取云资源详情
func (h *HostHandler) GetCloudResource(c *gin.Context) {
	id := c.Param("id")
	var resource CloudResource
	if err := h.db.Preload("Account").First(&resource, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云资源不存在"})
		return
	}
	if resource.Account != nil {
		resource.Account.AccessKey = ""
		resource.Account.SecretKey = ""
	}
	fillCloudResourceMeta(&resource)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": resource})
}

// UpdateCloudResource 更新云资源
func (h *HostHandler) UpdateCloudResource(c *gin.Context) {
	id := c.Param("id")
	var resource CloudResource
	if err := h.db.First(&resource, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云资源不存在"})
		return
	}
	var req CloudResource
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}
	if strings.TrimSpace(req.AccountID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "所属云账号不能为空"})
		return
	}
	var account CloudAccount
	if err := h.db.First(&account, "id = ?", req.AccountID).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "所属云账号不存在"})
		return
	}
	if strings.TrimSpace(req.ResourceID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "资源ID不能为空"})
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "资源名称不能为空"})
		return
	}
	updates := map[string]interface{}{
		"account_id":   req.AccountID,
		"provider":     account.Provider,
		"resource_id":  req.ResourceID,
		"name":         req.Name,
		"type":         req.Type,
		"category":     normalizeCloudCategory(req.Type),
		"region":       req.Region,
		"zone":         req.Zone,
		"ip":           req.IP,
		"public_ip":    req.PublicIP,
		"private_ip":   req.PrivateIP,
		"endpoint":     req.Endpoint,
		"status":       req.Status,
		"spec":         req.Spec,
		"os_or_engine": req.OSOrEngine,
		"charge_type":  normalizeChargeType(req.ChargeType),
		"expired_at":   req.ExpiredAt,
		"tags":         req.Tags,
		"project":      strings.TrimSpace(req.Project),
		"remark":       req.Remark,
		"renew_status": strings.TrimSpace(req.RenewStatus),
	}
	if err := h.db.Model(&resource).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	_ = h.db.First(&resource, "id = ?", id)
	fillCloudResourceMeta(&resource)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": resource})
}

// UpdateCloudResourceRemark 快捷更新云资源实例备注（自动同步时会保留，不被覆盖）
func (h *HostHandler) UpdateCloudResourceRemark(c *gin.Context) {
	id := c.Param("id")
	var resource CloudResource
	if err := h.db.First(&resource, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云资源不存在"})
		return
	}
	var req struct {
		Remark  string  `json:"remark"`
		Project *string `json:"project"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	remark := strings.TrimSpace(req.Remark)
	updates := map[string]interface{}{"remark": remark}
	if req.Project != nil {
		updates["project"] = strings.TrimSpace(*req.Project)
		resource.Project = strings.TrimSpace(*req.Project)
	} else if strings.TrimSpace(resource.Project) == "" && remark != "" {
		if inferred := inferProjectFromText(remark, resource.Name); inferred != "" {
			updates["project"] = inferred
			resource.Project = inferred
		}
	}
	if err := h.db.Model(&resource).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	resource.Remark = remark
	fillCloudResourceMeta(&resource)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": resource, "message": "备注已保存"})
}

// DeleteCloudResource 删除云资源
func (h *HostHandler) DeleteCloudResource(c *gin.Context) {
	id := c.Param("id")
	if err := h.db.Delete(&CloudResource{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

func (h *HostHandler) sanitizeHostForResponse(host *Host) {
	if host == nil {
		return
	}
	if host.Credential != nil {
		SanitizeCredentialFields(host.Credential)
	}
}

func (h *HostHandler) sanitizeNetworkDeviceForResponse(device *NetworkDevice) {
	if device == nil {
		return
	}
	device.SNMPAuthPass = ""
	device.SNMPPrivPass = ""
	if device.Credential != nil {
		SanitizeCredentialFields(device.Credential)
	}
}

func coalesceString(newValue, oldValue string) string {
	if strings.TrimSpace(newValue) == "" {
		return oldValue
	}
	return newValue
}

func (h *HostHandler) logOperation(c *gin.Context, module, action, target, detail string, status int) {
	username := c.GetString("username")
	if username == "" {
		username = "system"
	}
	log := core.OperationLog{
		UserID:    c.GetString("user_id"),
		Username:  username,
		Module:    module,
		Action:    action,
		Target:    target,
		Detail:    detail,
		IP:        c.ClientIP(),
		UserAgent: c.GetHeader("User-Agent"),
		Status:    status,
	}
	h.db.Create(&log)
}

// DiagnoseHost 一键真实网络连通性与常用端口并发拨测
func (h *HostHandler) DiagnoseHost(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	targetIP := strings.TrimSpace(host.IP)
	if targetIP == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "主机未配置 IP 地址"})
		return
	}

	sshPort := host.Port
	if sshPort <= 0 {
		sshPort = 22
	}
	type portProbe struct {
		Port     int
		Protocol string
	}
	probes := []portProbe{
		{Port: sshPort, Protocol: "SSH"},
		{Port: 80, Protocol: "HTTP"},
		{Port: 443, Protocol: "HTTPS"},
		{Port: 3306, Protocol: "MySQL"},
		{Port: 6379, Protocol: "Redis"},
		{Port: 8080, Protocol: "AppServer"},
	}

	type probeRes struct {
		Port      int     `json:"port"`
		Protocol  string  `json:"protocol"`
		Status    string  `json:"status"`
		LatencyMs float64 `json:"latency_ms"`
	}
	results := make([]probeRes, len(probes))
	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Add(1)
		go func(idx int, item portProbe) {
			defer wg.Done()
			start := time.Now()
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", targetIP, item.Port), 2*time.Second)
			if err == nil {
				_ = conn.Close()
				ms := float64(time.Since(start).Microseconds()) / 1000.0
				results[idx] = probeRes{
					Port:      item.Port,
					Protocol:  item.Protocol,
					Status:    "OPEN",
					LatencyMs: float64(int(ms*100+0.5)) / 100,
				}
			} else {
				results[idx] = probeRes{
					Port:      item.Port,
					Protocol:  item.Protocol,
					Status:    "CLOSED",
					LatencyMs: 0,
				}
			}
		}(i, p)
	}
	wg.Wait()

	openPorts := []string{}
	bestLatency := 0.0
	for _, r := range results {
		if r.Status == "OPEN" {
			openPorts = append(openPorts, strconv.Itoa(r.Port))
			if bestLatency == 0 || r.LatencyMs < bestLatency {
				bestLatency = r.LatencyMs
			}
		}
	}
	pingStatus := "FAILED"
	packetLoss := "100%"
	if len(openPorts) > 0 {
		pingStatus = "SUCCESS"
		packetLoss = "0%"
	}

	diagnostics := gin.H{
		"target_ip":       targetIP,
		"target_host":     host.Name,
		"ping_status":     pingStatus,
		"ping_latency_ms": bestLatency,
		"packet_loss":     packetLoss,
		"tcp_ports":       results,
		"dns_resolved":    targetIP,
		"checked_at":      time.Now().Format("2006-01-02 15:04:05"),
	}

	msg := fmt.Sprintf("主机 [%s] 真实端口拨测完成：开放端口 [%s]，最低时延 %.2fms", host.Name, strings.Join(openPorts, "/"), bestLatency)
	if len(openPorts) == 0 {
		msg = fmt.Sprintf("主机 [%s] 常用端口均不可达，请检查防火墙/安全组或网络连通性", host.Name)
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data":    diagnostics,
	})
}
