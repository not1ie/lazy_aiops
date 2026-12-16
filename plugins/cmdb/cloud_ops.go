package cmdb

import (
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lazyautoops/lazy-auto-ops/internal/security"
	"github.com/lazyautoops/lazy-auto-ops/plugins/notify"
	"gorm.io/gorm"
)

var (
	specCPUMemRe = regexp.MustCompile(`(\d+)\s*核\s*(\d+(?:\.\d+)?)\s*[Gg]`)
	dailyNotifyMu   sync.Mutex
	lastNotifyDay   string
)

// inferProjectFromText 从实例备注或名称中提取干净的业务/项目名
func inferProjectFromText(remark, name string) string {
	raw := strings.TrimSpace(remark)
	if raw == "" {
		return ""
	}
	// 优先处理显式 "项目: xxx" / "项目：xxx"
	for _, prefix := range []string{"项目：", "项目:", "业务：", "业务:", "所属项目：", "所属项目:"} {
		if idx := strings.Index(raw, prefix); idx >= 0 {
			rest := strings.TrimSpace(raw[idx+len(prefix):])
			raw = rest
			break
		}
	}
	// 按常见分隔符切分取第一段核心项目名
	seps := []string{"|", "｜", " / ", "/", "·", "——", " - ", "—", "（", "(", "，", ",", ";", "；", "\n", "\r"}
	first := raw
	for _, sep := range seps {
		if idx := strings.Index(first, sep); idx > 0 {
			first = strings.TrimSpace(first[:idx])
		}
	}
	first = strings.TrimSpace(first)
	if first == "" {
		return ""
	}
	runes := []rune(first)
	if len(runes) > 28 {
		first = string(runes[:28])
	}
	return first
}

func parseSpecCPUMem(spec string) (string, string) {
	m := specCPUMemRe.FindStringSubmatch(spec)
	if len(m) == 3 {
		return m[1] + "核", m[2] + "G"
	}
	return "", ""
}

// ============================================================
// Feature 3: 项目 / 业务线维度视图
// ============================================================

type cloudProjectSummary struct {
	Project        string   `json:"project"`
	IsUnassigned   bool     `json:"is_unassigned"`
	Total          int      `json:"total"`
	ECS            int      `json:"ecs"`
	RDS            int      `json:"rds"`
	OSS            int      `json:"oss"`
	Domain         int      `json:"domain"`
	Redis          int      `json:"redis"`
	SLB            int      `json:"slb"`
	Other          int      `json:"other"`
	ExpiredCount   int      `json:"expired_count"`
	Expiring7Count int      `json:"expiring_7_count"`
	Expiring30Count int     `json:"expiring_30_count"`
	Accounts       []string `json:"accounts"`
}

// ListCloudProjects 按项目维度聚合全部云资源
func (h *HostHandler) ListCloudProjects(c *gin.Context) {
	var resources []CloudResource
	if err := h.db.Preload("Account").Find(&resources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	type accTracker struct {
		summary *cloudProjectSummary
		accSet  map[string]struct{}
	}
	byProj := map[string]*accTracker{}

	for i := range resources {
		r := &resources[i]
		fillCloudResourceMeta(r)
		proj := strings.TrimSpace(r.Project)
		if proj == "" && strings.TrimSpace(r.Remark) != "" {
			proj = inferProjectFromText(r.Remark, r.Name)
		}
		isUnassigned := false
		if proj == "" {
			proj = "未归类项目"
			isUnassigned = true
		}

		tr, ok := byProj[proj]
		if !ok {
			tr = &accTracker{
				summary: &cloudProjectSummary{
					Project:      proj,
					IsUnassigned: isUnassigned,
				},
				accSet: map[string]struct{}{},
			}
			byProj[proj] = tr
		}
		s := tr.summary
		s.Total++
		switch r.Category {
		case "ecs":
			s.ECS++
		case "rds":
			s.RDS++
		case "oss":
			s.OSS++
		case "domain":
			s.Domain++
		case "redis":
			s.Redis++
		case "slb":
			s.SLB++
		default:
			s.Other++
		}

		if r.RenewStatus != "renewed" && r.RenewStatus != "ignored" {
			switch r.ExpireStatus {
			case "expired":
				s.ExpiredCount++
			case "expiring_7":
				s.Expiring7Count++
				s.Expiring30Count++
			case "expiring_30":
				s.Expiring30Count++
			}
		}

		if r.Account != nil && strings.TrimSpace(r.Account.Name) != "" {
			tr.accSet[r.Account.Name] = struct{}{}
		}
	}

	list := make([]cloudProjectSummary, 0, len(byProj))
	for _, tr := range byProj {
		for accName := range tr.accSet {
			tr.summary.Accounts = append(tr.summary.Accounts, accName)
		}
		sort.Strings(tr.summary.Accounts)
		list = append(list, *tr.summary)
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].IsUnassigned != list[j].IsUnassigned {
			return !list[i].IsUnassigned
		}
		if list[i].Total != list[j].Total {
			return list[i].Total > list[j].Total
		}
		return list[i].Project < list[j].Project
	})

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"items":          list,
			"total_projects": len(list),
			"total_resources": len(resources),
		},
	})
}

