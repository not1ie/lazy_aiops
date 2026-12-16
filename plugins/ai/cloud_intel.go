package ai

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/lazyautoops/lazy-auto-ops/plugins/cmdb"
)

func computeExpireDays(exp *time.Time) *int {
	if exp == nil || exp.IsZero() || exp.Year() >= 2090 || exp.Year() < 1980 {
		return nil
	}
	diffHours := exp.Sub(time.Now()).Hours()
	var days int
	if diffHours < 0 {
		days = int(diffHours/24) - 1
		if diffHours > -24 {
			days = -1
		}
	} else {
		days = int(diffHours / 24)
	}
	return &days
}

func resourceProjectName(r cmdb.CloudResource) string {
	if p := strings.TrimSpace(r.Project); p != "" {
		return p
	}
	if rm := strings.TrimSpace(r.Remark); rm != "" {
		for _, sep := range []string{"|", "｜", "/", "·", " - ", "（", "(", "，", ","} {
			if idx := strings.Index(rm, sep); idx > 0 {
				return strings.TrimSpace(rm[:idx])
			}
		}
		runes := []rune(rm)
		if len(runes) > 18 {
			return string(runes[:18])
		}
		return rm
	}
	return "未归类项目"
}

func (s *AIService) toolGetCloudExpiringReport(args map[string]string) (string, error) {
	days := parseLimitArg(args["days"], 30)
	if days <= 0 || days > 365 {
		days = 30
	}
	var resources []cmdb.CloudResource
	if err := s.db.Preload("Account").Order("expired_at ASC").Find(&resources).Error; err != nil {
		return "", err
	}
	now := time.Now()
	cutoff := now.AddDate(0, 0, days)
	var expiring []cmdb.CloudResource
	for _, r := range resources {
		if r.RenewStatus == "renewed" || r.RenewStatus == "ignored" {
			continue
		}
		if r.ExpiredAt != nil && !r.ExpiredAt.IsZero() && r.ExpiredAt.Year() < 2090 && !r.ExpiredAt.After(cutoff) {
			expiring = append(expiring, r)
		}
	}
	if len(expiring) == 0 {
		return fmt.Sprintf("当前未来 %d 天内无即将到期或已过期的云资源。", days), nil
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("共发现 %d 项资源将在 %d 天内到期（或已过期）：\n", len(expiring), days))
	for i, r := range expiring {
		if i >= 40 {
			sb.WriteString(fmt.Sprintf("...（其余 %d 项略）\n", len(expiring)-40))
			break
		}
		d := computeExpireDays(r.ExpiredAt)
		dayTxt := "-"
		if d != nil {
			if *d < 0 {
				dayTxt = fmt.Sprintf("已过期%d天", -*d)
			} else {
				dayTxt = fmt.Sprintf("剩余%d天", *d)
			}
		}
		acc := ""
		if r.Account != nil {
			acc = r.Account.Name
		}
		sb.WriteString(fmt.Sprintf("- [%s] %s (%s) | 项目:%s | 规格:%s | 到期:%s(%s) | 账号:%s\n",
			strings.ToUpper(r.Category), r.Name, r.ResourceID, resourceProjectName(r), r.Spec,
			r.ExpiredAt.Format("2006-01-02"), dayTxt, acc))
	}
	return sb.String(), nil
}

