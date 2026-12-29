package dashboard

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type sreRadarRiskItem struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Count    int    `json:"count"`
	Severity string `json:"severity"` // danger | warning | ok
	Path     string `json:"path"`
	Detail   string `json:"detail"`
}

// GetSRERadar 今日 SRE 风险待办雷达与一键运维晨报
func (h *DashboardHandler) GetSRERadar(c *gin.Context) {
	now := time.Now()
	var items []sreRadarRiskItem

	// 1. 离线主机
	var offlineHosts int64
	if h.db.Migrator().HasTable("hosts") {
		_ = h.db.Table("hosts").Where("deleted_at IS NULL AND status != 1").Count(&offlineHosts).Error
	}
	items = append(items, sreRadarRiskItem{
		Key:      "offline_hosts",
		Title:    "离线主机",
		Count:    int(offlineHosts),
		Severity: radarSeverity(int(offlineHosts), 1),
		Path:     "/host",
		Detail:   fmt.Sprintf("%d 台主机当前离线或不可达", offlineHosts),
	})

	// 2. 待人工续费的临期/过期云资源（剔除已开自动续费和已忽略）
	var manualRenewCnt int64
	var highRDSDiskCnt int
	if h.db.Migrator().HasTable("cloud_resources") {
		_ = h.db.Table("cloud_resources").
			Where("deleted_at IS NULL AND expired_at IS NOT NULL AND expired_at <= ? AND (auto_renew IS NULL OR auto_renew = 0) AND (renew_status IS NULL OR renew_status NOT IN ('renewed','ignored'))", now.AddDate(0, 0, 30)).
			Count(&manualRenewCnt).Error

		// 3. RDS 存储使用率 >= 85%
		var rdsRows []struct {
			Name  string
			Extra string
		}
		_ = h.db.Table("cloud_resources").
			Select("name, extra").
			Where("deleted_at IS NULL AND (category = 'rds' OR type = 'rds') AND extra != ''").
			Find(&rdsRows).Error
		for _, r := range rdsRows {
			var ext map[string]interface{}
			if json.Unmarshal([]byte(r.Extra), &ext) == nil {
				if pct, ok := ext["storage_use_pct"].(float64); ok && pct >= 85 {
					highRDSDiskCnt++
				}
			}
		}
	}
	items = append(items, sreRadarRiskItem{
		Key:      "manual_renew",
		Title:    "待人工续费",
		Count:    int(manualRenewCnt),
		Severity: radarSeverity(int(manualRenewCnt), 1),
		Path:     "/cmdb/cloud?tab=resources&expire=alert",
		Detail:   fmt.Sprintf("%d 项云资源 30 天内到期且未开自动续费", manualRenewCnt),
	})
	items = append(items, sreRadarRiskItem{
		Key:      "rds_disk",
		Title:    "RDS 存储高水位",
		Count:    highRDSDiskCnt,
		Severity: radarSeverity(highRDSDiskCnt, 1),
		Path:     "/cmdb/cloud?tab=resources",
		Detail:   fmt.Sprintf("%d 个 RDS 实例存储使用率 ≥ 85%%", highRDSDiskCnt),
	})

	// 4. ESXi 宿主机异常或存储池 >= 85%
	var esxiRiskCnt int
	if h.db.Migrator().HasTable("esxi_hosts") {
		var esxiRows []struct {
			Status         int
			StorageTotalGB float64
			StorageUsedGB  float64
		}
		_ = h.db.Table("esxi_hosts").
			Select("status, storage_total_gb, storage_used_gb").
			Where("deleted_at IS NULL AND status != 0").
			Find(&esxiRows).Error
		for _, e := range esxiRows {
			if e.Status == 2 {
				esxiRiskCnt++
			} else if e.StorageTotalGB > 0 && (e.StorageUsedGB/e.StorageTotalGB)*100 >= 85 {
				esxiRiskCnt++
			}
		}
	}
	items = append(items, sreRadarRiskItem{
		Key:      "esxi_risk",
		Title:    "ESXi 宿主机/存储预警",
		Count:    esxiRiskCnt,
		Severity: radarSeverity(esxiRiskCnt, 1),
		Path:     "/esxi",
		Detail:   fmt.Sprintf("%d 台 ESXi 宿主机异常或存储使用率 ≥ 85%%", esxiRiskCnt),
	})

	// 5. 未处理严重告警
	var critAlerts int64
	if h.db.Migrator().HasTable("alerts") {
		_ = h.db.Table("alerts").Where("deleted_at IS NULL AND status = 0 AND severity = 'critical'").Count(&critAlerts).Error
	}
	items = append(items, sreRadarRiskItem{
		Key:      "critical_alerts",
		Title:    "未处理严重告警",
		Count:    int(critAlerts),
		Severity: radarSeverity(int(critAlerts), 1),
		Path:     "/alert/events",
		Detail:   fmt.Sprintf("%d 条 Critical 告警待认领处理", critAlerts),
	})

	// 6. 15 天内过期 SSL 证书
	var sslExpiring int64
	if h.db.Migrator().HasTable("ssl_certificates") {
		_ = h.db.Table("ssl_certificates").Where("deleted_at IS NULL AND not_after IS NOT NULL AND not_after <= ?", now.AddDate(0, 0, 15)).Count(&sslExpiring).Error
	}
	items = append(items, sreRadarRiskItem{
		Key:      "ssl_expiring",
		Title:    "SSL 证书临期",
		Count:    int(sslExpiring),
		Severity: radarSeverity(int(sslExpiring), 1),
		Path:     "/domain/ssl",
		Detail:   fmt.Sprintf("%d 张 SSL 证书 15 天内过期", sslExpiring),
	})

	totalRisks := 0
	var lines []string
	lines = append(lines, fmt.Sprintf("【LazyOps 每日 SRE 巡检晨报 · %s】", now.Format("2006-01-02 15:04")))
	for _, it := range items {
		totalRisks += it.Count
		mark := "正常"
		if it.Count > 0 {
			mark = fmt.Sprintf("需关注 (%d)", it.Count)
		}
		lines = append(lines, fmt.Sprintf("- %s：%s（%s）", it.Title, mark, it.Detail))
	}
	if totalRisks == 0 {
		lines = append(lines, "结论：全站核心基础设施、云资源续费、RDS/ESXi 存储与证书均处于健康状态。")
	} else {
		lines = append(lines, fmt.Sprintf("结论：今日共发现 %d 项待处理风险，请登录 LazyOps 仪表盘按优先级处置。", totalRisks))
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"checked_at":        now.Format("2006-01-02 15:04:05"),
			"total_risks":       totalRisks,
			"items":             items,
			"briefing_markdown": strings.Join(lines, "\n"),
		},
	})
}

func radarSeverity(cnt int, dangerThreshold int) string {
	if cnt <= 0 {
		return "ok"
	}
	if cnt >= dangerThreshold {
		return "danger"
	}
	return "warning"
}
