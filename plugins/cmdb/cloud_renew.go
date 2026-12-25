package cmdb

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const aliyunRenewConsoleURL = "https://renew.console.aliyun.com/#/renew"
const aliyunDomainConsoleURL = "https://dc.console.aliyun.com/next/index#/domain-list/all"

func aliyunBSSProductCode(category string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "ecs":
		return "ecs", true
	case "rds":
		return "rds", true
	case "redis":
		return "redisa", true
	case "slb":
		return "slb", true
	default:
		return "", false
	}
}

func computeProjectedExpiry(current *time.Time, period int, unit string) time.Time {
	base := time.Now()
	if current != nil && current.After(base) {
		base = *current
	}
	if strings.EqualFold(unit, "Year") {
		return base.AddDate(period, 0, 0)
	}
	return base.AddDate(0, period, 0)
}

func queryAliyunECSRenewalPrice(ak, sk, region, instanceID string, period int, unit string) (orig, discount, trade float64, currency string, err error) {
	reg := firstNonEmpty(region, "cn-hangzhou")
	endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", reg)
	priceUnit := "Month"
	if strings.EqualFold(unit, "Year") {
		priceUnit = "Year"
	}
	body, _, err := callAliyunRPC(endpoint, "2014-05-26", "DescribeRenewalPrice", ak, sk, map[string]string{
		"RegionId":     reg,
		"ResourceId":   instanceID,
		"ResourceType": "instance",
		"Period":       strconv.Itoa(period),
		"PriceUnit":    priceUnit,
	})
	if err != nil {
		return 0, 0, 0, "CNY", err
	}
	var parsed struct {
		PriceInfo struct {
			Price struct {
				OriginalPrice float64 `json:"OriginalPrice"`
				DiscountPrice float64 `json:"DiscountPrice"`
				TradePrice    float64 `json:"TradePrice"`
				Currency      string  `json:"Currency"`
			} `json:"Price"`
		} `json:"PriceInfo"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, 0, 0, "CNY", err
	}
	cur := firstNonEmpty(parsed.PriceInfo.Price.Currency, "CNY")
	return parsed.PriceInfo.Price.OriginalPrice, parsed.PriceInfo.Price.DiscountPrice, parsed.PriceInfo.Price.TradePrice, cur, nil
}

func queryAliyunRDSRenewalPrice(ak, sk, region, instanceID string, period int, unit string) (orig, discount, trade float64, currency string, err error) {
	reg := firstNonEmpty(region, "cn-hangzhou")
	timeType := "Month"
	if strings.EqualFold(unit, "Year") {
		timeType = "Year"
	}
	body, _, err := callAliyunRPC("rds.aliyuncs.com", "2014-08-15", "DescribeRenewalPrice", ak, sk, map[string]string{
		"RegionId":     reg,
		"DBInstanceId": instanceID,
		"PayType":      "Prepaid",
		"OrderType":    "Renew",
		"TimeType":     timeType,
		"UsedTime":     strconv.Itoa(period),
	})
	if err != nil {
		return 0, 0, 0, "CNY", err
	}
	var parsed struct {
		PriceInfo struct {
			OriginalPrice float64 `json:"OriginalPrice"`
			DiscountPrice float64 `json:"DiscountPrice"`
			TradePrice    float64 `json:"TradePrice"`
			Currency      string  `json:"Currency"`
		} `json:"PriceInfo"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, 0, 0, "CNY", err
	}
	cur := firstNonEmpty(parsed.PriceInfo.Currency, "CNY")
	return parsed.PriceInfo.OriginalPrice, parsed.PriceInfo.DiscountPrice, parsed.PriceInfo.TradePrice, cur, nil
}

