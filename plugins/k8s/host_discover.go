package k8s

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"github.com/lazyautoops/lazy-auto-ops/plugins/cmdb"
	"gorm.io/gorm"
)

const k8sHostProbeScript = `#!/bin/sh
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
fi
RUNTIME="none"
if command -v docker >/dev/null 2>&1 && docker version --format '{{.Server.Version}}' >/dev/null 2>&1; then
  RUNTIME="docker"
elif pgrep -x containerd >/dev/null 2>&1; then
  RUNTIME="containerd"
fi
HAS_KUBECONFIG="0"
KUBECONFIG_PATH=""
for p in /etc/kubernetes/admin.conf /root/.kube/config /etc/rancher/k3s/k3s.yaml; do
  if [ -r "$p" ]; then
    HAS_KUBECONFIG="1"
    KUBECONFIG_PATH="$p"
    break
  fi
done
CLUSTER_NODES="0"
if [ "$K8S_MASTER" = "1" ] && [ -n "$KUBECONFIG_PATH" ] && command -v kubectl >/dev/null 2>&1; then
  CLUSTER_NODES="$(kubectl --kubeconfig="$KUBECONFIG_PATH" get nodes --no-headers 2>/dev/null | wc -l | tr -dc '0-9')"
fi
printf 'KUBELET_ACTIVE=%s\n' "$KUBELET_ACTIVE"
printf 'K8S_MASTER=%s\n' "$K8S_MASTER"
printf 'K8S_VER=%s\n' "$K8S_VER"
printf 'RUNTIME=%s\n' "$RUNTIME"
printf 'HAS_KUBECONFIG=%s\n' "$HAS_KUBECONFIG"
printf 'KUBECONFIG_PATH=%s\n' "$KUBECONFIG_PATH"
printf 'CLUSTER_NODES=%s\n' "${CLUSTER_NODES:-0}"
`

var kubeconfigServerLocalRe = regexp.MustCompile(`(?m)^(\s*server:\s*https?://)(127\.0\.0\.1|localhost)(:\d+.*)$`)

// K8sHostDiscoveryItem CMDB 主机 K8s 角色探测结果
type K8sHostDiscoveryItem struct {
	HostID         string `json:"host_id"`
	HostName       string `json:"host_name"`
	HostIP         string `json:"host_ip"`
	HostPort       int    `json:"host_port"`
	Reachable      bool   `json:"reachable"`
	IsK8sNode      bool   `json:"is_k8s_node"`
	NodeRole       string `json:"node_role"` // master | worker | none
	NodeRoleLabel  string `json:"node_role_label"`
	K8sVersion     string `json:"k8s_version"`
	Runtime        string `json:"runtime"`
	KubeletActive  bool   `json:"kubelet_active"`
	HasKubeConfig  bool   `json:"has_kubeconfig"`
	KubeConfigPath string `json:"kubeconfig_path,omitempty"`
	ClusterNodes   int    `json:"cluster_nodes"`
	Error          string `json:"error,omitempty"`
}

func parseK8sHostProbe(output string) K8sHostDiscoveryItem {
	kv := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		kv[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
	}
	kubelet := kv["KUBELET_ACTIVE"] == "1"
	master := kv["K8S_MASTER"] == "1"
	role := "none"
	label := "非 K8s 节点"
	if master {
		role = "master"
		label = "K8s Master (Control-Plane)"
	} else if kubelet {
		role = "worker"
		label = "K8s Worker 节点"
	}
	nodes, _ := strconv.Atoi(kv["CLUSTER_NODES"])
	return K8sHostDiscoveryItem{
		Reachable:      true,
		IsK8sNode:      master || kubelet,
		NodeRole:       role,
		NodeRoleLabel:  label,
		K8sVersion:     kv["K8S_VER"],
		Runtime:        kv["RUNTIME"],
		KubeletActive:  kubelet,
		HasKubeConfig:  kv["HAS_KUBECONFIG"] == "1",
		KubeConfigPath: kv["KUBECONFIG_PATH"],
		ClusterNodes:   nodes,
	}
}

func rewriteKubeconfigLocalServer(kubeconfig, hostIP string) (string, string) {
	replaced := kubeconfigServerLocalRe.ReplaceAllString(kubeconfig, "${1}"+hostIP+"${3}")
	apiServer := ""
	serverLineRe := regexp.MustCompile(`(?m)^\s*server:\s*(https?://[^\s]+)`)
	if m := serverLineRe.FindStringSubmatch(replaced); len(m) > 1 {
		apiServer = strings.TrimSpace(m[1])
	}
	return replaced, apiServer
}

