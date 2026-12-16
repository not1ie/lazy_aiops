package cost

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/security"
	"github.com/lazyautoops/lazy-auto-ops/plugins/cmdb"
)

var specCoresMemRe = regexp.MustCompile(`(\d+)\s*核\s*(\d+(?:\.\d+)?)\s*[Gg]`)

func (h *CostHandler) decryptCloudAKSK(account *CloudAccount) (string, string) {
	if account == nil {
		return "", ""
	}
	ak := strings.TrimSpace(account.AccessKey)
	sk := strings.TrimSpace(account.SecretKey)
	if h.secretKey != "" {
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
	}
	return ak, sk
}

func bssPercentEncode(s string) string {
	encoded := url.QueryEscape(s)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	encoded = strings.ReplaceAll(encoded, "*", "%2A")
	encoded = strings.ReplaceAll(encoded, "%7E", "~")
	return encoded
}

func callAliyunBSSRPC(action, accessKey, secretKey string, extra map[string]string) ([]byte, error) {
	params := map[string]string{
		"Action":           action,
		"Version":          "2017-12-14",
		"Format":           "JSON",
		"AccessKeyId":      accessKey,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureVersion": "1.0",
		"SignatureNonce":   fmt.Sprintf("%d-%d", time.Now().UnixNano(), time.Now().Unix()),
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
	}
	for k, v := range extra {
		if v != "" {
			params[k] = v
		}
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, bssPercentEncode(k)+"="+bssPercentEncode(params[k]))
	}
	canonical := strings.Join(parts, "&")
	toSign := "GET&%2F&" + bssPercentEncode(canonical)

	mac := hmac.New(sha1.New, []byte(secretKey+"&"))
	mac.Write([]byte(toSign))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	reqURL := fmt.Sprintf("https://business.aliyuncs.com/?%s&Signature=%s", canonical, bssPercentEncode(sig))
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Get(reqURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		var apiErr struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		}
		_ = json.Unmarshal(body, &apiErr)
		if apiErr.Code != "" {
			return body, fmt.Errorf("%s: %s", apiErr.Code, apiErr.Message)
		}
		return body, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// fetchAliyunAccountBillRecords 调用阿里云 BSS QueryAccountBill 拉取真实每日/产品账单
func fetchAliyunAccountBillRecords(account CloudAccount, ak, sk string, startDate, endDate time.Time) ([]CostRecord, error) {
	if ak == "" || sk == "" {
		return nil, fmt.Errorf("AK/SK 为空")
	}

	// 收集区间覆盖的账期月份 YYYY-MM
	cycles := []string{}
	seen := map[string]bool{}
	for d := startDate; !d.After(endDate); d = d.AddDate(0, 0, 1) {
		cyc := d.Format("2006-01")
		if !seen[cyc] {
			seen[cyc] = true
			cycles = append(cycles, cyc)
		}
	}

	var records []CostRecord
	for _, cyc := range cycles {
		for page := 1; page <= 10; page++ {
			body, err := callAliyunBSSRPC("QueryAccountBill", ak, sk, map[string]string{
				"BillingCycle":     cyc,
				"Granularity":      "DAILY",
				"IsGroupByProduct": "true",
				"PageNum":          strconv.Itoa(page),
				"PageSize":         "100",
			})
			if err != nil {
				return nil, err
			}
			var resp struct {
				Success bool   `json:"Success"`
				Code    string `json:"Code"`
				Message string `json:"Message"`
				Data    struct {
					TotalCount int `json:"TotalCount"`
					Items      struct {
						Item []struct {
							BillingDate    string  `json:"BillingDate"`
							ProductCode    string  `json:"ProductCode"`
							ProductName    string  `json:"ProductName"`
							PretaxAmount   float64 `json:"PretaxAmount"`
							PaymentAmount  float64 `json:"PaymentAmount"`
							Currency       string  `json:"Currency"`
							SubscriptionType string `json:"SubscriptionType"`
						} `json:"Item"`
					} `json:"Items"`
				} `json:"Data"`
			}
			if err := json.Unmarshal(body, &resp); err != nil {
				return nil, err
			}
			if !resp.Success && resp.Code != "" && resp.Code != "Success" {
				return nil, fmt.Errorf("%s: %s", resp.Code, resp.Message)
			}
			for _, it := range resp.Data.Items.Item {
				amount := it.PretaxAmount
				if amount == 0 {
					amount = it.PaymentAmount
				}
				if amount <= 0 {
					continue
				}
				day, err := time.Parse("2006-01-02", it.BillingDate)
				if err != nil {
					day = startDate
				}
				if day.Before(startDate) || day.After(endDate) {
					continue
				}
				payType := "postpay"
				if strings.EqualFold(it.SubscriptionType, "Subscription") {
					payType = "prepay"
				}
				curr := it.Currency
				if curr == "" {
					curr = "CNY"
				}
				prodCode := strings.ToLower(strings.TrimSpace(it.ProductCode))
				if prodCode == "" {
					prodCode = "cloud"
				}
				prodName := strings.TrimSpace(it.ProductName)
				if prodName == "" {
					prodName = strings.ToUpper(prodCode)
				}
				records = append(records, CostRecord{
					AccountID:    account.ID,
					AccountName:  account.Name,
					Provider:     account.Provider,
					ProductCode:  prodCode,
					ProductName:  prodName,
					ResourceID:   fmt.Sprintf("%s-%s", account.ID[:min(8, len(account.ID))], prodCode),
					ResourceName: fmt.Sprintf("%s (%s)", prodName, account.Name),
					Region:       account.Region,
					BillingDate:  day,
					Amount:       math.Round(amount*100) / 100,
					Currency:     curr,
					PaymentType:  payType,
					Tags:         "source=aliyun_bss",
				})
			}
			if len(resp.Data.Items.Item) < 100 || len(records) >= resp.Data.TotalCount {
				break
			}
		}
	}
	return records, nil
}

