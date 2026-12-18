package docker

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"github.com/lazyautoops/lazy-auto-ops/plugins/cmdb"
	"gorm.io/gorm"
)

// probeContainerK8sHostScript 只读探测脚本：一次 SSH 识别 Docker / Containerd / Swarm / K8s Master / K8s Worker
const probeContainerK8sHostScript = `#!/bin/sh
DOCKER_INSTALLED="0"
DOCKER_VER=""
DOCKER_RUNNING="0"
DOCKER_CONTAINERS="0"
DOCKER_IMAGES="0"
SWARM_STATE="inactive"
SWARM_CONTROL="false"
if command -v docker >/dev/null 2>&1; then
  DOCKER_INSTALLED="1"
  DOCKER_VER="$(docker version --format '{{.Server.Version}}' 2>/dev/null || true)"
  if [ -n "$DOCKER_VER" ]; then
    DOCKER_RUNNING="1"
    DOCKER_CONTAINERS="$(docker ps -aq 2>/dev/null | wc -l | tr -dc '0-9')"
    DOCKER_IMAGES="$(docker images -q 2>/dev/null | sort -u | wc -l | tr -dc '0-9')"
    SWARM_RAW="$(docker info --format '{{.Swarm.LocalNodeState}}|{{.Swarm.ControlAvailable}}' 2>/dev/null || true)"
    if [ -n "$SWARM_RAW" ]; then
      SWARM_STATE="$(echo "$SWARM_RAW" | cut -d'|' -f1)"
      SWARM_CONTROL="$(echo "$SWARM_RAW" | cut -d'|' -f2)"
    fi
  fi
fi

CONTAINERD_ACTIVE="0"
if pgrep -x containerd >/dev/null 2>&1 || command -v ctr >/dev/null 2>&1; then
  CONTAINERD_ACTIVE="1"
fi

KUBELET_ACTIVE="0"
if pgrep -x kubelet >/dev/null 2>&1 || pgrep -f 'k3s server' >/dev/null 2>&1 || pgrep -f 'k3s agent' >/dev/null 2>&1 || pgrep -f 'rke2' >/dev/null 2>&1; then
  KUBELET_ACTIVE="1"
fi

K8S_MASTER="0"
if pgrep -f 'kube-apiserver' >/dev/null 2>&1 || [ -f /etc/kubernetes/manifests/kube-apiserver.yaml ] || pgrep -f 'k3s server' >/dev/null 2>&1 || [ -f /var/lib/rancher/rke2/server/manifests/kube-apiserver.yaml ]; then
  K8S_MASTER="1"
fi

K8S_VER=""
if command -v kubelet >/dev/null 2>&1; then
  K8S_VER="$(kubelet --version 2>/dev/null | awk '{print $2}' | tr -d '\r\n')"
elif command -v k3s >/dev/null 2>&1; then
  K8S_VER="$(k3s --version 2>/dev/null | head -n1 | awk '{print $3}' | tr -d '\r\n')"
elif command -v kubectl >/dev/null 2>&1; then
  K8S_VER="$(kubectl version --client --short 2>/dev/null | head -n1 | awk '{print $3}' | tr -d '\r\n')"
fi

HAS_KUBECONFIG="0"
if [ -r /etc/kubernetes/admin.conf ] || [ -r /root/.kube/config ] || [ -r /etc/rancher/k3s/k3s.yaml ]; then
  HAS_KUBECONFIG="1"
fi

printf 'DOCKER_INSTALLED=%s\n' "$DOCKER_INSTALLED"
printf 'DOCKER_RUNNING=%s\n' "$DOCKER_RUNNING"
printf 'DOCKER_VER=%s\n' "$DOCKER_VER"
printf 'DOCKER_CONTAINERS=%s\n' "${DOCKER_CONTAINERS:-0}"
printf 'DOCKER_IMAGES=%s\n' "${DOCKER_IMAGES:-0}"
printf 'SWARM_STATE=%s\n' "$SWARM_STATE"
printf 'SWARM_CONTROL=%s\n' "$SWARM_CONTROL"
printf 'CONTAINERD_ACTIVE=%s\n' "$CONTAINERD_ACTIVE"
printf 'KUBELET_ACTIVE=%s\n' "$KUBELET_ACTIVE"
printf 'K8S_MASTER=%s\n' "$K8S_MASTER"
printf 'K8S_VER=%s\n' "$K8S_VER"
printf 'HAS_KUBECONFIG=%s\n' "$HAS_KUBECONFIG"
`

