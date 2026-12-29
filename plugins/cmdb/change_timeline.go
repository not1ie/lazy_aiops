package cmdb

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type changeTimelineEvent struct {
	ID        string    `json:"id"`
	Time      time.Time `json:"time"`
	TimeStr   string    `json:"time_str"`
	Category  string    `json:"category"` // release | dns | renewal | host | esxi | database | system
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Operator  string    `json:"operator"`
	Status    string    `json:"status"` // success | failed | info
	Detail    string    `json:"detail"`
}

// GetChangeTimeline 全局运维变更时间线（跨应用发布、DNS 解析、云资源续费、全站写操作审计聚合）
func (h *HostHandler) GetChangeTimeline(c *gin.Context) {
	category := strings.ToLower(strings.TrimSpace(c.Query("category")))
	keyword := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	since := time.Now().AddDate(0, 0, -days)

	var events []changeTimelineEvent

	// 1. 应用发布变更 (cicd_releases)
	if (category == "" || category == "release") && h.db.Migrator().HasTable("cicd_releases") {
		var rows []struct {
			ID          string
			Name        string
			Version     string
			Environment string
			Status      int
			Operator    string
			Notes       string
			UpdatedAt   time.Time
		}
		_ = h.db.Table("cicd_releases").
			Select("id, name, version, environment, status, operator, notes, updated_at").
			Where("deleted_at IS NULL AND updated_at >= ?", since).
			Order("updated_at DESC").Limit(60).Find(&rows).Error
		for _, r := range rows {
			st := "info"
			act := "应用发布"
			switch r.Status {
			case 1:
				st = "success"
				act = "应用发布成功"
			case 2:
				st = "info"
				act = "应用已回滚"
			case 3, 5:
				st = "failed"
				act = "应用发布异常"
			}
			events = append(events, changeTimelineEvent{
				ID:       "rel-" + r.ID,
				Time:     r.UpdatedAt,
				TimeStr:  r.UpdatedAt.Format("2006-01-02 15:04:05"),
				Category: "release",
				Action:   act,
				Target:   fmt.Sprintf("%s (%s / %s)", r.Name, firstNonEmpty(r.Version, "latest"), firstNonEmpty(r.Environment, "prod")),
				Operator: firstNonEmpty(r.Operator, "system"),
				Status:   st,
				Detail:   r.Notes,
			})
		}
	}

	// 2. DNS 解析变更快照 (cloud_dns_snapshots)
	if (category == "" || category == "dns") && h.db.Migrator().HasTable("cloud_dns_snapshots") {
		var rows []struct {
			ID         string
			DomainName string
			Action     string
			RR         string
			RecordType string
			AfterVal   string
			Operator   string
			CreatedAt  time.Time
		}
		_ = h.db.Table("cloud_dns_snapshots").
			Select("id, domain_name, action, rr, record_type, after_val, operator, created_at").
			Where("deleted_at IS NULL AND created_at >= ?", since).
			Order("created_at DESC").Limit(60).Find(&rows).Error
		for _, r := range rows {
			events = append(events, changeTimelineEvent{
				ID:       "dns-" + r.ID,
				Time:     r.CreatedAt,
				TimeStr:  r.CreatedAt.Format("2006-01-02 15:04:05"),
				Category: "dns",
				Action:   "DNS 解析变更 (" + r.Action + ")",
				Target:   fmt.Sprintf("%s.%s [%s]", r.RR, r.DomainName, r.RecordType),
				Operator: firstNonEmpty(r.Operator, "admin"),
				Status:   "success",
				Detail:   "记录值: " + r.AfterVal,
			})
		}
	}

	// 3. 云资源在线续费记录 (cloud_renewal_records)
	if (category == "" || category == "renewal") && h.db.Migrator().HasTable("cloud_renewal_records") {
		var rows []struct {
			ID           string
			ResourceName string
			Category     string
			Period       int
			Amount       float64
			Status       string
			Operator     string
			Message      string
			CreatedAt    time.Time
		}
		_ = h.db.Table("cloud_renewal_records").
			Select("id, resource_name, category, period, amount, status, operator, message, created_at").
			Where("deleted_at IS NULL AND created_at >= ?", since).
			Order("created_at DESC").Limit(60).Find(&rows).Error
		for _, r := range rows {
			st := "success"
			if r.Status != "success" {
				st = "failed"
			}
			events = append(events, changeTimelineEvent{
				ID:       "ren-" + r.ID,
				Time:     r.CreatedAt,
				TimeStr:  r.CreatedAt.Format("2006-01-02 15:04:05"),
				Category: "renewal",
				Action:   fmt.Sprintf("云资源在线续费 (%d个月 / ¥%.2f)", r.Period, r.Amount),
				Target:   fmt.Sprintf("[%s] %s", strings.ToUpper(r.Category), r.ResourceName),
				Operator: firstNonEmpty(r.Operator, "admin"),
				Status:   st,
				Detail:   r.Message,
			})
		}
	}

	// 4. 系统写操作审计日志 (operation_logs: id, username, module, action, target, detail, status, created_at)
	if h.db.Migrator().HasTable("operation_logs") {
		var rows []struct {
			ID        string
			Username  string
			Module    string
			Action    string
			Target    string
			Detail    string
			Status    int
			CreatedAt time.Time
		}
		_ = h.db.Table("operation_logs").
			Select("id, username, module, action, target, detail, status, created_at").
			Where("created_at >= ?", since).
			Order("created_at DESC").Limit(120).Find(&rows).Error
		for _, r := range rows {
			p := strings.ToLower(r.Target)
			if strings.Contains(p, "/login") || strings.Contains(p, "/sre-snapshot") || strings.Contains(p, "/logs") {
				continue
			}
			cat := "system"
			switch {
			case strings.Contains(p, "/esxi/"):
				cat = "esxi"
			case strings.Contains(p, "/databases/"):
				cat = "database"
			case strings.Contains(p, "/hosts/"):
				cat = "host"
			case strings.Contains(p, "/cloud/"):
				cat = "renewal"
			case strings.Contains(p, "/cicd/"):
				cat = "release"
			}
			if category != "" && cat != category {
				continue
			}
			st := "success"
			if r.Status == 0 {
				st = "failed"
			}
			detailLine := strings.Split(strings.TrimSpace(r.Detail), "\n")[0]
			events = append(events, changeTimelineEvent{
				ID:       "op-" + r.ID,
				Time:     r.CreatedAt,
				TimeStr:  r.CreatedAt.Format("2006-01-02 15:04:05"),
				Category: cat,
				Action:   firstNonEmpty(r.Action, r.Module),
				Target:   firstNonEmpty(r.Target, detailLine),
				Operator: firstNonEmpty(r.Username, "admin"),
				Status:   st,
				Detail:   detailLine,
			})
		}
	}

	// 关键词过滤
	if keyword != "" {
		filtered := make([]changeTimelineEvent, 0, len(events))
		for _, ev := range events {
			hay := strings.ToLower(ev.Action + " " + ev.Target + " " + ev.Operator + " " + ev.Detail + " " + ev.Category)
			if strings.Contains(hay, keyword) {
				filtered = append(filtered, ev)
			}
		}
		events = filtered
	}

	sort.Slice(events, func(i, j int) bool {
		return events[i].Time.After(events[j].Time)
	})
	if len(events) > 200 {
		events = events[:200]
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"total": len(events),
			"items": events,
		},
	})
}