// QuoteCloudResourceRenewal 实时查询阿里云资源续费官方报价、账号余额与预计新到期日
func (h *HostHandler) QuoteCloudResourceRenewal(c *gin.Context) {
	res, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	var req struct {
		Period     int    `json:"period"`
		PeriodUnit string `json:"period_unit"` // Month | Year
	}
	_ = c.ShouldBindJSON(&req)

	cat := strings.ToLower(firstNonEmpty(res.Category, res.Type))
	if req.PeriodUnit == "" {
		if cat == "domain" {
			req.PeriodUnit = "Year"
		} else {
			req.PeriodUnit = "Month"
		}
	}
	if req.Period <= 0 {
		req.Period = 1
	}

	consoleURL := aliyunRenewConsoleURL
	if cat == "domain" {
		consoleURL = aliyunDomainConsoleURL
	}

	if strings.ToLower(firstNonEmpty(res.Provider, res.Account.Provider)) != "aliyun" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前在线续费仅支持阿里云资源"})
		return
	}

	supported := cat == "ecs" || cat == "rds" || cat == "redis" || cat == "slb" || cat == "domain"
	if !supported {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": fmt.Sprintf("暂不支持 %s 品类在线续费，请前往云控制台操作", strings.ToUpper(cat))})
		return
	}

	// 1. 实时查询阿里云账号可用余额
	accountBalance := 0.0
	balanceSource := "unavailable"
	if avail, _, _, _, err := queryAliyunBSSBalance(ak, sk); err == nil {
		accountBalance = math.Round(avail*100) / 100
		balanceSource = "official"
	}

	// 2. 实时调用官方续费询价接口（ECS / RDS 精确官方询价，其他品类平滑降级估算）
	var origPrice, discountPrice, tradePrice float64
	currency := "CNY"
	priceSource := "estimated"
	quoteNote := ""

	switch cat {
	case "ecs":
		if o, d, t, cur, err := queryAliyunECSRenewalPrice(ak, sk, res.Region, res.ResourceID, req.Period, req.PeriodUnit); err == nil && t >= 0 {
			origPrice, discountPrice, tradePrice, currency = o, d, t, cur
			priceSource = "official"
		} else if err != nil {
			quoteNote = "官方 ECS 询价未返回（已使用规格参考价）: " + err.Error()
		}
	case "rds":
		if o, d, t, cur, err := queryAliyunRDSRenewalPrice(ak, sk, res.Region, res.ResourceID, req.Period, req.PeriodUnit); err == nil && t >= 0 {
			origPrice, discountPrice, tradePrice, currency = o, d, t, cur
			priceSource = "official"
		} else if err != nil {
			quoteNote = "官方 RDS 询价未返回（已使用规格参考价）: " + err.Error()
		}
	case "domain":
		quoteNote = "域名续费按阿里云实时标价从账号余额扣款，具体以订单实扣为准"
	default:
		quoteNote = "该品类以阿里云 BSS 续费实际扣款为准，下方为月均参考估算"
	}

	if priceSource != "official" {
		monthlyEst := estimateResourceMonthlyCost(res)
		mult := float64(req.Period)
		if strings.EqualFold(req.PeriodUnit, "Year") {
			if cat == "domain" {
				monthlyEst = 68
			} else {
				mult = float64(req.Period * 12)
			}
		}
		tradePrice = math.Round(monthlyEst*mult*100) / 100
		origPrice = tradePrice
	}

	newExp := computeProjectedExpiry(res.ExpiredAt, req.Period, req.PeriodUnit)
	sufficient := balanceSource != "official" || accountBalance >= tradePrice

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"resource_id":        res.ID,
			"cloud_instance_id":  res.ResourceID,
			"resource_name":      res.Name,
			"category":           cat,
			"account_name":       res.Account.Name,
			"period":             req.Period,
			"period_unit":        req.PeriodUnit,
			"original_price":     math.Round(origPrice*100) / 100,
			"discount_price":     math.Round(discountPrice*100) / 100,
			"trade_price":        math.Round(tradePrice*100) / 100,
			"currency":           currency,
			"price_source":       priceSource, // official | estimated
			"quote_note":         quoteNote,
			"account_balance":    accountBalance,
			"balance_source":     balanceSource,
			"balance_sufficient": sufficient,
			"old_expired_at":     res.ExpiredAt,
			"new_expired_at":     newExp,
			"console_renew_url":  consoleURL,
		},
	})
}