// HostRuntimeProbeResult 主机容器与 K8s 角色探测结果
type HostRuntimeProbeResult struct {
	HostID          string `json:"host_id"`
	HostName        string `json:"host_name"`
	HostIP          string `json:"host_ip"`
	HostPort        int    `json:"host_port"`
	Reachable       bool   `json:"reachable"`
	DeployMode      string `json:"deploy_mode"` // cluster | standalone | none
	NodeRole        string `json:"node_role"`   // k8s_master | k8s_worker | swarm_manager | swarm_worker | docker_standalone | containerd_node | none
	NodeRoleLabel   string `json:"node_role_label"`
	Runtime         string `json:"runtime"` // docker | containerd | none
	DockerInstalled bool   `json:"docker_installed"`
	DockerRunning   bool   `json:"docker_running"`
	DockerVersion   string `json:"docker_version"`
	ContainerCount  int    `json:"container_count"`
	ImageCount      int    `json:"image_count"`
	KubeletActive   bool   `json:"kubelet_active"`
	K8sMaster       bool   `json:"k8s_master"`
	K8sVersion      string `json:"k8s_version"`
	HasKubeConfig   bool   `json:"has_kubeconfig"`
	AlreadyAdded    bool   `json:"already_added"`
	DockerHostID    string `json:"docker_host_id,omitempty"`
	Error           string `json:"error,omitempty"`
}

func nodeRoleDisplayLabel(role string) string {
	switch role {
	case "k8s_master":
		return "K8s Master 节点"
	case "k8s_worker":
		return "K8s Worker 节点"
	case "swarm_manager":
		return "Swarm Manager"
	case "swarm_worker":
		return "Swarm Worker"
	case "docker_standalone":
		return "单机 Docker"
	case "containerd_node":
		return "单机 Containerd"
	default:
		return "未安装容器运行时"
	}
}

func parseHostRuntimeProbe(output string) HostRuntimeProbeResult {
	kv := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		kv[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
	}

	res := HostRuntimeProbeResult{
		Reachable:       true,
		DockerInstalled: kv["DOCKER_INSTALLED"] == "1",
		DockerRunning:   kv["DOCKER_RUNNING"] == "1",
		DockerVersion:   kv["DOCKER_VER"],
		KubeletActive:   kv["KUBELET_ACTIVE"] == "1",
		K8sMaster:       kv["K8S_MASTER"] == "1",
		K8sVersion:      kv["K8S_VER"],
		HasKubeConfig:   kv["HAS_KUBECONFIG"] == "1",
	}
	res.ContainerCount, _ = strconv.Atoi(kv["DOCKER_CONTAINERS"])
	res.ImageCount, _ = strconv.Atoi(kv["DOCKER_IMAGES"])

	containerdActive := kv["CONTAINERD_ACTIVE"] == "1"
	swarmActive := strings.EqualFold(kv["SWARM_STATE"], "active")
	swarmControl := strings.EqualFold(kv["SWARM_CONTROL"], "true")

	if res.DockerRunning {
		res.Runtime = "docker"
	} else if containerdActive {
		res.Runtime = "containerd"
	} else {
		res.Runtime = "none"
	}

	switch {
	case res.K8sMaster:
		res.DeployMode = "cluster"
		res.NodeRole = "k8s_master"
	case res.KubeletActive:
		res.DeployMode = "cluster"
		res.NodeRole = "k8s_worker"
	case swarmActive && swarmControl:
		res.DeployMode = "cluster"
		res.NodeRole = "swarm_manager"
	case swarmActive:
		res.DeployMode = "cluster"
		res.NodeRole = "swarm_worker"
	case res.DockerRunning || res.DockerInstalled:
		res.DeployMode = "standalone"
		res.NodeRole = "docker_standalone"
	case containerdActive:
		res.DeployMode = "standalone"
		res.NodeRole = "containerd_node"
	default:
		res.DeployMode = "none"
		res.NodeRole = "none"
	}
	res.NodeRoleLabel = nodeRoleDisplayLabel(res.NodeRole)
	return res
}