// AutoExtractCloudProjects 从已有实例备注自动提取并写回 project 字段
func (h *HostHandler) AutoExtractCloudProjects(c *gin.Context) {
	var req struct {
		Overwrite bool `json:"overwrite"`
	}
	_ = c.ShouldBindJSON(&req)

	var resources []CloudResource
	if err := h.db.Where("remark != ''").Find(&resources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	updated := 0
	projectSet := map[string]struct{}{}
	for _, r := range resources {
		if !req.Overwrite && strings.TrimSpace(r.Project) != "" {
			projectSet[r.Project] = struct{}{}
			continue
		}
		proj := inferProjectFromText(r.Remark, r.Name)
		if proj == "" {
			continue
		}
		if err := h.db.Model(&CloudResource{}).Where("id = ?", r.ID).Update("project", proj).Error; err == nil {
			updated++
			projectSet[proj] = struct{}{}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已从实例备注识别并归类 %d 台云资源到 %d 个项目", updated, len(projectSet)),
		"data": gin.H{
			"updated":        updated,
			"project_count":  len(projectSet),
		},
	})
}

// ============================================================
// Feature 1: 一键纳管云资源 ECS 到 CMDB 主机管理 & 堡垒机资产
// ============================================================

func trimRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max])
}

// AdoptCloudResourcesToHosts 一键纳管选中的云资源（ECS）到主机管理与堡垒机
func (h *HostHandler) AdoptCloudResourcesToHosts(c *gin.Context) {
	var req struct {
		ResourceIDs  []string `json:"resource_ids"`
		CredentialID string   `json:"credential_id"`
		GroupID      string   `json:"group_id"`
		SSHPort      int      `json:"ssh_port"`
		IPPrefer     string   `json:"ip_prefer"` // public | private
		SyncJump     bool     `json:"sync_jump"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if req.SSHPort <= 0 || req.SSHPort > 65535 {
		req.SSHPort = 22
	}
	if req.IPPrefer != "private" {
		req.IPPrefer = "public"
	}

	query := h.db.Preload("Account")
	if len(req.ResourceIDs) > 0 {
		query = query.Where("id IN ?", req.ResourceIDs)
	} else {
		query = query.Where("category = ? OR type = ?", "ecs", "ecs")
	}

	var resources []CloudResource
	if err := query.Find(&resources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(resources) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未找到可纳管的云主机资源"})
		return
	}

	// 验证外部传入的 credential_id / group_id 是否真实存在，防止外键约束报错
	validCredID := strings.TrimSpace(req.CredentialID)
	if validCredID != "" {
		var cnt int64
		h.db.Model(&Credential{}).Where("id = ?", validCredID).Count(&cnt)
		if cnt == 0 {
			validCredID = ""
		}
	}
	validGroupID := strings.TrimSpace(req.GroupID)
	if validGroupID != "" {
		var cnt int64
		h.db.Model(&HostGroup{}).Where("id = ?", validGroupID).Count(&cnt)
		if cnt == 0 {
			validGroupID = ""
		}
	}

	adopted := 0
	updated := 0
	skipped := 0
	jumpSynced := 0
	var errMsgs []string
	var resultHosts []Host

	hasJumpTable := req.SyncJump && h.db.Migrator().HasTable("jump_assets")

	for i := range resources {
		r := &resources[i]
		fillCloudResourceMeta(r)
		if r.Category != "ecs" {
			skipped++
			continue
		}

		ip := ""
		if req.IPPrefer == "private" {
			ip = firstNonEmpty(r.PrivateIP, r.PublicIP, r.IP)
		} else {
			ip = firstNonEmpty(r.PublicIP, r.PrivateIP, r.IP)
		}
		if ip == "" {
			skipped++
			continue
		}

		cpu, mem := parseSpecCPUMem(r.Spec)
		proj := strings.TrimSpace(r.Project)
		if proj == "" {
			proj = inferProjectFromText(r.Remark, r.Name)
		}
		tagParts := []string{}
		if r.Provider != "" {
			tagParts = append(tagParts, "provider:"+r.Provider)
		}
		if r.Region != "" {
			tagParts = append(tagParts, "region:"+r.Region)
		}
		if r.ResourceID != "" {
			tagParts = append(tagParts, "instance:"+r.ResourceID)
		}
		if proj != "" {
			tagParts = append(tagParts, "project:"+proj)
		}
		tags := trimRunes(strings.Join(tagParts, ","), 250)

		desc := strings.TrimSpace(r.Remark)
		if desc == "" && proj != "" {
			desc = proj
		}
		desc = trimRunes(desc, 500)

		// 若用户未手动选分组，按项目名自动归组（保证 group_id 满足外键约束且主机按项目井井有条）
		targetGroupID := validGroupID
		if targetGroupID == "" {
			grpName := trimRunes(proj, 60)
			if grpName == "" {
				grpName = "云主机"
			}
			var grp HostGroup
			if err := h.db.Where("name = ?", grpName).First(&grp).Error; err == gorm.ErrRecordNotFound {
				grp = HostGroup{Name: grpName, Description: "从云资源一键纳管自动创建"}
				if err := h.db.Create(&grp).Error; err == nil {
					targetGroupID = grp.ID
				}
			} else if err == nil {
				targetGroupID = grp.ID
			}
		}

		var existing Host
		err := h.db.Where("ip = ?", ip).First(&existing).Error
		var hostRecord Host
		if err == gorm.ErrRecordNotFound {
			hostRecord = Host{
				Name:         trimRunes(firstNonEmpty(r.Name, r.ResourceID, ip), 120),
				IP:           trimRunes(ip, 60),
				Port:         req.SSHPort,
				OS:           trimRunes(r.OSOrEngine, 60),
				Status:       1,
				StatusReason: "从云资源一键纳管",
				GroupID:      targetGroupID,
				CredentialID: validCredID,
				CPU:          trimRunes(cpu, 60),
				Memory:       trimRunes(mem, 60),
				Tags:         tags,
				Description:  desc,
			}
			// 关键修复：MySQL hosts.group_id / hosts.credential_id 有外键约束，空字符串 '' 会触发 Error 1452，必须 Omit 让数据库存 NULL
			createTx := h.db
			var omitCols []string
			if hostRecord.GroupID == "" {
				omitCols = append(omitCols, "GroupID")
			}
			if hostRecord.CredentialID == "" {
				omitCols = append(omitCols, "CredentialID")
			}
			if len(omitCols) > 0 {
				createTx = createTx.Omit(omitCols...)
			}
			if createErr := createTx.Create(&hostRecord).Error; createErr != nil {
				log.Printf("[CMDB] adopt host create failed (%s/%s): %v", hostRecord.Name, hostRecord.IP, createErr)
				errMsgs = append(errMsgs, fmt.Sprintf("%s(%s): %v", hostRecord.Name, hostRecord.IP, createErr))
				skipped++
				continue
			}
			adopted++
		} else if err == nil {
			updates := map[string]interface{}{
				"name": trimRunes(firstNonEmpty(r.Name, existing.Name), 120),
				"tags": tags,
			}
			if r.OSOrEngine != "" {
				updates["os"] = trimRunes(r.OSOrEngine, 60)
			}
			if cpu != "" {
				updates["cpu"] = trimRunes(cpu, 60)
			}
			if mem != "" {
				updates["memory"] = trimRunes(mem, 60)
			}
			if desc != "" && strings.TrimSpace(existing.Description) == "" {
				updates["description"] = desc
			}
			if targetGroupID != "" && (validGroupID != "" || strings.TrimSpace(existing.GroupID) == "") {
				updates["group_id"] = targetGroupID
			}
			if validCredID != "" {
				updates["credential_id"] = validCredID
			}
			if req.SSHPort > 0 && existing.Port == 0 {
				updates["port"] = req.SSHPort
			}
			if updErr := h.db.Model(&existing).Updates(updates).Error; updErr != nil {
				log.Printf("[CMDB] adopt host update failed (%s/%s): %v", existing.Name, existing.IP, updErr)
				errMsgs = append(errMsgs, fmt.Sprintf("%s(%s): %v", existing.Name, existing.IP, updErr))
				skipped++
				continue
			}
			_ = h.db.First(&hostRecord, "id = ?", existing.ID)
			updated++
		} else {
			errMsgs = append(errMsgs, fmt.Sprintf("%s: %v", r.Name, err))
			skipped++
			continue
		}

		resultHosts = append(resultHosts, hostRecord)

		// 同步写入堡垒机资产表（幂等防重）
		if hasJumpTable && hostRecord.ID != "" {
			var count int64
			h.db.Table("jump_assets").
				Where("deleted_at IS NULL AND ((source = ? AND source_ref = ?) OR (asset_type = ? AND address = ? AND port = ?))",
					"cmdb_host", hostRecord.ID, "host", hostRecord.IP, hostRecord.Port).
				Count(&count)
			now := time.Now()
			if count == 0 {
				row := map[string]interface{}{
					"id":            uuid.New().String(),
					"created_at":    now,
					"updated_at":    now,
					"name":          hostRecord.Name,
					"asset_type":    "host",
					"protocol":      "ssh",
					"address":       hostRecord.IP,
					"port":          hostRecord.Port,
					"credential_id": hostRecord.CredentialID,
					"source":        "cmdb_host",
					"source_ref":    hostRecord.ID,
					"tags":          hostRecord.Tags,
					"description":   hostRecord.Description,
					"enabled":       true,
				}
				if err := h.db.Table("jump_assets").Create(row).Error; err == nil {
					jumpSynced++
				} else {
					log.Printf("[CMDB] adopt jump_assets create failed (%s): %v", hostRecord.IP, err)
				}
			} else {
				_ = h.db.Table("jump_assets").
					Where("deleted_at IS NULL AND ((source = ? AND source_ref = ?) OR (asset_type = ? AND address = ? AND port = ?))",
						"cmdb_host", hostRecord.ID, "host", hostRecord.IP, hostRecord.Port).
					Updates(map[string]interface{}{
						"name":          hostRecord.Name,
						"credential_id": hostRecord.CredentialID,
						"tags":          hostRecord.Tags,
						"description":   hostRecord.Description,
						"updated_at":    now,
					}).Error
				jumpSynced++
			}
		}
	}

	if adopted == 0 && updated == 0 && len(errMsgs) > 0 {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "纳管写入主机表失败: " + errMsgs[0],
			"data": gin.H{
				"adopted": 0,
				"updated": 0,
				"skipped": skipped,
				"errors":  errMsgs,
			},
		})
		return
	}

	msg := fmt.Sprintf("纳管完成：新增主机 %d 台，更新 %d 台", adopted, updated)
	if jumpSynced > 0 {
		msg += fmt.Sprintf("，已同步堡垒机 %d 台", jumpSynced)
	}
	if skipped > 0 {
		msg += fmt.Sprintf("（跳过 %d 项）", skipped)
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data": gin.H{
			"adopted":     adopted,
			"updated":     updated,
			"skipped":     skipped,
			"jump_synced": jumpSynced,
			"errors":      errMsgs,
			"hosts":       resultHosts,
		},
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// ============================================================
// Feature 2: 到期预警雷达汇总、续费闭环标记 & 自动推送通知
// ============================================================

type expiringSummaryData struct {
	TotalResources  int             `json:"total_resources"`
	ExpiredCount    int             `json:"expired_count"`
	Expiring7Count  int             `json:"expiring_7_count"`
	Expiring30Count int             `json:"expiring_30_count"`
	TotalAlertCount int             `json:"total_alert_count"`
	SSLExpiringCount int            `json:"ssl_expiring_count"`
	ByProject       []gin.H         `json:"by_project"`
	UrgentItems     []CloudResource `json:"urgent_items"`
}

func (h *HostHandler) buildExpiringSummary(daysWindow int, limit int) (*expiringSummaryData, error) {
	if daysWindow <= 0 {
		daysWindow = 30
	}
	if limit <= 0 {
		limit = 12
	}

	var resources []CloudResource
	if err := h.db.Preload("Account").Find(&resources).Error; err != nil {
		return nil, err
	}

	data := &expiringSummaryData{
		TotalResources: len(resources),
	}

	var alerts []CloudResource
	projCounts := map[string]int{}

	for i := range resources {
		r := resources[i]
		fillCloudResourceMeta(&r)
		if r.Project == "" && r.Remark != "" {
			r.Project = inferProjectFromText(r.Remark, r.Name)
		}
		if r.RenewStatus == "renewed" || r.RenewStatus == "ignored" {
			continue
		}
		if r.ExpiredAt == nil || r.ExpireDays == nil {
			continue
		}
		days := *r.ExpireDays
		if r.ExpireStatus == "expired" {
			data.ExpiredCount++
		} else if days <= 7 {
			data.Expiring7Count++
			data.Expiring30Count++
		} else if days <= 30 {
			data.Expiring30Count++
		}
		if days <= daysWindow || r.ExpireStatus == "expired" {
			alerts = append(alerts, r)
			p := r.Project
			if p == "" {
				p = "未归类项目"
			}
			projCounts[p]++
		}
	}

	sort.Slice(alerts, func(i, j int) bool {
		if alerts[i].ExpiredAt == nil {
			return false
		}
		if alerts[j].ExpiredAt == nil {
			return true
		}
		return alerts[i].ExpiredAt.Before(*alerts[j].ExpiredAt)
	})

	data.TotalAlertCount = len(alerts)
	if len(alerts) > limit {
		data.UrgentItems = alerts[:limit]
	} else {
		data.UrgentItems = alerts
	}

	type kv struct {
		K string
		V int
	}
	var pairs []kv
	for k, v := range projCounts {
		pairs = append(pairs, kv{K: k, V: v})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].V > pairs[j].V })
	for _, p := range pairs {
		data.ByProject = append(data.ByProject, gin.H{"project": p.K, "count": p.V})
	}

	// 检查 SSL 证书表（若存在）
	if h.db.Migrator().HasTable("domains") {
		var sslCnt int64
		h.db.Table("domains").
			Where("deleted_at IS NULL AND cert_expire_at IS NOT NULL AND cert_expire_at <= ?", time.Now().AddDate(0, 0, daysWindow)).
			Count(&sslCnt)
		data.SSLExpiringCount = int(sslCnt)
	}

	return data, nil
}

// GetCloudExpiringSummary 仪表盘与云资源页通用的临期预警雷达汇总
func (h *HostHandler) GetCloudExpiringSummary(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	data, err := h.buildExpiringSummary(days, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": data})
}

// UpdateCloudResourceRenewStatus 标记云资源续费/忽略状态，形成闭环
func (h *HostHandler) UpdateCloudResourceRenewStatus(c *gin.Context) {
	id := c.Param("id")
	var resource CloudResource
	if err := h.db.First(&resource, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云资源不存在"})
		return
	}
	var req struct {
		RenewStatus string `json:"renew_status"` // "", "renewed", "ignored"
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	st := strings.TrimSpace(strings.ToLower(req.RenewStatus))
	if st != "" && st != "renewed" && st != "ignored" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "renew_status 仅支持空值、renewed 或 ignored"})
		return
	}
	if err := h.db.Model(&resource).Update("renew_status", st).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	resource.RenewStatus = st
	fillCloudResourceMeta(&resource)
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": resource, "message": "续费状态已更新"})
}

func formatExpiringMarkdown(summary *expiringSummaryData, days int) (string, string) {
	title := fmt.Sprintf("【LazyOps 资产到期预警】共 %d 项资源将在 %d 天内到期（7天内高危 %d 项）",
		summary.TotalAlertCount, days, summary.ExpiredCount+summary.Expiring7Count)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("### ⚠️ 云资产到期风险汇总（%s）\n\n", time.Now().Format("2006-01-02 15:04")))
	sb.WriteString(fmt.Sprintf("- **已过期**: %d 项 | **7天内高危**: %d 项 | **30天内临期**: %d 项\n",
		summary.ExpiredCount, summary.Expiring7Count, summary.Expiring30Count))
	if summary.SSLExpiringCount > 0 {
		sb.WriteString(fmt.Sprintf("- **SSL 证书临期**: %d 个\n", summary.SSLExpiringCount))
	}
	sb.WriteString("\n#### 📋 按项目分组明细\n")

	grouped := map[string][]CloudResource{}
	var order []string
	for _, item := range summary.UrgentItems {
		proj := strings.TrimSpace(item.Project)
		if proj == "" {
			proj = "未归类项目"
		}
		if _, ok := grouped[proj]; !ok {
			order = append(order, proj)
		}
		grouped[proj] = append(grouped[proj], item)
	}
	for _, proj := range order {
		sb.WriteString(fmt.Sprintf("\n**【%s】**\n", proj))
		for _, item := range grouped[proj] {
			expDate := "-"
			if item.ExpiredAt != nil {
				expDate = item.ExpiredAt.Format("2006-01-02")
			}
			daysLabel := "临期"
			if item.ExpireDays != nil {
				if *item.ExpireDays < 0 {
					daysLabel = fmt.Sprintf("已过期 %d 天", -*item.ExpireDays)
				} else if *item.ExpireDays == 0 {
					daysLabel = "今日到期"
				} else {
					daysLabel = fmt.Sprintf("剩余 %d 天", *item.ExpireDays)
				}
			}
			accName := ""
			if item.Account != nil {
				accName = item.Account.Name
			}
			sb.WriteString(fmt.Sprintf("- `[%s]` **%s** (`%s`) | 到期 `%s` (**%s**) | 账号: %s\n",
				strings.ToUpper(item.Category), item.Name, firstNonEmpty(item.PublicIP, item.Endpoint, item.ResourceID), expDate, daysLabel, accName))
		}
	}
	sb.WriteString("\n> 请及时登录云控制台续费，或在 LazyOps 云资源详情中标记「已续费 / 忽略下线」。")
	return title, sb.String()
}

// sendCloudExpiringDigest 向已启用的通知渠道推送到期预警
func (h *HostHandler) sendCloudExpiringDigest(days int, channelIDs []string, dryRun bool) (gin.H, error) {
	summary, err := h.buildExpiringSummary(days, 100)
	if err != nil {
		return nil, err
	}
	title, md := formatExpiringMarkdown(summary, days)

	var channels []notify.NotifyChannel
	if h.db.Migrator().HasTable("notify_channels") {
		q := h.db.Where("enabled = ?", true)
		if len(channelIDs) > 0 {
			q = q.Where("id IN ?", channelIDs)
		}
		_ = q.Find(&channels).Error
	}

	sent := []string{}
	failed := []string{}
	if !dryRun && summary.TotalAlertCount > 0 && len(channels) > 0 {
		sender := notify.NewSender()
		for i := range channels {
			ch := &channels[i]
			if err := sender.Send(ch, title, md, ""); err != nil {
				failed = append(failed, fmt.Sprintf("%s(%v)", ch.Name, err))
			} else {
				sent = append(sent, ch.Name)
			}
		}
	}

	return gin.H{
		"title":            title,
		"preview_markdown": md,
		"alert_count":      summary.TotalAlertCount,
		"channels_found":   len(channels),
		"sent_channels":    sent,
		"failed_channels":  failed,
		"dry_run":          dryRun,
	}, nil
}

// NotifyCloudExpiringResources 手动触发或预览到期预警推送（钉钉/飞书/企微/Webhook）
func (h *HostHandler) NotifyCloudExpiringResources(c *gin.Context) {
	var req struct {
		Days       int      `json:"days"`
		ChannelIDs []string `json:"channel_ids"`
		DryRun     bool     `json:"dry_run"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Days <= 0 {
		req.Days = 30
	}

	res, err := h.sendCloudExpiringDigest(req.Days, req.ChannelIDs, req.DryRun)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	sentList, _ := res["sent_channels"].([]string)
	channelsFound, _ := res["channels_found"].(int)
	alertCount, _ := res["alert_count"].(int)
	msg := ""
	switch {
	case req.DryRun:
		msg = fmt.Sprintf("已生成 %d 项到期资源预警文案，可直接复制或推送", alertCount)
	case alertCount == 0:
		msg = "当前无临期或过期资源，无需推送"
	case channelsFound == 0:
		msg = "尚未在「通知渠道」配置启用的钉钉/飞书/企微渠道，已生成续费预警文案供复制"
	default:
		msg = fmt.Sprintf("已向 %d 个通知渠道推送 %d 项到期预警", len(sentList), alertCount)
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg, "data": res})
}