// RenewCloudResource 调用阿里云官方 BSS / Domain API 从账号可用余额直接续费（强制二次名称确认护栏）
func (h *HostHandler) RenewCloudResource(c *gin.Context) {
	res, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	var req struct {
		Period       int     `json:"period"`
		PeriodUnit   string  `json:"period_unit"` // Month | Year
		ConfirmName  string  `json:"confirm_name" binding:"required"`
		QuotedAmount float64 `json:"quoted_amount"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误，请提供续费周期与二次确认实例名称"})
		return
	}

	cat := strings.ToLower(firstNonEmpty(res.Category, res.Type))
	consoleURL := aliyunRenewConsoleURL
	if cat == "domain" {
		consoleURL = aliyunDomainConsoleURL
	}

	// 1. 严格服务端防误扣二次确认护栏
	confirm := strings.TrimSpace(req.ConfirmName)
	expectedName := strings.TrimSpace(res.Name)
	expectedID := strings.TrimSpace(res.ResourceID)
	if confirm == "" || (confirm != expectedName && confirm != expectedID) {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": fmt.Sprintf("防误扣确认失败：请输入完整实例名称「%s」后再执行续费", firstNonEmpty(expectedName, expectedID)),
		})
		return
	}

	if strings.ToLower(firstNonEmpty(res.Provider, res.Account.Provider)) != "aliyun" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前仅支持阿里云资源在线续费"})
		return
	}

	if req.Period <= 0 {
		req.Period = 1
	}
	if req.PeriodUnit == "" {
		if cat == "domain" {
			req.PeriodUnit = "Year"
		} else {
			req.PeriodUnit = "Month"
		}
	}
	if strings.EqualFold(req.PeriodUnit, "Year") && req.Period > 5 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "单次续费年限不能超过 5 年"})
		return
	}
	if !strings.EqualFold(req.PeriodUnit, "Year") && req.Period > 36 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "单次续费月数不能超过 36 个月"})
		return
	}

	operator := firstNonEmpty(c.GetString("username"), "admin")
	oldExp := res.ExpiredAt
	newExp := computeProjectedExpiry(oldExp, req.Period, req.PeriodUnit)

	reg := firstNonEmpty(strings.TrimSpace(res.Region), strings.TrimSpace(res.Account.Region), "cn-hangzhou")
	if strings.EqualFold(reg, "all") {
		reg = "cn-hangzhou"
	}

	renewMonths := req.Period
	if strings.EqualFold(req.PeriodUnit, "Year") {
		renewMonths = req.Period * 12
	}

	var orderID string
	var apiErr error
	var requiredPerm string

	switch cat {
	case "ecs":
		// 阿里云 ECS 必须调用原生 ecs.<region>.aliyuncs.com RenewInstance 接口
		// ECS 官方约束：PeriodUnit=Month 支持 1/2/3/6，满 12 个月整数倍使用 PeriodUnit=Year
		requiredPerm = "AliyunECSFullAccess (ecs:RenewInstance)"
		ecsPeriod := renewMonths
		ecsUnit := "Month"
		if renewMonths%12 == 0 {
			ecsPeriod = renewMonths / 12
			ecsUnit = "Year"
		}
		endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", reg)
		body, _, err := callAliyunRPCPost(endpoint, "2014-05-26", "RenewInstance", ak, sk, map[string]string{
			"RegionId":    reg,
			"InstanceId":  res.ResourceID,
			"Period":      strconv.Itoa(ecsPeriod),
			"PeriodUnit":  ecsUnit,
			"ClientToken": uuid.New().String(),
		})
		apiErr = err
		if err == nil {
			var parsed struct {
				OrderId string `json:"OrderId"`
			}
			_ = json.Unmarshal(body, &parsed)
			orderID = parsed.OrderId
		}

	case "rds":
		// 阿里云 RDS 原生续费接口 rds.aliyuncs.com RenewInstance
		requiredPerm = "AliyunRDSFullAccess (rds:RenewInstance)"
		body, _, err := callAliyunRPCPost("rds.aliyuncs.com", "2014-08-15", "RenewInstance", ak, sk, map[string]string{
			"DBInstanceId": res.ResourceID,
			"Period":       strconv.Itoa(renewMonths),
			"AutoPay":      "True",
			"ClientToken":  uuid.New().String(),
		})
		apiErr = err
		if err == nil {
			var parsed struct {
				OrderId string `json:"OrderId"`
			}
			_ = json.Unmarshal(body, &parsed)
			orderID = parsed.OrderId
		}

	case "redis":
		// 阿里云 Redis 原生续费接口 r-kvstore.aliyuncs.com RenewInstance
		requiredPerm = "AliyunKvstoreFullAccess (r-kvstore:RenewInstance)"
		body, _, err := callAliyunRPCPost("r-kvstore.aliyuncs.com", "2015-01-01", "RenewInstance", ak, sk, map[string]string{
			"InstanceId":  res.ResourceID,
			"Period":      strconv.Itoa(renewMonths),
			"AutoPay":     "true",
			"ClientToken": uuid.New().String(),
		})
		apiErr = err
		if err == nil {
			var parsed struct {
				OrderId string `json:"OrderId"`
			}
			_ = json.Unmarshal(body, &parsed)
			orderID = parsed.OrderId
		}

	case "domain":
		requiredPerm = "AliyunDomainFullAccess (domain:SaveSingleTaskForCreatingOrderRenew)"
		if oldExp == nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "该域名缺少当前到期时间，请先同步云账号资产后再续费"})
			return
		}
		years := req.Period
		if !strings.EqualFold(req.PeriodUnit, "Year") {
			years = int(math.Max(1, math.Ceil(float64(req.Period)/12.0)))
		}
		body, _, err := callAliyunRPCPost("domain.aliyuncs.com", "2018-01-29", "SaveSingleTaskForCreatingOrderRenew", ak, sk, map[string]string{
			"DomainName":            firstNonEmpty(res.Name, res.ResourceID),
			"CurrentExpirationDate": strconv.FormatInt(oldExp.UnixMilli(), 10),
			"SubscriptionDuration":  strconv.Itoa(years),
		})
		apiErr = err
		if err == nil {
			var parsed struct {
				TaskNo string `json:"TaskNo"`
			}
			_ = json.Unmarshal(body, &parsed)
			orderID = parsed.TaskNo
		}

	case "slb":
		requiredPerm = "AliyunBSSFullAccess (bssopenapi:RenewInstance)"
		body, _, err := callAliyunRPCPost("business.aliyuncs.com", "2017-12-14", "RenewInstance", ak, sk, map[string]string{
			"InstanceId":  res.ResourceID,
			"ProductCode": "slb",
			"RenewPeriod": strconv.Itoa(renewMonths),
			"ClientToken": uuid.New().String(),
		})
		apiErr = err
		if err == nil {
			var parsed struct {
				Success bool   `json:"Success"`
				Code    string `json:"Code"`
				Message string `json:"Message"`
				Data    struct {
					OrderId string `json:"OrderId"`
				} `json:"Data"`
			}
			if jsonErr := json.Unmarshal(body, &parsed); jsonErr == nil {
				if !parsed.Success && parsed.Code != "" && parsed.Code != "Success" {
					apiErr = fmt.Errorf("%s: %s", parsed.Code, parsed.Message)
				} else {
					orderID = parsed.Data.OrderId
				}
			}
		}

	default:
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": fmt.Sprintf("暂不支持 %s 品类在线续费", strings.ToUpper(cat))})
		return
	}

	audit := CloudRenewalRecord{
		AccountID:       res.AccountID,
		AccountName:     res.Account.Name,
		ResourceID:      res.ID,
		CloudInstanceID: res.ResourceID,
		ResourceName:    res.Name,
		Category:        cat,
		Period:          req.Period,
		PeriodUnit:      req.PeriodUnit,
		QuotedAmount:    req.QuotedAmount,
		OrderID:         orderID,
		OldExpiredAt:    oldExp,
		NewExpiredAt:    &newExp,
		Operator:        operator,
	}

	if apiErr != nil {
		audit.Status = "failed"
		audit.Message = apiErr.Error()
		_ = h.db.Create(&audit).Error

		if isPermissionError(apiErr) {
			needPerm := firstNonEmpty(requiredPerm, "AliyunBSSFullAccess")
			c.JSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": fmt.Sprintf("当前云账号 AK 缺少续费写权限，请在阿里云 RAM 授予 %s，或点击下方前往控制台续费", needPerm),
				"data": gin.H{
					"console_renew_url": consoleURL,
					"required_policy":   needPerm,
				},
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "阿里云续费失败: " + apiErr.Error(),
			"data":    gin.H{"console_renew_url": consoleURL},
		})
		return
	}

	// 续费成功：记录审计 + 更新本地过期时间与续费标记 + 清理账单缓存
	audit.Status = "success"
	audit.Message = fmt.Sprintf("续费成功，订单号 %s", firstNonEmpty(orderID, "-"))
	_ = h.db.Create(&audit).Error

	_ = h.db.Model(&CloudResource{}).Where("id = ?", res.ID).Updates(map[string]interface{}{
		"expired_at":   &newExp,
		"renew_status": "renewed",
	}).Error

	billingCacheMu.Lock()
	for k := range billingCacheStore {
		delete(billingCacheStore, k)
	}
	billingCacheMu.Unlock()

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("续费成功！订单号: %s，新到期日预计为 %s", firstNonEmpty(orderID, "-"), newExp.Format("2006-01-02")),
		"data":    audit,
	})
}

// ListCloudRenewalRecords 查询云资源在线续费审计记录
func (h *HostHandler) ListCloudRenewalRecords(c *gin.Context) {
	var records []CloudRenewalRecord
	q := h.db.Model(&CloudRenewalRecord{}).Order("created_at DESC").Limit(50)
	if resID := strings.TrimSpace(c.Query("resource_id")); resID != "" {
		q = q.Where("resource_id = ?", resID)
	}
	if err := q.Find(&records).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": records})
}

// RefreshCloudResourceStatuses 轻量刷新已纳管云资源的实时状态、IP与到期时间（仅按已有地域原地更新，不重复新增资产、不覆盖备注）
func (h *HostHandler) RefreshCloudResourceStatuses(c *gin.Context) {
	var req struct {
		AccountID string `json:"account_id"`
		Category  string `json:"category"`
	}
	_ = c.ShouldBindJSON(&req)

	q := h.db.Preload("Account").Model(&CloudResource{})
	if strings.TrimSpace(req.AccountID) != "" {
		q = q.Where("account_id = ?", strings.TrimSpace(req.AccountID))
	}
	if cat := strings.ToLower(strings.TrimSpace(req.Category)); cat != "" && cat != "all" {
		q = q.Where("category = ? OR type = ?", cat, cat)
	}
	var existing []CloudResource
	if err := q.Find(&existing).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(existing) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "暂无需要刷新状态的云资源", "data": gin.H{"checked": 0, "updated": 0}})
		return
	}

	// 按账号汇总已有资源的地域与品类，只针对已存在地域极速拉取实时状态
	type accScope struct {
		account    CloudAccount
		regions    map[string]map[string]bool // region -> set of categories
		hasDomain  bool
		hasSSL     bool
		existingBy map[string]*CloudResource // resource_id -> existing row
	}
	scopes := map[string]*accScope{}
	for i := range existing {
		r := &existing[i]
		if r.Account == nil || strings.ToLower(firstNonEmpty(r.Provider, r.Account.Provider)) != "aliyun" {
			continue
		}
		sc, ok := scopes[r.AccountID]
		if !ok {
			sc = &accScope{
				account:    *r.Account,
				regions:    map[string]map[string]bool{},
				existingBy: map[string]*CloudResource{},
			}
			scopes[r.AccountID] = sc
		}
		sc.existingBy[r.ResourceID] = r
		cat := strings.ToLower(firstNonEmpty(r.Category, r.Type))
		switch cat {
		case "domain":
			sc.hasDomain = true
		case "ssl":
			sc.hasSSL = true
		case "ecs", "rds", "redis", "slb":
			reg := firstNonEmpty(strings.TrimSpace(r.Region), strings.TrimSpace(r.Account.Region), "cn-hangzhou")
			if strings.EqualFold(reg, "all") {
				reg = "cn-hangzhou"
			}
			if sc.regions[reg] == nil {
				sc.regions[reg] = map[string]bool{}
			}
			sc.regions[reg][cat] = true
		}
	}

	var mu sync.Mutex
	checked := 0
	updated := 0
	now := time.Now()

	applyFresh := func(sc *accScope, fresh []CloudResource) {
		for _, item := range fresh {
			old, ok := sc.existingBy[item.ResourceID]
			if !ok {
				continue // 只原地刷新已有资产状态，不重复新增
			}
			updates := map[string]interface{}{
				"synced_at": &now,
			}
			changed := false
			if item.Status != "" && item.Status != old.Status {
				updates["status"] = item.Status
				changed = true
			}
			if item.ExpiredAt != nil && (old.ExpiredAt == nil || !item.ExpiredAt.Equal(*old.ExpiredAt)) {
				updates["expired_at"] = item.ExpiredAt
				changed = true
			}
			if item.PublicIP != "" && item.PublicIP != old.PublicIP {
				updates["public_ip"] = item.PublicIP
				changed = true
			}
			if item.PrivateIP != "" && item.PrivateIP != old.PrivateIP {
				updates["private_ip"] = item.PrivateIP
				changed = true
			}
			if item.IP != "" && item.IP != old.IP {
				updates["ip"] = item.IP
				changed = true
			}
			if item.ChargeType != "" && item.ChargeType != old.ChargeType {
				updates["charge_type"] = item.ChargeType
				changed = true
			}
			if item.Extra != "" && item.Extra != old.Extra {
				updates["extra"] = item.Extra
				changed = true
			}
			if item.Spec != "" && item.Spec != old.Spec {
				updates["spec"] = item.Spec
				changed = true
			}
			if err := h.db.Model(&CloudResource{}).Where("id = ?", old.ID).Updates(updates).Error; err == nil {
				mu.Lock()
				checked++
				if changed {
					updated++
				}
				mu.Unlock()
			}
		}
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, sc := range scopes {
		acc := sc.account
		ak, sk := h.resolveCloudCredentials(&acc)
		if ak == "" || sk == "" {
			continue
		}
		// 并发批量刷新该账号下实例的自动续费状态
		wg.Add(1)
		go func(scope *accScope, key, sec string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			list := make([]CloudResource, 0, len(scope.existingBy))
			for _, r := range scope.existingBy {
				list = append(list, *r)
			}
			arMap := fetchAliyunAutoRenewMap(key, sec, list)
			for resID, meta := range arMap {
				old, ok := scope.existingBy[resID]
				if !ok {
					continue
				}
				en := meta.Enabled
				if old.AutoRenew != nil && *old.AutoRenew == en && old.AutoRenewPeriod == meta.Period {
					continue
				}
				if err := h.db.Model(&CloudResource{}).Where("id = ?", old.ID).Updates(map[string]interface{}{
					"auto_renew":        &en,
					"auto_renew_period": meta.Period,
				}).Error; err == nil {
					mu.Lock()
					updated++
					mu.Unlock()
				}
			}
		}(sc, ak, sk)
		if sc.hasDomain {
			wg.Add(1)
			go func(scope *accScope, a CloudAccount, key, sec string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if items, _ := scanAliyunDomains(a, key, sec); len(items) > 0 {
					applyFresh(scope, items)
				}
			}(sc, acc, ak, sk)
		}
		if sc.hasSSL {
			wg.Add(1)
			go func(scope *accScope, a CloudAccount, key, sec string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if items, _ := scanAliyunSSLCertificates(a, key, sec); len(items) > 0 {
					applyFresh(scope, items)
				}
			}(sc, acc, ak, sk)
		}
		for reg, cats := range sc.regions {
			for cat := range cats {
				wg.Add(1)
				go func(scope *accScope, a CloudAccount, key, sec, regionID, category string) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					var items []CloudResource
					switch category {
					case "ecs":
						items, _ = scanAliyunECS(a, key, sec, regionID)
					case "rds":
						items, _ = scanAliyunRDS(a, key, sec, regionID)
					case "redis":
						items, _ = scanAliyunRedis(a, key, sec, regionID)
					case "slb":
						items, _ = scanAliyunSLB(a, key, sec, regionID)
					}
					if len(items) > 0 {
						applyFresh(scope, items)
					}
				}(sc, acc, ak, sk, reg, cat)
			}
		}
	}
	wg.Wait()

	msg := fmt.Sprintf("状态刷新完成：校验 %d 项资源，更新 %d 项最新状态/到期时间", checked, updated)
	if updated == 0 {
		msg = fmt.Sprintf("状态已最新：已实时校验 %d 项云资源，无状态变化", checked)
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data":    gin.H{"checked": checked, "updated": updated},
	})
}
