package cmdb

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// GetCloudResourceControlState 实时查询阿里云实例当前运行状态与自动续费配置
func (h *HostHandler) GetCloudResourceControlState(c *gin.Context) {
	res, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	cat := strings.ToLower(firstNonEmpty(res.Category, res.Type))
	if strings.ToLower(firstNonEmpty(res.Provider, res.Account.Provider)) != "aliyun" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前实例控制仅支持阿里云资源"})
		return
	}

	reg := firstNonEmpty(strings.TrimSpace(res.Region), strings.TrimSpace(res.Account.Region), "cn-hangzhou")
	if strings.EqualFold(reg, "all") {
		reg = "cn-hangzhou"
	}

	liveStatus := res.Status
	autoRenewEnabled := false
	renewalStatus := "Normal"
	renewDuration := 1
	renewUnit := "Month"
	autoRenewLoaded := false
	autoRenewNote := ""

	switch cat {
	case "ecs":
		// 1. 查询 ECS 实时状态
		endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", reg)
		if body, _, err := callAliyunRPC(endpoint, "2014-05-26", "DescribeInstances", ak, sk, map[string]string{
			"RegionId":    reg,
			"InstanceIds": fmt.Sprintf(`["%s"]`, res.ResourceID),
		}); err == nil {
			var parsed struct {
				Instances struct {
					Instance []struct {
						Status string `json:"Status"`
					} `json:"Instance"`
				} `json:"Instances"`
			}
			if json.Unmarshal(body, &parsed) == nil && len(parsed.Instances.Instance) > 0 {
				liveStatus = parsed.Instances.Instance[0].Status
				if liveStatus != "" && liveStatus != res.Status {
					_ = h.db.Model(&CloudResource{}).Where("id = ?", res.ID).Update("status", liveStatus).Error
				}
			}
		}
		// 2. 查询 ECS 自动续费属性
		if body, _, err := callAliyunRPC(endpoint, "2014-05-26", "DescribeInstanceAutoRenewAttribute", ak, sk, map[string]string{
			"RegionId":   reg,
			"InstanceId": res.ResourceID,
		}); err == nil {
			var parsed struct {
				InstanceRenewAttributes struct {
					InstanceRenewAttribute []struct {
						AutoRenewEnabled bool   `json:"AutoRenewEnabled"`
						Duration         int    `json:"Duration"`
						PeriodUnit       string `json:"PeriodUnit"`
						RenewalStatus    string `json:"RenewalStatus"`
					} `json:"InstanceRenewAttribute"`
				} `json:"InstanceRenewAttributes"`
			}
			if json.Unmarshal(body, &parsed) == nil && len(parsed.InstanceRenewAttributes.InstanceRenewAttribute) > 0 {
				attr := parsed.InstanceRenewAttributes.InstanceRenewAttribute[0]
				autoRenewEnabled = attr.AutoRenewEnabled || strings.EqualFold(attr.RenewalStatus, "AutoRenewal")
				renewalStatus = firstNonEmpty(attr.RenewalStatus, "Normal")
				if attr.Duration > 0 {
					renewDuration = attr.Duration
				}
				if attr.PeriodUnit != "" {
					renewUnit = attr.PeriodUnit
				}
				autoRenewLoaded = true
			}
		} else {
			autoRenewNote = "查询自动续费状态失败: " + err.Error()
		}

	case "rds":
		if body, _, err := callAliyunRPC("rds.aliyuncs.com", "2014-08-15", "DescribeInstanceAutoRenewalAttribute", ak, sk, map[string]string{
			"RegionId":     reg,
			"DBInstanceId": res.ResourceID,
		}); err == nil {
			var parsed struct {
				Items struct {
					Item []struct {
						AutoRenew string `json:"AutoRenew"`
						Duration  int    `json:"Duration"`
						Status    string `json:"Status"`
					} `json:"Item"`
				} `json:"Items"`
			}
			if json.Unmarshal(body, &parsed) == nil && len(parsed.Items.Item) > 0 {
				item := parsed.Items.Item[0]
				autoRenewEnabled = strings.EqualFold(item.AutoRenew, "True") || strings.EqualFold(item.Status, "AutoRenewal")
				renewalStatus = firstNonEmpty(item.Status, "Normal")
				if item.Duration > 0 {
					renewDuration = item.Duration
				}
				autoRenewLoaded = true
			}
		} else {
			autoRenewNote = "查询 RDS 自动续费状态失败: " + err.Error()
		}

	case "redis", "slb":
		if prodCode, ok := aliyunBSSProductCode(cat); ok {
			if body, _, err := callAliyunRPC("business.aliyuncs.com", "2017-12-14", "QueryAvailableInstances", ak, sk, map[string]string{
				"InstanceIDs": res.ResourceID,
				"ProductCode": prodCode,
			}); err == nil {
				var parsed struct {
					Data struct {
						InstanceList []struct {
							RenewStatus         string `json:"RenewStatus"`
							RenewalDuration     int    `json:"RenewalDuration"`
							RenewalDurationUnit string `json:"RenewalDurationUnit"`
						} `json:"InstanceList"`
					} `json:"Data"`
				}
				if json.Unmarshal(body, &parsed) == nil && len(parsed.Data.InstanceList) > 0 {
					inst := parsed.Data.InstanceList[0]
					autoRenewEnabled = strings.EqualFold(inst.RenewStatus, "AutoRenewal")
					renewalStatus = firstNonEmpty(inst.RenewStatus, "ManualRenewal")
					if inst.RenewalDuration > 0 {
						renewDuration = inst.RenewalDuration
					}
					autoRenewLoaded = true
				}
			} else {
				autoRenewNote = "查询自动续费状态失败: " + err.Error()
			}
		}
	}

	if autoRenewLoaded {
		en := autoRenewEnabled
		upd := map[string]interface{}{
			"auto_renew":        &en,
			"auto_renew_period": renewDuration,
		}
		if !en {
			upd["auto_renew_period"] = 0
		}
		_ = h.db.Model(&CloudResource{}).Where("id = ?", res.ID).Updates(upd).Error
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"resource_id":         res.ID,
			"cloud_instance_id":   res.ResourceID,
			"resource_name":       res.Name,
			"category":            cat,
			"status":              liveStatus,
			"charge_type":         res.ChargeType,
			"expired_at":          res.ExpiredAt,
			"auto_renew_loaded":   autoRenewLoaded,
			"auto_renew_enabled":  autoRenewEnabled,
			"renewal_status":      renewalStatus,
			"renew_duration":      renewDuration,
			"renew_unit":          renewUnit,
			"auto_renew_note":     autoRenewNote,
			"supports_auto_renew": cat == "ecs" || cat == "rds" || cat == "redis" || cat == "slb",
			"supports_start_stop": cat == "ecs",
			"supports_reboot":     cat == "ecs" || cat == "rds",
		},
	})
}