// estimateMonthlyCostForResource 基于 CMDB 真实同步到的云资源规格估算月度费用（用于 RAM 无账单权限时的兜底估算）
func estimateMonthlyCostForResource(r cmdb.CloudResource) float64 {
	cat := strings.ToLower(strings.TrimSpace(r.Category))
	if cat == "" {
		cat = strings.ToLower(strings.TrimSpace(r.Type))
	}
	specLower := strings.ToLower(r.Spec)
	switch cat {
	case "ecs":
		m := specCoresMemRe.FindStringSubmatch(r.Spec)
		if len(m) == 3 {
			cores, _ := strconv.ParseFloat(m[1], 64)
			mem, _ := strconv.ParseFloat(m[2], 64)
			return math.Round((cores*55+mem*18)*100) / 100
		}
		if strings.Contains(specLower, "xlarge") {
			return 290
		}
		if strings.Contains(specLower, "large") {
			return 185
		}
		return 115
	case "rds":
		if strings.Contains(specLower, "2xlarge") || strings.Contains(specLower, "8c") {
			return 680
		}
		if strings.Contains(specLower, "large") || strings.Contains(specLower, "s2") {
			return 320
		}
		return 160
	case "redis":
		return 140
	case "slb":
		return 45
	case "oss":
		return 28
	case "domain":
		return 8
	default:
		return 35
	}
}

func categoryDisplayName(cat string) string {
	switch strings.ToLower(cat) {
	case "ecs":
		return "ECS 云服务器"
	case "rds":
		return "RDS 云数据库"
	case "oss":
		return "OSS 对象存储"
	case "domain":
		return "云域名"
	case "redis":
		return "Redis 缓存"
	case "slb":
		return "SLB 负载均衡"
	default:
		return "其他云服务"
	}
}