// checkDailyExpiringNotification 后台每日 09:30 自动巡检并推送到期提醒（每天仅发一次）
func (h *HostHandler) checkDailyExpiringNotification() {
	now := time.Now()
	if now.Hour() < 9 || (now.Hour() == 9 && now.Minute() < 30) {
		return
	}
	today := now.Format("2006-01-02")
	dailyNotifyMu.Lock()
	if lastNotifyDay == today {
		dailyNotifyMu.Unlock()
		return
	}
	lastNotifyDay = today
	dailyNotifyMu.Unlock()

	res, err := h.sendCloudExpiringDigest(30, nil, false)
	if err != nil {
		log.Printf("[CMDB] daily expiring digest failed: %v", err)
		return
	}
	if sent, ok := res["sent_channels"].([]string); ok && len(sent) > 0 {
		log.Printf("[CMDB] daily expiring digest sent to %v (alerts=%v)", sent, res["alert_count"])
	}
}

// ============================================================
// Feature 4: 云资源生命周期轻量动作（阿里云 ECS 受控重启）
// ============================================================

func (h *HostHandler) resolveCloudCredentials(account *CloudAccount) (string, string) {
	if account == nil {
		return "", ""
	}
	ak := strings.TrimSpace(account.AccessKey)
	sk := strings.TrimSpace(account.SecretKey)
	if ak != "" {
		if plain, err := security.Decrypt(h.secretKey, "cmdb.cloud.access_key", ak); err == nil {
			ak = strings.TrimSpace(plain)
		}
	}
	if sk != "" {
		if plain, err := security.Decrypt(h.secretKey, "cmdb.cloud.secret_key", sk); err == nil {
			sk = strings.TrimSpace(plain)
		}
	}
	return ak, sk
}