func (h *DockerHandler) probeSingleCMDBHost(host *cmdb.Host) HostRuntimeProbeResult {
	base := HostRuntimeProbeResult{
		HostID:        host.ID,
		HostName:      host.Name,
		HostIP:        host.IP,
		HostPort:      host.Port,
		DeployMode:    "none",
		NodeRole:      "none",
		NodeRoleLabel: nodeRoleDisplayLabel("none"),
		Runtime:       "none",
	}
	if host.Credential == nil {
		base.Error = "未绑定 SSH 凭据"
		return base
	}
	credCopy := *host.Credential
	if err := cmdb.DecryptCredentialFields(h.secretKey, &credCopy); err != nil {
		base.Error = "解密凭据失败: " + err.Error()
		return base
	}
	port := host.Port
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(credCopy.Username)
	if user == "" {
		user = "root"
	}
	client := &core.SSHClient{
		Host:     host.IP,
		Port:     port,
		Username: user,
		Password: credCopy.Password,
		Key:      credCopy.PrivateKey,
		Timeout:  10 * time.Second,
	}
	out, stderr, err := client.Execute(probeContainerK8sHostScript)
	if err != nil && strings.TrimSpace(out) == "" {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = err.Error()
		}
		base.Error = "SSH 探测失败: " + msg
		return base
	}
	parsed := parseHostRuntimeProbe(out)
	parsed.HostID = host.ID
	parsed.HostName = host.Name
	parsed.HostIP = host.IP
	parsed.HostPort = port
	return parsed
}

// ProbeCMDBHosts 扫描选中（或全部已纳管）CMDB 主机的容器运行时、单机/集群形态及 K8s Master/Worker 角色
func (h *DockerHandler) ProbeCMDBHosts(c *gin.Context) {
	var req struct {
		HostIDs []string `json:"host_ids"`
	}
	_ = c.ShouldBindJSON(&req)

	query := h.db.Preload("Credential")
	if len(req.HostIDs) > 0 {
		query = query.Where("id IN ?", req.HostIDs)
	} else {
		query = query.Where("credential_id IS NOT NULL AND credential_id <> ''")
	}
	var hosts []cmdb.Host
	if err := query.Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(hosts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未找到已绑定凭据的 CMDB 主机"})
		return
	}

	var existing []DockerHost
	_ = h.db.Find(&existing).Error
	existingByHostID := make(map[string]string)
	for _, dh := range existing {
		existingByHostID[dh.HostID] = dh.ID
	}

	results := make([]HostRuntimeProbeResult, len(hosts))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i := range hosts {
		wg.Add(1)
		go func(idx int, host cmdb.Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r := h.probeSingleCMDBHost(&host)
			if dhID, ok := existingByHostID[host.ID]; ok {
				r.AlreadyAdded = true
				r.DockerHostID = dhID
			}
			results[idx] = r
		}(i, hosts[i])
	}
	wg.Wait()

	dockerReady := 0
	k8sNodes := 0
	clusterNodes := 0
	standaloneNodes := 0
	for _, r := range results {
		if r.DockerRunning {
			dockerReady++
		}
		if r.NodeRole == "k8s_master" || r.NodeRole == "k8s_worker" {
			k8sNodes++
		}
		if r.DeployMode == "cluster" {
			clusterNodes++
		} else if r.DeployMode == "standalone" {
			standaloneNodes++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("探测完成：共 %d 台主机，Docker 运行中 %d 台，集群节点 %d 台，单机容器 %d 台", len(results), dockerReady, clusterNodes, standaloneNodes),
		"data": gin.H{
			"total":            len(results),
			"docker_ready":     dockerReady,
			"k8s_nodes":        k8sNodes,
			"cluster_nodes":    clusterNodes,
			"standalone_nodes": standaloneNodes,
			"items":            results,
		},
	})
}