func (s *AIService) toolGetCloudProjectSummary(_ map[string]string) (string, error) {
	var resources []cmdb.CloudResource
	if err := s.db.Find(&resources).Error; err != nil {
		return "", err
	}
	type stat struct {
		total, ecs, rds, slb, oss, redis, domain, expiring int
	}
	m := map[string]*stat{}
	now := time.Now()
	for _, r := range resources {
		p := resourceProjectName(r)
		st, ok := m[p]
		if !ok {
			st = &stat{}
			m[p] = st
		}
		st.total++
		switch strings.ToLower(r.Category) {
		case "ecs":
			st.ecs++
		case "rds":
			st.rds++
		case "slb":
			st.slb++
		case "oss":
			st.oss++
		case "redis":
			st.redis++
		case "domain":
			st.domain++
		}
		if r.ExpiredAt != nil && !r.ExpiredAt.After(now.AddDate(0, 0, 30)) && r.RenewStatus != "renewed" && r.RenewStatus != "ignored" {
			st.expiring++
		}
	}
	type row struct {
		name string
		st   *stat
	}
	rows := make([]row, 0, len(m))
	for k, v := range m {
		rows = append(rows, row{name: k, st: v})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].st.total > rows[j].st.total })

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("云资源总数 %d 项，按项目分布（共 %d 个项目）：\n", len(resources), len(rows)))
	for _, item := range rows {
		st := item.st
		sb.WriteString(fmt.Sprintf("- %s: 总计 %d（ECS:%d, RDS:%d, SLB:%d, OSS:%d, Redis:%d, 域名:%d，30天内临期:%d）\n",
			item.name, st.total, st.ecs, st.rds, st.slb, st.oss, st.redis, st.domain, st.expiring))
	}
	return sb.String(), nil
}

func (s *AIService) toolSearchCloudResources(args map[string]string) (string, error) {
	q := strings.TrimSpace(args["query"])
	cat := strings.ToLower(strings.TrimSpace(args["category"]))
	limit := parseLimitArg(args["limit"], 25)

	dbq := s.db.Preload("Account")
	if cat != "" && cat != "all" {
		dbq = dbq.Where("category = ? OR type = ?", cat, cat)
	}
	if q != "" {
		like := "%" + q + "%"
		dbq = dbq.Where("name LIKE ? OR resource_id LIKE ? OR public_ip LIKE ? OR private_ip LIKE ? OR endpoint LIKE ? OR os_or_engine LIKE ? OR spec LIKE ? OR project LIKE ? OR remark LIKE ?",
			like, like, like, like, like, like, like, like, like)
	}
	var list []cmdb.CloudResource
	if err := dbq.Order("expired_at ASC").Limit(limit).Find(&list).Error; err != nil {
		return "", err
	}
	if len(list) == 0 {
		return fmt.Sprintf("未查询到匹配的云资源（query=%q, category=%q）。", q, cat), nil
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("共匹配到 %d 条云资源：\n", len(list)))
	for _, r := range list {
		addr := r.PublicIP
		if addr == "" {
			addr = r.Endpoint
		}
		if addr == "" {
			addr = r.PrivateIP
		}
		exp := "长期/按量"
		if r.ExpiredAt != nil && r.ExpiredAt.Year() < 2090 {
			exp = r.ExpiredAt.Format("2006-01-02")
		}
		sb.WriteString(fmt.Sprintf("- [%s] %s | ID:%s | 地址:%s | 规格/系统:%s %s | 项目:%s | 到期:%s\n",
			strings.ToUpper(r.Category), r.Name, r.ResourceID, addr, r.Spec, r.OSOrEngine, resourceProjectName(r), exp))
	}
	return sb.String(), nil
}

// buildLiveCloudAssetPromptSnapshot 为 LLM 自动注入真实云资产摘要，避免幻觉
func (s *AIService) buildLiveCloudAssetPromptSnapshot(message string) string {
	lower := strings.ToLower(message)
	keywords := []string{"到期", "续费", "临期", "过期", "云资源", "云资产", "ecs", "rds", "oss", "slb", "redis", "域名", "centos", "老旧", "项目", "微信", "爱诗家", "关林", "账号", "阿里云", "财务", "主机", "盘点"}
	matched := false
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			matched = true
			break
		}
	}
	if !matched {
		return ""
	}
	var parts []string
	if summary, err := s.toolGetCloudProjectSummary(nil); err == nil && summary != "" {
		parts = append(parts, "【实时 CMDB 云资源项目总览】\n"+summary)
	}
	if exp, err := s.toolGetCloudExpiringReport(map[string]string{"days": "30"}); err == nil && exp != "" {
		parts = append(parts, "【实时 30 天内到期预警清单】\n"+exp)
	}
	if strings.Contains(lower, "centos") || strings.Contains(lower, "老旧") || strings.Contains(lower, "mysql 5.6") {
		if res, err := s.toolSearchCloudResources(map[string]string{"query": "CentOS 6", "limit": "50"}); err == nil && res != "" {
			parts = append(parts, "【CentOS 6 老旧系统实例明细】\n"+res)
		}
	}
	return strings.Join(parts, "\n")
}

