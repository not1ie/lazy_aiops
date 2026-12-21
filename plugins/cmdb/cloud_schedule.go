package cmdb

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/plugins/notify"
)

var cloudScheduleRunMu sync.Mutex

func (h *HostHandler) getOrInitCloudInspectionSchedule() (*CloudInspectionSchedule, error) {
	var cfg CloudInspectionSchedule
	err := h.db.Order("created_at ASC").First(&cfg).Error
	if err == nil {
		return &cfg, nil
	}
	cfg = CloudInspectionSchedule{
		Enabled:          true,
		DailyTime:        "09:00",
		ExpiryWarnDays:   30,
		RunwayWarnMonths: 2.0,
		LowBalanceAmount: 5000,
		IncludeBilling:   true,
	}
	if createErr := h.db.Create(&cfg).Error; createErr != nil {
		return nil, createErr
	}
	return &cfg, nil
}

// GetCloudInspectionSchedule 获取云资源每日自动巡检与推送配置
func (h *HostHandler) GetCloudInspectionSchedule(c *gin.Context) {
	cfg, err := h.getOrInitCloudInspectionSchedule()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	var enabledChannels int64
	if h.db.Migrator().HasTable("notify_channels") {
		h.db.Model(&notify.NotifyChannel{}).Where("enabled = ?", true).Count(&enabledChannels)
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"schedule":         cfg,
			"enabled_channels": enabledChannels,
		},
	})
}