func (h *CostHandler) estimateRecordsFromCMDB(account CloudAccount, startDate, endDate time.Time) []CostRecord {
	var resources []cmdb.CloudResource
	if err := h.db.Where("account_id = ?", account.ID).Find(&resources).Error; err != nil || len(resources) == 0 {
		return nil
	}
	var records []CostRecord
	for day := startDate; !day.After(endDate); day = day.AddDate(0, 0, 1) {
		for _, r := range resources {
			monthly := estimateMonthlyCostForResource(r)
			daily := math.Round((monthly/30.0)*100) / 100
			cat := strings.ToLower(strings.TrimSpace(r.Category))
			if cat == "" {
				cat = strings.ToLower(strings.TrimSpace(r.Type))
			}
			payType := "postpay"
			if strings.EqualFold(r.ChargeType, "PrePaid") {
				payType = "prepay"
			}
			records = append(records, CostRecord{
				AccountID:    account.ID,
				AccountName:  account.Name,
				Provider:     account.Provider,
				ProductCode:  cat,
				ProductName:  categoryDisplayName(cat),
				ResourceID:   r.ResourceID,
				ResourceName: r.Name,
				Region:       r.Region,
				BillingDate:  day,
				Amount:       daily,
				Currency:     "CNY",
				PaymentType:  payType,
				Tags:         "source=cmdb_spec_estimate",
			})
		}
	}
	return records
}

func (h *CostHandler) syncSingleAccountCost(account CloudAccount, startDate, endDate time.Time) (int, string, string, error) {
	ak, sk := h.decryptCloudAKSK(&account)
	sourceMode := "aliyun_bss"
	warning := ""
	var records []CostRecord

	if strings.EqualFold(account.Provider, "aliyun") && ak != "" && sk != "" {
		realRecords, err := fetchAliyunAccountBillRecords(account, ak, sk, startDate, endDate)
		if err == nil && len(realRecords) > 0 {
			records = realRecords
		} else {
			if err != nil {
				warning = fmt.Sprintf("阿里云账单接口未授权或无返回（%v），已基于 CMDB 真实同步资产规格估算费用（授予 AliyunBSSReadOnlyAccess 后可拉取精确账单）", err)
			} else {
				warning = "该区间阿里云 BSS 未返回消费明细，已基于 CMDB 真实同步资产规格估算日均摊费用"
			}
			sourceMode = "cmdb_spec_estimate"
			records = h.estimateRecordsFromCMDB(account, startDate, endDate)
		}
	} else {
		sourceMode = "cmdb_spec_estimate"
		records = h.estimateRecordsFromCMDB(account, startDate, endDate)
		if len(records) == 0 {
			warning = "该账号在 CMDB 中暂无云资源记录"
		}
	}

	if len(records) == 0 {
		return 0, sourceMode, warning, nil
	}

	tx := h.db.Begin()
	if tx.Error != nil {
		return 0, sourceMode, warning, tx.Error
	}
	if err := tx.Where("account_id = ? AND billing_date >= ? AND billing_date <= ?", account.ID, startDate, endDate).
		Delete(&CostRecord{}).Error; err != nil {
		tx.Rollback()
		return 0, sourceMode, warning, err
	}
	if err := tx.CreateInBatches(records, 200).Error; err != nil {
		tx.Rollback()
		return 0, sourceMode, warning, err
	}
	if err := tx.Commit().Error; err != nil {
		return 0, sourceMode, warning, err
	}
	return len(records), sourceMode, warning, nil
}

// BatchSyncCost 一键同步全部 CMDB 启用云账号的真实账单 / 规格估算成本
func (h *CostHandler) BatchSyncCost(c *gin.Context) {
	var req struct {
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	startDate, endDate, err := normalizeSyncRange(req.StartDate, req.EndDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}

	var accounts []CloudAccount
	if err := h.db.Where("status != 0").Find(&accounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(accounts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "暂无可同步的云账号，请先在 CMDB 云资源中接入账号"})
		return
	}

	totalRecords := 0
	bssAccounts := 0
	estAccounts := 0
	var warnings []string

	for _, acc := range accounts {
		cnt, mode, warn, syncErr := h.syncSingleAccountCost(acc, startDate, endDate)
		if syncErr != nil {
			warnings = append(warnings, fmt.Sprintf("[%s] 同步失败: %v", acc.Name, syncErr))
			continue
		}
		totalRecords += cnt
		if mode == "aliyun_bss" {
			bssAccounts++
		} else if cnt > 0 {
			estAccounts++
		}
		if warn != "" {
			warnings = append(warnings, fmt.Sprintf("[%s] %s", acc.Name, warn))
		}
	}

	msg := fmt.Sprintf("同步完成：处理 %d 个云账号，共写入 %d 条费用记录（精确账单 %d 个，CMDB 规格估算 %d 个）",
		len(accounts), totalRecords, bssAccounts, estAccounts)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data": gin.H{
			"accounts":      len(accounts),
			"total_records": totalRecords,
			"bss_accounts":  bssAccounts,
			"est_accounts":  estAccounts,
			"warnings":      warnings,
		},
	})
}