// RebootCloudResource 受控重启云主机实例（需二次输入实例名称确认）
func (h *HostHandler) RebootCloudResource(c *gin.Context) {
	id := c.Param("id")
	var resource CloudResource
	if err := h.db.Preload("Account").First(&resource, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云资源不存在"})
		return
	}
	fillCloudResourceMeta(&resource)
	if resource.Category != "ecs" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "目前仅支持对 ECS 云服务器执行远程重启"})
		return
	}

	var req struct {
		ConfirmName string `json:"confirm_name"`
		ForceStop   bool   `json:"force_stop"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if strings.TrimSpace(req.ConfirmName) != strings.TrimSpace(resource.Name) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "确认实例名称不匹配，已拦截重启操作"})
		return
	}

	if resource.Account == nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未关联有效云账号"})
		return
	}
	if strings.ToLower(resource.Account.Provider) != "aliyun" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前实例云厂商暂不支持远程重启 API"})
		return
	}

	ak, sk := h.resolveCloudCredentials(resource.Account)
	if ak == "" || sk == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "云账号 AK/SK 凭证缺失"})
		return
	}

	region := firstNonEmpty(resource.Region, resource.Account.Region, "cn-hangzhou")
	endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", region)
	force := "false"
	if req.ForceStop {
		force = "true"
	}
	_, _, err := callAliyunRPC(endpoint, "2014-05-26", "RebootInstance", ak, sk, map[string]string{
		"InstanceId": resource.ResourceID,
		"ForceStop":  force,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "阿里云重启指令执行失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已向阿里云发送重启指令：%s (%s)", resource.Name, resource.ResourceID),
	})
}