// UpdateCloudInspectionSchedule 更新云资源每日自动巡检配置
func (h *HostHandler) UpdateCloudInspectionSchedule(c *gin.Context) {
	cfg, err := h.getOrInitCloudInspectionSchedule()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	var req struct {
		Enabled          *bool    `json:"enabled"`
		DailyTime        string   `json:"daily_time"`
		ExpiryWarnDays   *int     `json:"expiry_warn_days"`
		RunwayWarnMonths *float64 `json:"runway_warn_months"`
		LowBalanceAmount *float64 `json:"low_balance_amount"`
		IncludeBilling   *bool    `json:"include_billing"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if strings.TrimSpace(req.DailyTime) != "" {
		if _, parseErr := time.Parse("15:04", strings.TrimSpace(req.DailyTime)); parseErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "每日巡检时间格式须为 HH:MM（如 09:00）"})
			return
		}
		cfg.DailyTime = strings.TrimSpace(req.DailyTime)
	}
	if req.ExpiryWarnDays != nil && *req.ExpiryWarnDays >= 1 && *req.ExpiryWarnDays <= 365 {
		cfg.ExpiryWarnDays = *req.ExpiryWarnDays
	}
	if req.RunwayWarnMonths != nil && *req.RunwayWarnMonths >= 0.5 && *req.RunwayWarnMonths <= 24 {
		cfg.RunwayWarnMonths = *req.RunwayWarnMonths
	}
	if req.LowBalanceAmount != nil && *req.LowBalanceAmount >= 0 {
		cfg.LowBalanceAmount = *req.LowBalanceAmount
	}
	if req.IncludeBilling != nil {
		cfg.IncludeBilling = *req.IncludeBilling
	}

	if err := h.db.Save(cfg).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "巡检计划已保存", "data": cfg})
}

type lowBalanceNotice struct {
	AccountName  string
	Balance      float64
	RunwayMonths float64
	Reason       string
}

func (h *HostHandler) executeCloudDailyInspection(cfg *CloudInspectionSchedule, dryRun bool) (gin.H, error) {
	days := cfg.ExpiryWarnDays
	if days <= 0 {
		days = 30
	}
	summary, err := h.buildExpiringSummary(days, 100)
	if err != nil {
		return nil, err
	}

	// 检查云账号余额与可用月数预警（可选）
	var lowBalances []lowBalanceNotice
	totalBalance := 0.0
	if cfg.IncludeBilling {
		var accounts []CloudAccount
		_ = h.db.Where("status = 1").Find(&accounts).Error
		now := time.Now()
		prevCycle := now.AddDate(0, -1, 0).Format("2006-01")
		for i := range accounts {
			acc := accounts[i]
			if strings.ToLower(acc.Provider) != "aliyun" {
				continue
			}
			ak, sk := acc.AccessKey, acc.SecretKey
			if dec, decErr := DecryptCredentialField(h.secretKey, "secret_key", acc.SecretKey); decErr == nil && dec != "" {
				sk = dec
			}
			if ak == "" || sk == "" {
				continue
			}
			bal, _, _, _, balErr := queryAliyunBSSBalance(ak, sk)
			if balErr != nil {
				continue
			}
			totalBalance += bal
			prevSpend, _, _ := queryAliyunBSSMonthBill(ak, sk, prevCycle)
			runway := 0.0
			if prevSpend > 0 {
				runway = math.Round((bal/prevSpend)*10) / 10
			}
			reasons := []string{}
			if cfg.LowBalanceAmount > 0 && bal < cfg.LowBalanceAmount {
				reasons = append(reasons, fmt.Sprintf("余额低于 ¥%.0f", cfg.LowBalanceAmount))
			}
			if prevSpend > 0 && cfg.RunwayWarnMonths > 0 && runway < cfg.RunwayWarnMonths {
				reasons = append(reasons, fmt.Sprintf("预计可用仅 %.1f 个月", runway))
			}
			if len(reasons) > 0 {
				lowBalances = append(lowBalances, lowBalanceNotice{
					AccountName:  acc.Name,
					Balance:      math.Round(bal*100) / 100,
					RunwayMonths: runway,
					Reason:       strings.Join(reasons, " / "),
				})
			}
		}
	}

	// 组装无 emoji 的专业巡检 Markdown 报告
	title := fmt.Sprintf("[LazyOps] 云资产与账单每日巡检报告（临期 %d 项 / 余额预警 %d 账号）", summary.TotalAlertCount, len(lowBalances))
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("### %s\n\n", title))
	sb.WriteString(fmt.Sprintf("- 巡检时间: `%s`\n", time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("- 到期概览（未来 %d 天）: 已过期 **%d** | 7天内高危 **%d** | 30天内临期 **%d** | SSL临期 **%d**\n",
		days, summary.ExpiredCount, summary.Expiring7Count, summary.Expiring30Count, summary.SSLExpiringCount))
	if cfg.IncludeBilling {
		sb.WriteString(fmt.Sprintf("- 云账号总可用余额: **¥%.2f** | 余额预警账号数: **%d**\n", totalBalance, len(lowBalances)))
	}

	if len(lowBalances) > 0 {
		sb.WriteString("\n#### 云账号余额预警\n")
		for _, lb := range lowBalances {
			sb.WriteString(fmt.Sprintf("- **%s**: 可用余额 `¥%.2f`（%s）\n", lb.AccountName, lb.Balance, lb.Reason))
		}
	}

	if len(summary.UrgentItems) > 0 {
		sb.WriteString("\n#### 临期 / 已过期资产清单\n")
		limit := len(summary.UrgentItems)
		if limit > 20 {
			limit = 20
		}
		for i := 0; i < limit; i++ {
			item := summary.UrgentItems[i]
			expDate := "-"
			if item.ExpiredAt != nil {
				expDate = item.ExpiredAt.Format("2006-01-02")
			}
			daysLabel := "-"
			if item.ExpireDays != nil {
				if *item.ExpireDays < 0 {
					daysLabel = fmt.Sprintf("已过期 %d 天", -*item.ExpireDays)
				} else if *item.ExpireDays == 0 {
					daysLabel = "今日到期"
				} else {
					daysLabel = fmt.Sprintf("剩余 %d 天", *item.ExpireDays)
				}
			}
			sb.WriteString(fmt.Sprintf("- `[%s]` **%s** (`%s`) | 到期 `%s` (**%s**)\n",
				strings.ToUpper(firstNonEmpty(item.Category, item.Type, "CLOUD")),
				item.Name,
				firstNonEmpty(item.PublicIP, item.Endpoint, item.ResourceID),
				expDate,
				daysLabel,
			))
		}
	} else {
		sb.WriteString("\n当前无临期或已过期云资源。\n")
	}

	md := sb.String()

	var channels []notify.NotifyChannel
	if h.db.Migrator().HasTable("notify_channels") {
		_ = h.db.Where("enabled = ?", true).Find(&channels).Error
	}

	sent := []string{}
	failed := []string{}
	totalAlerts := summary.TotalAlertCount + len(lowBalances)
	if !dryRun && totalAlerts > 0 && len(channels) > 0 {
		sender := notify.NewSender()
		for i := range channels {
			ch := &channels[i]
			if sendErr := sender.Send(ch, title, md, ""); sendErr != nil {
				failed = append(failed, fmt.Sprintf("%s(%v)", ch.Name, sendErr))
			} else {
				sent = append(sent, ch.Name)
			}
		}
	}

	if !dryRun {
		now := time.Now()
		cfg.LastRunAt = &now
		cfg.LastRunDate = now.Format("2006-01-02")
		switch {
		case totalAlerts == 0:
			cfg.LastStatus = "skipped"
			cfg.LastSummary = "巡检通过，无临期资产或低余额账号"
		case len(channels) == 0:
			cfg.LastStatus = "skipped"
			cfg.LastSummary = fmt.Sprintf("发现 %d 项风险，但未配置已启用通知渠道", totalAlerts)
		case len(sent) > 0:
			cfg.LastStatus = "success"
			cfg.LastSummary = fmt.Sprintf("已推送至 %d 个渠道（临期 %d 项，低余额 %d 账号）", len(sent), summary.TotalAlertCount, len(lowBalances))
		default:
			cfg.LastStatus = "failed"
			cfg.LastSummary = fmt.Sprintf("推送失败: %s", strings.Join(failed, "; "))
		}
		_ = h.db.Save(cfg).Error
	}

	return gin.H{
		"title":             title,
		"preview_markdown":  md,
		"alert_count":       summary.TotalAlertCount,
		"low_balance_count": len(lowBalances),
		"channels_found":    len(channels),
		"sent_channels":     sent,
		"failed_channels":   failed,
		"dry_run":           dryRun,
		"schedule":          cfg,
	}, nil
}

// RunCloudInspectionScheduleNow 手动执行一次巡检（支持 dry_run 预览）
func (h *HostHandler) RunCloudInspectionScheduleNow(c *gin.Context) {
	cfg, err := h.getOrInitCloudInspectionSchedule()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	var req struct {
		DryRun bool `json:"dry_run"`
	}
	_ = c.ShouldBindJSON(&req)

	res, err := h.executeCloudDailyInspection(cfg, req.DryRun)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	msg := "巡检报告已生成"
	if !req.DryRun {
		if cfg.LastSummary != "" {
			msg = cfg.LastSummary
		}
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg, "data": res})
}

// RunScheduledCloudInspectionIfDue 后台定时检查是否到达每日巡检时间并推送
func (h *HostHandler) RunScheduledCloudInspectionIfDue() {
	cloudScheduleRunMu.Lock()
	defer cloudScheduleRunMu.Unlock()

	cfg, err := h.getOrInitCloudInspectionSchedule()
	if err != nil || !cfg.Enabled {
		return
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	if cfg.LastRunDate == today {
		return
	}
	targetHM := strings.TrimSpace(cfg.DailyTime)
	if targetHM == "" {
		targetHM = "09:00"
	}
	if now.Format("15:04") < targetHM {
		return
	}
	if _, err := h.executeCloudDailyInspection(cfg, false); err != nil {
		log.Printf("[CMDB] scheduled cloud daily inspection failed: %v", err)
	} else {
		log.Printf("[CMDB] scheduled cloud daily inspection finished: %s (%s)", cfg.LastStatus, cfg.LastSummary)
	}
}

// recordCloudDNSSnapshot 保存 DNS 解析修改/删除前快照
func (h *HostHandler) recordCloudDNSSnapshot(accountID, resourceID, domainName, recordID, rr, recType, value string, ttl int, action, operator string) {
	if h.db == nil || strings.TrimSpace(domainName) == "" || strings.TrimSpace(recordID) == "" {
		return
	}
	if ttl <= 0 {
		ttl = 600
	}
	snap := CloudDNSSnapshot{
		AccountID:  accountID,
		ResourceID: resourceID,
		DomainName: domainName,
		RecordID:   recordID,
		RR:         rr,
		Type:       recType,
		Value:      value,
		TTL:        ttl,
		Action:     action,
		Operator:   firstNonEmpty(operator, "system"),
	}
	_ = h.db.Create(&snap).Error
}

// ListCloudDNSSnapshots 查询某域名的 DNS 变更快照
func (h *HostHandler) ListCloudDNSSnapshots(c *gin.Context) {
	domain := strings.TrimSpace(c.Query("domain"))
	resourceID := strings.TrimSpace(c.Query("resource_id"))
	q := h.db.Model(&CloudDNSSnapshot{}).Order("created_at DESC").Limit(50)
	if domain != "" {
		q = q.Where("domain_name = ?", domain)
	}
	if resourceID != "" {
		q = q.Where("resource_id = ?", resourceID)
	}
	var items []CloudDNSSnapshot
	if err := q.Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": items})
}

// RollbackCloudDNSSnapshot 一键回滚云解析 DNS 记录至指定历史快照
func (h *HostHandler) RollbackCloudDNSSnapshot(c *gin.Context) {
	id := c.Param("id")
	var snap CloudDNSSnapshot
	if err := h.db.First(&snap, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "DNS 快照不存在"})
		return
	}
	var acc CloudAccount
	if err := h.db.First(&acc, "id = ?", snap.AccountID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "关联云账号不存在"})
		return
	}
	ak, sk := acc.AccessKey, acc.SecretKey
	if dec, decErr := DecryptCredentialField(h.secretKey, "secret_key", acc.SecretKey); decErr == nil && dec != "" {
		sk = dec
	}
	if strings.ToLower(acc.Provider) != "aliyun" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前仅支持阿里云 DNS 回滚"})
		return
	}

	ttl := snap.TTL
	if ttl <= 0 {
		ttl = 600
	}
	var apiAction string
	var params map[string]string
	if snap.Action == "before_delete" {
		apiAction = "AddDomainRecord"
		params = map[string]string{
			"DomainName": snap.DomainName,
			"RR":         snap.RR,
			"Type":       snap.Type,
			"Value":      snap.Value,
			"TTL":        strconv.Itoa(ttl),
		}
	} else {
		apiAction = "UpdateDomainRecord"
		params = map[string]string{
			"RecordId": snap.RecordID,
			"RR":       snap.RR,
			"Type":     snap.Type,
			"Value":    snap.Value,
			"TTL":      strconv.Itoa(ttl),
		}
	}
	body, _, err := callAliyunRPC("alidns.aliyuncs.com", "2015-01-09", apiAction, ak, sk, params)
	if err != nil {
		// 如果 UpdateDomainRecord 因记录已被删除而失败，则自动降级为重新添加
		if apiAction == "UpdateDomainRecord" && (strings.Contains(err.Error(), "DomainRecordNotBelongToUser") || strings.Contains(err.Error(), "NotExist")) {
			body, _, err = callAliyunRPC("alidns.aliyuncs.com", "2015-01-09", "AddDomainRecord", ak, sk, map[string]string{
				"DomainName": snap.DomainName,
				"RR":         snap.RR,
				"Type":       snap.Type,
				"Value":      snap.Value,
				"TTL":        strconv.Itoa(ttl),
			})
		}
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "回滚 DNS 记录失败: " + err.Error()})
			return
		}
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(body, &resp)
	snap.RolledBack = true
	_ = h.db.Save(&snap).Error

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已将 %s.%s (%s) 回滚至 %s", snap.RR, snap.DomainName, snap.Type, snap.Value),
		"data":    snap,
	})
}