func (h *K8sHandler) buildSSHForHost(host *cmdb.Host, timeout time.Duration) (*core.SSHClient, error) {
	if host.Credential == nil {
		return nil, fmt.Errorf("未绑定 SSH 凭据")
	}
	credCopy := *host.Credential
	if err := cmdb.DecryptCredentialFields(h.secretKey, &credCopy); err != nil {
		return nil, fmt.Errorf("解密凭据失败: %w", err)
	}
	port := host.Port
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(credCopy.Username)
	if user == "" {
		user = "root"
	}
	return &core.SSHClient{
		Host:     host.IP,
		Port:     port,
		Username: user,
		Password: credCopy.Password,
		Key:      credCopy.PrivateKey,
		Timeout:  timeout,
	}, nil
}

// DiscoverK8sFromHosts 从 CMDB 主机探测 K8s Master / Worker 节点与集群接入就绪度
func (h *K8sHandler) DiscoverK8sFromHosts(c *gin.Context) {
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

	items := make([]K8sHostDiscoveryItem, len(hosts))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i := range hosts {
		wg.Add(1)
		go func(idx int, host cmdb.Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			item := K8sHostDiscoveryItem{
				HostID:        host.ID,
				HostName:      host.Name,
				HostIP:        host.IP,
				HostPort:      host.Port,
				NodeRole:      "none",
				NodeRoleLabel: "非 K8s 节点",
				Runtime:       "none",
			}
			client, err := h.buildSSHForHost(&host, 10*time.Second)
			if err != nil {
				item.Error = err.Error()
				items[idx] = item
				return
			}
			out, stderr, execErr := client.Execute(k8sHostProbeScript)
			if execErr != nil && strings.TrimSpace(out) == "" {
				msg := strings.TrimSpace(stderr)
				if msg == "" {
					msg = execErr.Error()
				}
				item.Error = "SSH 探测失败: " + msg
				items[idx] = item
				return
			}
			parsed := parseK8sHostProbe(out)
			parsed.HostID = host.ID
			parsed.HostName = host.Name
			parsed.HostIP = host.IP
			parsed.HostPort = host.Port
			items[idx] = parsed
		}(i, hosts[i])
	}
	wg.Wait()

	masterCount := 0
	workerCount := 0
	for _, it := range items {
		if it.NodeRole == "master" {
			masterCount++
		} else if it.NodeRole == "worker" {
			workerCount++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("探测完成：共扫描 %d 台主机，识别 K8s Master %d 台、Worker %d 台", len(items), masterCount, workerCount),
		"data": gin.H{
			"total":        len(items),
			"master_count": masterCount,
			"worker_count": workerCount,
			"items":        items,
		},
	})
}

// ImportClusterFromHost 从选中的 K8s Master 主机自动拉取 kubeconfig 并一键接入 K8s 集群管理
func (h *K8sHandler) ImportClusterFromHost(c *gin.Context) {
	var req struct {
		HostID      string `json:"host_id" binding:"required"`
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择目标 K8s Master 主机"})
		return
	}

	var host cmdb.Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", req.HostID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机不存在"})
		return
	}
	client, err := h.buildSSHForHost(&host, 15*time.Second)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}

	fetchCmd := `
for p in /etc/kubernetes/admin.conf /root/.kube/config /etc/rancher/k3s/k3s.yaml; do
  if [ -r "$p" ]; then
    if command -v kubectl >/dev/null 2>&1; then
      kubectl --kubeconfig="$p" config view --raw --flatten 2>/dev/null || cat "$p"
    else
      cat "$p"
    fi
    exit 0
  fi
done
exit 1
`
	rawCfg, stderr, execErr := client.Execute(fetchCmd)
	if execErr != nil || !strings.Contains(rawCfg, "clusters:") {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "未能从该主机读取有效 KubeConfig（请确认目标为 K8s Master 节点且可读 /etc/kubernetes/admin.conf）: " + strings.TrimSpace(stderr),
		})
		return
	}

	kubeconfig, apiServer := rewriteKubeconfigLocalServer(rawCfg, host.IP)
	clusterName := strings.TrimSpace(req.Name)
	if clusterName == "" {
		clusterName = "k8s-" + host.Name
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = host.Name + " K8s 集群"
	}

	var existing Cluster
	findErr := h.db.Where("name = ?", clusterName).First(&existing).Error
	if findErr == gorm.ErrRecordNotFound {
		cluster := Cluster{
			Name:        clusterName,
			DisplayName: displayName,
			APIServer:   apiServer,
			KubeConfig:  kubeconfig,
			Description: strings.TrimSpace(req.Description),
			Status:      0,
		}
		if err := h.db.Create(&cluster).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存集群失败: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": fmt.Sprintf("已从主机 %s 自动导入 K8s 集群「%s」", host.Name, displayName),
			"data":    cluster,
		})
		return
	}
	if findErr == nil {
		_ = h.db.Model(&existing).Updates(map[string]interface{}{
			"display_name": displayName,
			"api_server":   apiServer,
			"kube_config":  kubeconfig,
			"description":  strings.TrimSpace(req.Description),
		}).Error
		_ = h.db.First(&existing, "id = ?", existing.ID)
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": fmt.Sprintf("已更新 K8s 集群「%s」配置", displayName),
			"data":    existing,
		})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": findErr.Error()})
}