// buildRealIdleOptimizationAdvice 基于 CMDB 真实云资源生成可信 FinOps 降本与风险优化建议（彻底取代假数据）
func (h *CostHandler) buildRealIdleOptimizationAdvice() ([]gin.H, float64) {
	var resources []cmdb.CloudResource
	if err := h.db.Order("expired_at ASC").Find(&resources).Error; err != nil || len(resources) == 0 {
		return []gin.H{}, 0
	}

	now := time.Now()
	items := make([]gin.H, 0)
	totalSavings := 0.0

	for _, r := range resources {
		estMonthly := estimateMonthlyCostForResource(r)
		statusLower := strings.ToLower(strings.TrimSpace(r.Status))
		osLower := strings.ToLower(strings.TrimSpace(r.OSOrEngine))
		specLower := strings.ToLower(strings.TrimSpace(r.Spec))
		nameLower := strings.ToLower(strings.TrimSpace(r.Name))

		var reason, action string
		savings := 0.0

		switch {
		case strings.Contains(statusLower, "stop") || strings.Contains(statusLower, "inactive"):
			reason = "实例处于停机/未激活状态但仍在占用配额或包年费用"
			action = "建议确认业务下线后创建快照并释放"
			savings = math.Round(estMonthly*0.9*100) / 100
		case strings.Contains(nameLower, "test") || strings.Contains(nameLower, "dev") || strings.Contains(nameLower, "pre"):
			if strings.EqualFold(r.ChargeType, "PrePaid") && r.Category == "ecs" {
				reason = "非生产（开发/测试/预发）包年包月实例 7×24h 常开"
				action = "建议非工作时间定时关机或降配规格，预计可省 40%"
				savings = math.Round(estMonthly*0.4*100) / 100
			}
		case strings.Contains(osLower, "centos 6") || strings.Contains(osLower, "mysql 5.6"):
			reason = fmt.Sprintf("老旧停服版本（%s）存在安全与维护成本风险", r.OSOrEngine)
			action = "建议在续费窗口期评估迁移至高性价比新代际规格（如 g7/c7 或 MySQL 8.0）"
			savings = math.Round(estMonthly*0.2*100) / 100
		case r.Category == "ecs" && (strings.Contains(specLower, "s1.") || strings.Contains(specLower, "s2.") || strings.Contains(specLower, "n1.") || strings.Contains(specLower, "n2.")):
			reason = fmt.Sprintf("老一代实例族（%s）性价比偏低", r.Spec)
			action = "建议续费时平滑变配为新一代同核数规格，综合成本可降 ~25%"
			savings = math.Round(estMonthly*0.25*100) / 100
		case r.ExpiredAt != nil && r.ExpiredAt.Before(now.AddDate(0, 0, 7)) && r.RenewStatus != "renewed":
			reason = fmt.Sprintf("高危临期（到期日 %s），需紧急评估续费或下线", r.ExpiredAt.Format("2006-01-02"))
			action = "若为历史遗留实例请及时下线避免误续费，核心业务请立即续费"
			savings = math.Round(estMonthly*0.3*100) / 100
		}

		if reason == "" {
			continue
		}
		totalSavings += savings
		items = append(items, gin.H{
			"id":                r.ID,
			"resource_id":       r.ResourceID,
			"resource_name":     r.Name,
			"resource_type":     categoryDisplayName(r.Category),
			"region":            r.Region,
			"project":           r.Project,
			"idle_reason":       reason,
			"current_cost":      estMonthly,
			"estimated_savings": savings,
			"action":            action,
		})
		if len(items) >= 20 {
			break
		}
	}

	return items, math.Round(totalSavings*100) / 100
}