// SetCloudResourceAutoRenew 开启或关闭阿里云实例自动续费
func (h *HostHandler) SetCloudResourceAutoRenew(c *gin.Context) {
	res, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	var req struct {
		Enabled    bool   `json:"enabled"`
		Duration   int    `json:"duration"`    // 1, 2, 3, 6, 12
		PeriodUnit string `json:"period_unit"` // Month (default)
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if req.Duration <= 0 {
		req.Duration = 1
	}
	if req.Duration > 12 {
		req.Duration = 12
	}
	if req.PeriodUnit == "" {
		req.PeriodUnit = "Month"
	}

	cat := strings.ToLower(firstNonEmpty(res.Category, res.Type))
	if strings.ToLower(firstNonEmpty(res.Provider, res.Account.Provider)) != "aliyun" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前仅支持阿里云实例自动续费配置"})
		return
	}

	reg := firstNonEmpty(strings.TrimSpace(res.Region), strings.TrimSpace(res.Account.Region), "cn-hangzhou")
	if strings.EqualFold(reg, "all") {
		reg = "cn-hangzhou"
	}

	var apiErr error
	var requiredPolicy string

	switch cat {
	case "ecs":
		requiredPolicy = "AliyunECSFullAccess (ecs:ModifyInstanceAutoRenewAttribute)"
		endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", reg)
		params := map[string]string{
			"RegionId":   reg,
			"InstanceId": res.ResourceID,
			"AutoRenew":  strconv.FormatBool(req.Enabled),
		}
		if req.Enabled {
			params["RenewalStatus"] = "AutoRenewal"
			params["Duration"] = strconv.Itoa(req.Duration)
			params["PeriodUnit"] = "Month"
		} else {
			params["RenewalStatus"] = "Normal"
		}
		_, _, apiErr = callAliyunRPCPost(endpoint, "2014-05-26", "ModifyInstanceAutoRenewAttribute", ak, sk, params)

	case "rds":
		requiredPolicy = "AliyunRDSFullAccess (rds:ModifyInstanceAutoRenewalAttribute)"
		params := map[string]string{
			"RegionId":     reg,
			"DBInstanceId": res.ResourceID,
		}
		if req.Enabled {
			params["AutoRenew"] = "True"
			params["Duration"] = strconv.Itoa(req.Duration)
		} else {
			params["AutoRenew"] = "False"
		}
		_, _, apiErr = callAliyunRPCPost("rds.aliyuncs.com", "2014-08-15", "ModifyInstanceAutoRenewalAttribute", ak, sk, params)

	case "redis", "slb":
		requiredPolicy = "AliyunBSSFullAccess (bssopenapi:SetRenewal)"
		prodCode, _ := aliyunBSSProductCode(cat)
		params := map[string]string{
			"InstanceIDs": res.ResourceID,
			"ProductCode": prodCode,
		}
		if req.Enabled {
			params["RenewalStatus"] = "AutoRenewal"
			params["RenewalPeriod"] = strconv.Itoa(req.Duration)
			params["RenewalPeriodUnit"] = "M"
		} else {
			params["RenewalStatus"] = "ManualRenewal"
		}
		_, _, apiErr = callAliyunRPCPost("business.aliyuncs.com", "2017-12-14", "SetRenewal", ak, sk, params)
		if apiErr != nil && cat == "redis" && strings.Contains(apiErr.Error(), "ProductCode") {
			params["ProductCode"] = "kvstore"
			_, _, apiErr = callAliyunRPCPost("business.aliyuncs.com", "2017-12-14", "SetRenewal", ak, sk, params)
		}

	default:
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": fmt.Sprintf("暂不支持对 %s 品类修改自动续费", strings.ToUpper(cat))})
		return
	}

	if apiErr != nil {
		if isPermissionError(apiErr) {
			c.JSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": fmt.Sprintf("当前云账号 AK 缺少自动续费修改权限，请在阿里云 RAM 授予 %s", requiredPolicy),
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "修改自动续费失败: " + apiErr.Error()})
		return
	}

	en := req.Enabled
	period := req.Duration
	if !en {
		period = 0
	}
	_ = h.db.Model(&CloudResource{}).Where("id = ?", res.ID).Updates(map[string]interface{}{
		"auto_renew":        &en,
		"auto_renew_period": period,
	}).Error

	actionText := "关闭自动续费"
	if req.Enabled {
		actionText = fmt.Sprintf("开启自动续费（每 %d 个月）", req.Duration)
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已为 %s %s", firstNonEmpty(res.Name, res.ResourceID), actionText),
		"data": gin.H{
			"auto_renew_enabled": req.Enabled,
			"renew_duration":     req.Duration,
		},
	})
}