// BatchAddHosts 批量选择 CMDB 主机接入容器管理，并自动识别写入集群/单机形态与 K8s 角色
func (h *DockerHandler) BatchAddHosts(c *gin.Context) {
	var req struct {
		HostIDs []string `json:"host_ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.HostIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请至少选择 1 台 CMDB 主机"})
		return
	}

	var hosts []cmdb.Host
	if err := h.db.Preload("Credential").Where("id IN ?", req.HostIDs).Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	probed := make([]HostRuntimeProbeResult, len(hosts))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i := range hosts {
		wg.Add(1)
		go func(idx int, host cmdb.Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			probed[idx] = h.probeSingleCMDBHost(&host)
		}(i, hosts[i])
	}
	wg.Wait()

	now := time.Now()
	added := 0
	updated := 0
	var outHosts []DockerHost

	for _, r := range probed {
		status := "offline"
		lastErr := r.Error
		if r.DockerRunning {
			status = "online"
			lastErr = ""
		} else if r.Reachable && r.NodeRole == "containerd_node" {
			status = "online"
			lastErr = "检测到 Containerd 运行时（未安装 Docker CLI）"
		} else if r.Reachable && !r.DockerInstalled {
			status = "error"
			lastErr = "主机 SSH 连通，但未安装 Docker"
		} else if r.Reachable && !r.DockerRunning {
			status = "offline"
			lastErr = "已安装 Docker 但服务未运行"
		}

		var existing DockerHost
		err := h.db.Where("host_id = ?", r.HostID).First(&existing).Error
		if err == gorm.ErrRecordNotFound {
			dh := DockerHost{
				Name:           r.HostName,
				HostID:         r.HostID,
				HostIP:         r.HostIP,
				DeployMode:     r.DeployMode,
				NodeRole:       r.NodeRole,
				Runtime:        r.Runtime,
				K8sVersion:     r.K8sVersion,
				Status:         status,
				Version:        r.DockerVersion,
				ContainerCount: r.ContainerCount,
				ImageCount:     r.ImageCount,
				LastCheckAt:    &now,
				LastError:      lastErr,
			}
			if status == "online" {
				dh.LastOnlineAt = &now
			}
			if createErr := h.db.Create(&dh).Error; createErr == nil {
				added++
				outHosts = append(outHosts, dh)
			}
		} else if err == nil {
			updates := map[string]interface{}{
				"name":            r.HostName,
				"host_ip":         r.HostIP,
				"deploy_mode":     r.DeployMode,
				"node_role":       r.NodeRole,
				"runtime":         r.Runtime,
				"k8s_version":     r.K8sVersion,
				"status":          status,
				"version":         r.DockerVersion,
				"container_count": r.ContainerCount,
				"image_count":     r.ImageCount,
				"last_check_at":   &now,
				"last_error":      lastErr,
			}
			if status == "online" {
				updates["last_online_at"] = &now
			}
			if updErr := h.db.Model(&existing).Updates(updates).Error; updErr == nil {
				_ = h.db.First(&existing, "id = ?", existing.ID)
				updated++
				outHosts = append(outHosts, existing)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("容器环境接入完成：新增 %d 台，更新 %d 台", added, updated),
		"data": gin.H{
			"added":   added,
			"updated": updated,
			"hosts":   outHosts,
		},
	})
}
