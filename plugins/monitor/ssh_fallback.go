package monitor

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/plugins/cmdb"
)

// GetSSHHostMetrics 返回无 Prometheus 场景下的轻量 SSH 采集主机指标
func (h *MonitorHandler) GetSSHHostMetrics(c *gin.Context) {
	var totalHosts int64
	var credHosts int64
	if h.db != nil {
		h.db.Model(&cmdb.Host{}).Count(&totalHosts)
		h.db.Model(&cmdb.Host{}).Where("credential_id != '' AND credential_id IS NOT NULL").Count(&credHosts)
	}

	hosts := []HostMetrics{}
	if h.collector != nil {
		m := h.collector.GetMetrics()
		if len(m.Hosts) > 0 {
			hosts = m.Hosts
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"hosts":            hosts,
			"total_cmdb_hosts": totalHosts,
			"cred_cmdb_hosts":  credHosts,
			"collected_count":  len(hosts),
		},
	})
}

// TriggerSSHHostCollect 立即触发一次轻量 SSH 主机指标采集（免 Prometheus / 免 Agent）
func (h *MonitorHandler) TriggerSSHHostCollect(c *gin.Context) {
	var totalHosts int64
	var credHosts int64
	if h.db != nil {
		h.db.Model(&cmdb.Host{}).Count(&totalHosts)
		h.db.Model(&cmdb.Host{}).Where("credential_id != '' AND credential_id IS NOT NULL").Count(&credHosts)
	}

	if h.collector == nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "SSH 采集器未初始化",
			"data": gin.H{
				"hosts":            []HostMetrics{},
				"total_cmdb_hosts": totalHosts,
				"cred_cmdb_hosts":  credHosts,
				"collected_count":  0,
			},
		})
		return
	}

	hosts := h.collector.collectHosts()
	h.collector.mu.Lock()
	if h.collector.metrics == nil {
		h.collector.metrics = &SystemMetrics{}
	}
	h.collector.metrics.Hosts = hosts
	h.collector.mu.Unlock()

	msg := fmt.Sprintf("SSH 轻量采集完成：扫描 %d 台主机，成功采集 %d 台实时指标", totalHosts, len(hosts))
	if totalHosts == 0 {
		msg = "CMDB 主机管理暂无纳管主机，可先前往「云资源」一键纳管 ECS 实例"
	} else if len(hosts) == 0 && credHosts == 0 {
		msg = fmt.Sprintf("CMDB 已有 %d 台主机，但尚未绑定 SSH 凭据，绑定凭据后即可免 Prometheus 采集", totalHosts)
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data": gin.H{
			"hosts":            hosts,
			"total_cmdb_hosts": totalHosts,
			"cred_cmdb_hosts":  credHosts,
			"collected_count":  len(hosts),
		},
	})
}