// ControlCloudResourcePower 控制阿里云实例运行状态（启动 / 停止 / 重启，高危停机/重启强制二次名称确认）
func (h *HostHandler) ControlCloudResourcePower(c *gin.Context) {
	res, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	var req struct {
		Action      string `json:"action" binding:"required"` // start | stop | reboot
		Force       bool   `json:"force"`
		ConfirmName string `json:"confirm_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "start" && action != "stop" && action != "reboot" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "不支持的操作类型，仅支持 start / stop / reboot"})
		return
	}

	cat := strings.ToLower(firstNonEmpty(res.Category, res.Type))
	if strings.ToLower(firstNonEmpty(res.Provider, res.Account.Provider)) != "aliyun" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "当前仅支持阿里云实例电源控制"})
		return
	}

	// 停止与重启为高危操作，强制服务端校验实例名称
	if action == "stop" || action == "reboot" {
		confirm := strings.TrimSpace(req.ConfirmName)
		expectedName := strings.TrimSpace(res.Name)
		expectedID := strings.TrimSpace(res.ResourceID)
		if confirm == "" || (confirm != expectedName && confirm != expectedID) {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    400,
				"message": fmt.Sprintf("高危电源操作护栏：请输入完整实例名称「%s」确认 %s", firstNonEmpty(expectedName, expectedID), action),
			})
			return
		}
	}

	reg := firstNonEmpty(strings.TrimSpace(res.Region), strings.TrimSpace(res.Account.Region), "cn-hangzhou")
	if strings.EqualFold(reg, "all") {
		reg = "cn-hangzhou"
	}

	var apiErr error
	var nextStatus string
	var requiredPolicy string

	switch cat {
	case "ecs":
		endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", reg)
		requiredPolicy = "AliyunECSFullAccess"
		switch action {
		case "start":
			_, _, apiErr = callAliyunRPCPost(endpoint, "2014-05-26", "StartInstance", ak, sk, map[string]string{
				"InstanceId": res.ResourceID,
			})
			nextStatus = "Starting"
		case "stop":
			_, _, apiErr = callAliyunRPCPost(endpoint, "2014-05-26", "StopInstance", ak, sk, map[string]string{
				"InstanceId": res.ResourceID,
				"ForceStop":  strconv.FormatBool(req.Force),
			})
			nextStatus = "Stopping"
		case "reboot":
			_, _, apiErr = callAliyunRPCPost(endpoint, "2014-05-26", "RebootInstance", ak, sk, map[string]string{
				"InstanceId": res.ResourceID,
				"ForceStop":  strconv.FormatBool(req.Force),
			})
			nextStatus = "Starting"
		}

	case "rds":
		requiredPolicy = "AliyunRDSFullAccess"
		if action != "reboot" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "RDS 实例当前仅支持重启操作"})
			return
		}
		_, _, apiErr = callAliyunRPCPost("rds.aliyuncs.com", "2014-08-15", "RestartDBInstance", ak, sk, map[string]string{
			"DBInstanceId": res.ResourceID,
		})
		nextStatus = "Rebooting"

	default:
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": fmt.Sprintf("暂不支持对 %s 品类执行电源控制", strings.ToUpper(cat))})
		return
	}

	if apiErr != nil {
		if isPermissionError(apiErr) {
			c.JSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": fmt.Sprintf("当前云账号 AK 缺少实例控制权限，请在阿里云 RAM 授予 %s", requiredPolicy),
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "实例状态操作失败: " + apiErr.Error()})
		return
	}

	if nextStatus != "" {
		_ = h.db.Model(&CloudResource{}).Where("id = ?", res.ID).Update("status", nextStatus).Error
	}

	labelMap := map[string]string{"start": "开机启动", "stop": "关机停止", "reboot": "重启"}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已向 %s 下发%s指令（预计 15–30 秒生效，可点右上角刷新状态）", firstNonEmpty(res.Name, res.ResourceID), labelMap[action]),
		"data":    gin.H{"status": nextStatus, "action": action},
	})
}

type aliyunAutoRenewMeta struct {
	Enabled bool
	Period  int
}

// fetchAliyunAutoRenewMap 批量获取阿里云账号下实例的自动续费状态（优先 BSS QueryAvailableInstances 一次性拉取全品类，缺失的 ECS 按地域批量补齐）
func fetchAliyunAutoRenewMap(ak, sk string, resources []CloudResource) map[string]aliyunAutoRenewMeta {
	result := make(map[string]aliyunAutoRenewMeta)
	if strings.TrimSpace(ak) == "" || strings.TrimSpace(sk) == "" {
		return result
	}

	// 1. 优先通过 BSS QueryAvailableInstances 分页批量拉取所有包年包月实例（覆盖 ECS/RDS/Redis/SLB/Domain 等）
	for page := 1; page <= 10; page++ {
		body, _, err := callAliyunRPC("business.aliyuncs.com", "2017-12-14", "QueryAvailableInstances", ak, sk, map[string]string{
			"SubscriptionType": "Subscription",
			"PageNum":          strconv.Itoa(page),
			"PageSize":         "100",
		})
		if err != nil {
			break
		}
		var resp struct {
			Success bool `json:"Success"`
			Data    struct {
				TotalCount   int `json:"TotalCount"`
				InstanceList []struct {
					InstanceID          string `json:"InstanceID"`
					RenewStatus         string `json:"RenewStatus"` // AutoRenewal, ManualRenewal, NotRenewal
					RenewalDuration     int    `json:"RenewalDuration"`
					RenewalDurationUnit string `json:"RenewalDurationUnit"`
				} `json:"InstanceList"`
			} `json:"Data"`
		}
		if json.Unmarshal(body, &resp) != nil || !resp.Success || len(resp.Data.InstanceList) == 0 {
			break
		}
		for _, inst := range resp.Data.InstanceList {
			id := strings.TrimSpace(inst.InstanceID)
			if id == "" || strings.TrimSpace(inst.RenewStatus) == "" {
				continue
			}
			enabled := strings.EqualFold(inst.RenewStatus, "AutoRenewal")
			period := inst.RenewalDuration
			if strings.EqualFold(inst.RenewalDurationUnit, "Y") && period > 0 {
				period = period * 12
			}
			if !enabled {
				period = 0
			}
			result[id] = aliyunAutoRenewMeta{Enabled: enabled, Period: period}
		}
		if page*100 >= resp.Data.TotalCount || len(resp.Data.InstanceList) < 100 {
			break
		}
	}

	// 2. 对未在 BSS 命中的 ECS 实例，按地域批量调用 DescribeInstanceAutoRenewAttribute 补齐（每次最多 100 个 ID）
	ecsByRegion := make(map[string][]string)
	for _, r := range resources {
		cat := strings.ToLower(firstNonEmpty(r.Category, r.Type))
		if cat != "ecs" {
			continue
		}
		if _, ok := result[r.ResourceID]; ok {
			continue
		}
		if strings.EqualFold(r.ChargeType, "PostPaid") {
			continue
		}
		reg := firstNonEmpty(strings.TrimSpace(r.Region), "cn-hangzhou")
		ecsByRegion[reg] = append(ecsByRegion[reg], r.ResourceID)
	}
	for reg, ids := range ecsByRegion {
		endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", reg)
		for start := 0; start < len(ids); start += 100 {
			end := start + 100
			if end > len(ids) {
				end = len(ids)
			}
			batch := ids[start:end]
			body, _, err := callAliyunRPC(endpoint, "2014-05-26", "DescribeInstanceAutoRenewAttribute", ak, sk, map[string]string{
				"RegionId":   reg,
				"InstanceId": strings.Join(batch, ","),
			})
			if err != nil {
				continue
			}
			var parsed struct {
				InstanceRenewAttributes struct {
					InstanceRenewAttribute []struct {
						InstanceId       string `json:"InstanceId"`
						AutoRenewEnabled bool   `json:"AutoRenewEnabled"`
						Duration         int    `json:"Duration"`
						PeriodUnit       string `json:"PeriodUnit"`
						RenewalStatus    string `json:"RenewalStatus"`
					} `json:"InstanceRenewAttribute"`
				} `json:"InstanceRenewAttributes"`
			}
			if json.Unmarshal(body, &parsed) != nil {
				continue
			}
			for _, attr := range parsed.InstanceRenewAttributes.InstanceRenewAttribute {
				id := strings.TrimSpace(attr.InstanceId)
				if id == "" {
					continue
				}
				enabled := attr.AutoRenewEnabled || strings.EqualFold(attr.RenewalStatus, "AutoRenewal")
				period := attr.Duration
				if strings.EqualFold(attr.PeriodUnit, "Year") && period > 0 {
					period = period * 12
				}
				if !enabled {
					period = 0
				}
				result[id] = aliyunAutoRenewMeta{Enabled: enabled, Period: period}
			}
		}
	}

	return result
}

// BatchSetCloudResourceAutoRenew 批量开启/关闭选中云资源的自动续费
func (h *HostHandler) BatchSetCloudResourceAutoRenew(c *gin.Context) {
	var req struct {
		ResourceIDs []string `json:"resource_ids" binding:"required"`
		Enabled     bool     `json:"enabled"`
		Duration    int      `json:"duration"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.ResourceIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择至少一个云资源"})
		return
	}
	if req.Duration <= 0 {
		req.Duration = 1
	}

	var list []CloudResource
	if err := h.db.Preload("Account").Where("id IN ?", req.ResourceIDs).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	type batchItem struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	results := make([]batchItem, len(list))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	for i, res := range list {
		wg.Add(1)
		go func(idx int, target CloudResource) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			item := batchItem{ID: target.ID, Name: firstNonEmpty(target.Name, target.ResourceID)}
			if target.Account == nil || !strings.EqualFold(firstNonEmpty(target.Provider, target.Account.Provider), "aliyun") {
				item.Message = "仅支持阿里云实例"
				results[idx] = item
				return
			}
			ak, sk := h.resolveCloudCredentials(target.Account)
			if ak == "" || sk == "" {
				item.Message = "云账号缺少密钥"
				results[idx] = item
				return
			}
			cat := strings.ToLower(firstNonEmpty(target.Category, target.Type))
			reg := firstNonEmpty(strings.TrimSpace(target.Region), strings.TrimSpace(target.Account.Region), "cn-hangzhou")
			var apiErr error
			switch cat {
			case "ecs":
				params := map[string]string{
					"RegionId":   reg,
					"InstanceId": target.ResourceID,
					"AutoRenew":  strconv.FormatBool(req.Enabled),
				}
				if req.Enabled {
					params["RenewalStatus"] = "AutoRenewal"
					params["Duration"] = strconv.Itoa(req.Duration)
					params["PeriodUnit"] = "Month"
				} else {
					params["RenewalStatus"] = "Normal"
				}
				_, _, apiErr = callAliyunRPCPost(fmt.Sprintf("ecs.%s.aliyuncs.com", reg), "2014-05-26", "ModifyInstanceAutoRenewAttribute", ak, sk, params)
			case "rds":
				params := map[string]string{"RegionId": reg, "DBInstanceId": target.ResourceID}
				if req.Enabled {
					params["AutoRenew"] = "True"
					params["Duration"] = strconv.Itoa(req.Duration)
				} else {
					params["AutoRenew"] = "False"
				}
				_, _, apiErr = callAliyunRPCPost("rds.aliyuncs.com", "2014-08-15", "ModifyInstanceAutoRenewalAttribute", ak, sk, params)
			case "redis", "slb":
				prodCode, _ := aliyunBSSProductCode(cat)
				params := map[string]string{"InstanceIDs": target.ResourceID, "ProductCode": prodCode}
				if req.Enabled {
					params["RenewalStatus"] = "AutoRenewal"
					params["RenewalPeriod"] = strconv.Itoa(req.Duration)
					params["RenewalPeriodUnit"] = "M"
				} else {
					params["RenewalStatus"] = "ManualRenewal"
				}
				_, _, apiErr = callAliyunRPCPost("business.aliyuncs.com", "2017-12-14", "SetRenewal", ak, sk, params)
			default:
				item.Message = fmt.Sprintf("品类 %s 暂不支持", strings.ToUpper(cat))
				results[idx] = item
				return
			}
			if apiErr != nil {
				item.Message = apiErr.Error()
				results[idx] = item
				return
			}
			en := req.Enabled
			period := req.Duration
			if !en {
				period = 0
			}
			_ = h.db.Model(&CloudResource{}).Where("id = ?", target.ID).Updates(map[string]interface{}{
				"auto_renew":        &en,
				"auto_renew_period": period,
			}).Error
			item.Success = true
			if req.Enabled {
				item.Message = fmt.Sprintf("已开启自动续费（每%d月）", req.Duration)
			} else {
				item.Message = "已关闭自动续费"
			}
			results[idx] = item
		}(i, res)
	}
	wg.Wait()

	okCnt, failCnt := 0, 0
	for _, r := range results {
		if r.Success {
			okCnt++
		} else {
			failCnt++
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("批量自动续费操作完成：成功 %d 项，失败 %d 项", okCnt, failCnt),
		"data":    gin.H{"success": okCnt, "failed": failCnt, "items": results},
	})
}