// tryLocalAssetIntelligenceReply 当外部 LLM 未配置或调用失败时，基于真实 MySQL 资产库直接给出高质量运维副驾答复
func (s *AIService) tryLocalAssetIntelligenceReply(message string) (string, []AIToolTrace, bool) {
	lower := strings.ToLower(strings.TrimSpace(message))
	var resources []cmdb.CloudResource
	if err := s.db.Preload("Account").Order("expired_at ASC").Find(&resources).Error; err != nil || len(resources) == 0 {
		return "", nil, false
	}

	now := time.Now()

	// 场景 1：临期续费 / 财务续费邮件清单
	if strings.Contains(lower, "到期") || strings.Contains(lower, "续费") || strings.Contains(lower, "临期") || strings.Contains(lower, "过期") || strings.Contains(lower, "财务") {
		days := 30
		if strings.Contains(lower, "7天") || strings.Contains(lower, "下周") || strings.Contains(lower, "本周") {
			days = 14
		}
		cutoff := now.AddDate(0, 0, days)
		var list []cmdb.CloudResource
		for _, r := range resources {
			if r.RenewStatus == "renewed" || r.RenewStatus == "ignored" {
				continue
			}
			if r.ExpiredAt != nil && !r.ExpiredAt.IsZero() && r.ExpiredAt.Year() < 2090 && !r.ExpiredAt.After(cutoff) {
				list = append(list, r)
			}
		}

		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("### 📅 实时云资产临期续费清单（未来 %d 天，共 **%d** 项）\n\n", days, len(list)))
		if len(list) == 0 {
			sb.WriteString("🎉 当前周期内暂无需要紧急续费的云资源。\n")
		} else {
			sb.WriteString("| 分类 | 实例名称 | 所属项目 | 公网IP / 端点 | 规格 / 引擎 | 到期日期 | 剩余天数 | 所属账号 |\n")
			sb.WriteString("| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |\n")
			for _, r := range list {
				d := computeExpireDays(r.ExpiredAt)
				dStr := "-"
				if d != nil {
					if *d < 0 {
						dStr = fmt.Sprintf("**已过期 %d 天**", -*d)
					} else if *d <= 7 {
						dStr = fmt.Sprintf("**🔴 剩余 %d 天**", *d)
					} else {
						dStr = fmt.Sprintf("🟠 剩余 %d 天", *d)
					}
				}
				addr := r.PublicIP
				if addr == "" {
					addr = r.Endpoint
				}
				if addr == "" {
					addr = r.PrivateIP
				}
				acc := "-"
				if r.Account != nil {
					acc = r.Account.Name
				}
				sb.WriteString(fmt.Sprintf("| %s | `%s` | %s | `%s` | %s | %s | %s | %s |\n",
					strings.ToUpper(r.Category), r.Name, resourceProjectName(r), addr, r.Spec,
					r.ExpiredAt.Format("2006-01-02"), dStr, acc))
			}

			sb.WriteString("\n#### ✉️ 可直接复制发给财务 / 负责人的续费通知模板\n")
			sb.WriteString("> 各位好，经 LazyOps 资产巡检，以下 **" + fmt.Sprintf("%d", len(list)) + " 项云资源** 将于近期到期（其中 7 天内高危项需优先处理），请协助确认是否续费并完成打款：\n")
			projMap := map[string][]string{}
			for _, r := range list {
				p := resourceProjectName(r)
				projMap[p] = append(projMap[p], fmt.Sprintf("%s(%s，%s到期)", r.Name, strings.ToUpper(r.Category), r.ExpiredAt.Format("01-02")))
			}
			for p, items := range projMap {
				sb.WriteString(fmt.Sprintf("> - **%s**：%s\n", p, strings.Join(items, "、")))
			}
		}

		trace := []AIToolTrace{{
			Name:    "get_cloud_expiring_report",
			Reason:  "查询 CMDB 实时临期云资源",
			Status:  "success",
			Summary: fmt.Sprintf("命中 %d 项 %d 天内到期资源", len(list), days),
		}}
		return sb.String(), trace, true
	}

	// 场景 2：老旧系统盘点（CentOS 6 / MySQL 5.6）
	if strings.Contains(lower, "centos") || strings.Contains(lower, "老旧") || strings.Contains(lower, "mysql 5.6") || strings.Contains(lower, "eol") {
		var legacy []cmdb.CloudResource
		for _, r := range resources {
			osLow := strings.Join(strings.Fields(strings.ToLower(r.OSOrEngine)), " ")
			if strings.Contains(osLow, "centos 6") || strings.Contains(osLow, "mysql 5.6") || strings.Contains(osLow, "ubuntu 14") || strings.Contains(osLow, "ubuntu 16") {
				legacy = append(legacy, r)
			}
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("### 🐧 老旧停服系统 / 数据库引擎盘点（共 **%d** 项）\n\n", len(legacy)))
		if len(legacy) == 0 {
			sb.WriteString("✅ 当前资产库中未发现 CentOS 6 / MySQL 5.6 等高风险停服版本。\n")
		} else {
			sb.WriteString("| 分类 | 实例名称 | 系统 / 引擎版本 | 所属项目 | 公网IP / 端点 | 到期日 |\n")
			sb.WriteString("| :--- | :--- | :--- | :--- | :--- | :--- |\n")
			for _, r := range legacy {
				addr := r.PublicIP
				if addr == "" {
					addr = r.Endpoint
				}
				exp := "按量/长期"
				if r.ExpiredAt != nil && r.ExpiredAt.Year() < 2090 {
					exp = r.ExpiredAt.Format("2006-01-02")
				}
				sb.WriteString(fmt.Sprintf("| %s | `%s` | **%s** | %s | `%s` | %s |\n",
					strings.ToUpper(r.Category), r.Name, r.OSOrEngine, resourceProjectName(r), addr, exp))
			}
			sb.WriteString("\n#### 💡 SRE 迁移建议\n- CentOS 6.5 与 MySQL 5.6 均已停止官方安全补丁维护，建议结合续费窗口逐步迁移至 Alibaba Cloud Linux 3 / Rocky Linux 9 及 MySQL 8.0。\n")
		}
		trace := []AIToolTrace{{
			Name:    "search_cloud_resources",
			Reason:  "盘点老旧操作系统与数据库引擎",
			Status:  "success",
			Summary: fmt.Sprintf("检出 %d 项停服老旧版本实例", len(legacy)),
		}}
		return sb.String(), trace, true
	}

	// 场景 3：项目资产总览 / 分类盘点 / 通用云资产查询
	if strings.Contains(lower, "项目") || strings.Contains(lower, "总览") || strings.Contains(lower, "盘点") ||
		strings.Contains(lower, "云资源") || strings.Contains(lower, "云资产") ||
		strings.Contains(lower, "rds") || strings.Contains(lower, "ecs") || strings.Contains(lower, "slb") || strings.Contains(lower, "域名") {
		summaryText, _ := s.toolGetCloudProjectSummary(nil)
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("### 📦 LazyOps 实时云资产全栈盘点（共 **%d** 项）\n\n", len(resources)))
		sb.WriteString(summaryText)
		sb.WriteString("\n> 💡 你可以继续问我：`帮我整理下周到期清单发给财务`、`盘点 CentOS 6.5 老旧机器` 或直接前往「云资源 → 项目视图」导出 Excel/CSV。")

		trace := []AIToolTrace{{
			Name:    "get_cloud_project_summary",
			Reason:  "按项目维度聚合实时云资产",
			Status:  "success",
			Summary: fmt.Sprintf("汇总 %d 项云资产", len(resources)),
		}}
		return sb.String(), trace, true
	}

	return "", nil, false
}
