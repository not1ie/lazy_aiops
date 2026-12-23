package cmdb

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// CloudDNSRecordItem 阿里云解析记录 + CMDB 资产自动反查匹配
type CloudDNSRecordItem struct {
	RecordID     string             `json:"record_id"`
	DomainName   string             `json:"domain_name"`
	RR           string             `json:"rr"`
	FullDomain   string             `json:"full_domain"`
	Type         string             `json:"type"`
	Value        string             `json:"value"`
	TTL          int                `json:"ttl"`
	Line         string             `json:"line"`
	Status       string             `json:"status"` // ENABLE | DISABLE
	Priority     int                `json:"priority,omitempty"`
	Remark       string             `json:"remark,omitempty"`
	MatchedAsset *MatchedAssetBrief `json:"matched_asset,omitempty"`
}

// MatchedAssetBrief 反查命中的 CMDB 资产摘要
type MatchedAssetBrief struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	IP       string `json:"ip"`
	Project  string `json:"project,omitempty"`
}

// CloudSGRuleItem 安全组规则及风险分级
type CloudSGRuleItem struct {
	SecurityGroupID   string `json:"security_group_id"`
	SecurityGroupName string `json:"security_group_name"`
	Direction         string `json:"direction"` // ingress | egress
	IpProtocol        string `json:"ip_protocol"`
	PortRange         string `json:"port_range"`
	SourceCidrIp      string `json:"source_cidr_ip"`
	Policy            string `json:"policy"`
	Priority          string `json:"priority"`
	Description       string `json:"description"`
	RiskLevel         string `json:"risk_level"` // high | medium | low
	RiskReason        string `json:"risk_reason,omitempty"`
}

func evaluateSGRuleRisk(direction, policy, proto, portRange, cidr string) (string, string) {
	if !strings.EqualFold(direction, "ingress") || !strings.EqualFold(policy, "accept") {
		return "low", ""
	}
	c := strings.TrimSpace(cidr)
	if c != "0.0.0.0/0" && c != "::/0" {
		return "low", ""
	}
	pr := strings.TrimSpace(portRange)
	pLow := strings.ToLower(strings.TrimSpace(proto))
	if pr == "-1/-1" || pLow == "all" {
		return "high", "对全网 0.0.0.0/0 开放全部端口/协议"
	}
	parts := strings.Split(pr, "/")
	startPort, _ := strconv.Atoi(parts[0])
	endPort := startPort
	if len(parts) > 1 {
		if e, err := strconv.Atoi(parts[1]); err == nil {
			endPort = e
		}
	}
	sensitive := []struct {
		port int
		name string
	}{
		{22, "SSH(22)"},
		{3306, "MySQL(3306)"},
		{6379, "Redis(6379)"},
		{5432, "PostgreSQL(5432)"},
		{27017, "MongoDB(27017)"},
		{9200, "Elasticsearch(9200)"},
		{3389, "RDP(3389)"},
		{2375, "Docker Remote(2375)"},
	}
	for _, s := range sensitive {
		if startPort > 0 && s.port >= startPort && s.port <= endPort {
			return "high", fmt.Sprintf("对全网 0.0.0.0/0 暴露高危端口 %s", s.name)
		}
	}
	if (startPort == 80 && endPort == 80) || (startPort == 443 && endPort == 443) {
		return "low", ""
	}
	return "medium", fmt.Sprintf("对全网 0.0.0.0/0 开放非标准端口 %s", pr)
}

func (h *HostHandler) loadCloudResourceWithAKSK(c *gin.Context) (*CloudResource, string, string, bool) {
	id := c.Param("id")
	var resource CloudResource
	if err := h.db.Preload("Account").First(&resource, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云资源不存在"})
		return nil, "", "", false
	}
	fillCloudResourceMeta(&resource)
	if resource.Account == nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未关联有效云账号"})
		return nil, "", "", false
	}
	if !strings.EqualFold(resource.Account.Provider, "aliyun") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "目前仅支持阿里云账号实时查询"})
		return nil, "", "", false
	}
	ak, sk := h.resolveCloudCredentials(resource.Account)
	if ak == "" || sk == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "云账号 AK/SK 凭证缺失"})
		return nil, "", "", false
	}
	return &resource, ak, sk, true
}

// ListCloudDomainRecords 实时读取阿里云域名解析记录并自动反查匹配 CMDB ECS/SLB/OSS/RDS 资产
func (h *HostHandler) ListCloudDomainRecords(c *gin.Context) {
	resource, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	domainName := firstNonEmpty(resource.Name, resource.Endpoint)
	if domainName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "域名名称为空"})
		return
	}

	// 建立资产反查索引（按公网 IP / 内网 IP / Endpoint）
	assetIndex := make(map[string]MatchedAssetBrief)
	var allRes []CloudResource
	_ = h.db.Find(&allRes).Error
	for i := range allRes {
		r := &allRes[i]
		fillCloudResourceMeta(r)
		if r.Category == "domain" || r.Category == "ssl" {
			continue
		}
		brief := MatchedAssetBrief{
			ID:       r.ID,
			Name:     firstNonEmpty(r.Name, r.ResourceID),
			Category: r.Category,
			IP:       firstNonEmpty(r.PublicIP, r.PrivateIP, r.Endpoint),
			Project:  firstNonEmpty(r.Project, inferProjectFromText(r.Remark, r.Name)),
		}
		for _, k := range []string{r.PublicIP, r.PrivateIP, r.Endpoint, r.IP} {
			key := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(k, ".")))
			if key != "" {
				assetIndex[key] = brief
			}
		}
	}

	var records []CloudDNSRecordItem
	for page := 1; page <= 5; page++ {
		body, _, err := callAliyunRPC("alidns.aliyuncs.com", "2015-01-09", "DescribeDomainRecords", ak, sk, map[string]string{
			"DomainName": domainName,
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "500",
		})
		if err != nil {
			if isPermissionError(err) {
				c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "当前云账号 AK 缺少云解析 DNS 读取权限 (AliyunDNSReadOnlyAccess)"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "拉取域名解析记录失败: " + err.Error()})
			return
		}
		var resp struct {
			TotalCount    int `json:"TotalCount"`
			DomainRecords struct {
				Record []struct {
					RecordId   string `json:"RecordId"`
					DomainName string `json:"DomainName"`
					RR         string `json:"RR"`
					Type       string `json:"Type"`
					Value      string `json:"Value"`
					TTL        int    `json:"TTL"`
					Line       string `json:"Line"`
					Status     string `json:"Status"`
					Priority   int    `json:"Priority"`
					Remark     string `json:"Remark"`
				} `json:"Record"`
			} `json:"DomainRecords"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			break
		}
		for _, rec := range resp.DomainRecords.Record {
			full := domainName
			if rec.RR != "" && rec.RR != "@" {
				full = rec.RR + "." + domainName
			}
			valKey := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(rec.Value, ".")))
			var matched *MatchedAssetBrief
			if b, found := assetIndex[valKey]; found {
				bCopy := b
				matched = &bCopy
			}
			records = append(records, CloudDNSRecordItem{
				RecordID:     rec.RecordId,
				DomainName:   domainName,
				RR:           rec.RR,
				FullDomain:   full,
				Type:         rec.Type,
				Value:        rec.Value,
				TTL:          rec.TTL,
				Line:         rec.Line,
				Status:       rec.Status,
				Priority:     rec.Priority,
				Remark:       rec.Remark,
				MatchedAsset: matched,
			})
		}
		if len(resp.DomainRecords.Record) < 500 || len(records) >= resp.TotalCount {
			break
		}
	}

	matchedCount := 0
	for _, r := range records {
		if r.MatchedAsset != nil {
			matchedCount++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"domain_name":   domainName,
			"expired_at":    resource.ExpiredAt,
			"expire_days":   resource.ExpireDays,
			"expire_status": resource.ExpireStatus,
			"total":         len(records),
			"matched_count": matchedCount,
			"records":       records,
		},
	})
}

// CreateCloudDomainRecord 新增阿里云解析记录
func (h *HostHandler) CreateCloudDomainRecord(c *gin.Context) {
	resource, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	var req struct {
		RR       string `json:"rr" binding:"required"`
		Type     string `json:"type" binding:"required"`
		Value    string `json:"value" binding:"required"`
		TTL      int    `json:"ttl"`
		Line     string `json:"line"`
		Priority int    `json:"priority"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请完整填写主机记录、类型与记录值"})
		return
	}
	if req.TTL <= 0 {
		req.TTL = 600
	}
	params := map[string]string{
		"DomainName": firstNonEmpty(resource.Name, resource.Endpoint),
		"RR":         strings.TrimSpace(req.RR),
		"Type":       strings.ToUpper(strings.TrimSpace(req.Type)),
		"Value":      strings.TrimSpace(req.Value),
		"TTL":        strconv.Itoa(req.TTL),
	}
	if strings.TrimSpace(req.Line) != "" {
		params["Line"] = strings.TrimSpace(req.Line)
	}
	if strings.EqualFold(req.Type, "MX") && req.Priority > 0 {
		params["Priority"] = strconv.Itoa(req.Priority)
	}
	_, _, err := callAliyunRPCPost("alidns.aliyuncs.com", "2015-01-09", "AddDomainRecord", ak, sk, params)
	if err != nil {
		if isPermissionError(err) {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "当前云账号 AK 为只读权限，需 AliyunDNSFullAccess 才能新增解析记录"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "新增解析记录失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "解析记录已新增"})
}

// fetchAliyunDNSRecordInfo 拉取单条解析记录详情，用于在修改/删除前自动打快照
func fetchAliyunDNSRecordInfo(ak, sk, recordID string) (domainName, rr, recType, value string, ttl int) {
	body, _, err := callAliyunRPC("alidns.aliyuncs.com", "2015-01-09", "DescribeDomainRecordInfo", ak, sk, map[string]string{
		"RecordId": recordID,
	})
	if err != nil {
		return "", "", "", "", 600
	}
	var parsed struct {
		DomainName string `json:"DomainName"`
		RR         string `json:"RR"`
		Type       string `json:"Type"`
		Value      string `json:"Value"`
		TTL        int    `json:"TTL"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", "", "", "", 600
	}
	if parsed.TTL <= 0 {
		parsed.TTL = 600
	}
	return parsed.DomainName, parsed.RR, parsed.Type, parsed.Value, parsed.TTL
}

// UpdateCloudDomainRecord 修改阿里云解析记录（修改前自动留存快照，支持一键回滚）
func (h *HostHandler) UpdateCloudDomainRecord(c *gin.Context) {
	res, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(c.Param("record_id"))
	var req struct {
		RR       string `json:"rr" binding:"required"`
		Type     string `json:"type" binding:"required"`
		Value    string `json:"value" binding:"required"`
		TTL      int    `json:"ttl"`
		Line     string `json:"line"`
		Priority int    `json:"priority"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if req.TTL <= 0 {
		req.TTL = 600
	}
	// 修改前记录快照
	prevDomain, prevRR, prevType, prevVal, prevTTL := fetchAliyunDNSRecordInfo(ak, sk, recordID)
	params := map[string]string{
		"RecordId": recordID,
		"RR":       strings.TrimSpace(req.RR),
		"Type":     strings.ToUpper(strings.TrimSpace(req.Type)),
		"Value":    strings.TrimSpace(req.Value),
		"TTL":      strconv.Itoa(req.TTL),
	}
	if strings.TrimSpace(req.Line) != "" {
		params["Line"] = strings.TrimSpace(req.Line)
	}
	if strings.EqualFold(req.Type, "MX") && req.Priority > 0 {
		params["Priority"] = strconv.Itoa(req.Priority)
	}
	_, _, err := callAliyunRPCPost("alidns.aliyuncs.com", "2015-01-09", "UpdateDomainRecord", ak, sk, params)
	if err != nil {
		if isPermissionError(err) {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "当前云账号 AK 为只读权限，无法修改解析记录"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "更新解析记录失败: " + err.Error()})
		return
	}
	if prevVal != "" {
		h.recordCloudDNSSnapshot(res.AccountID, res.ID, firstNonEmpty(prevDomain, res.Name), recordID, prevRR, prevType, prevVal, prevTTL, "before_update", c.GetString("username"))
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "解析记录已更新（修改前已自动留存回滚快照）"})
}

// ToggleCloudDomainRecordStatus 启用/暂停阿里云解析记录
func (h *HostHandler) ToggleCloudDomainRecordStatus(c *gin.Context) {
	_, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(c.Param("record_id"))
	var req struct {
		Status string `json:"status" binding:"required"` // Enable | Disable
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	st := "Enable"
	if strings.EqualFold(req.Status, "disable") {
		st = "Disable"
	}
	_, _, err := callAliyunRPCPost("alidns.aliyuncs.com", "2015-01-09", "SetDomainRecordStatus", ak, sk, map[string]string{
		"RecordId": recordID,
		"Status":   st,
	})
	if err != nil {
		if isPermissionError(err) {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "当前云账号 AK 为只读权限，无法启停解析记录"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "切换解析状态失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "解析状态已更新为 " + st})
}

// DeleteCloudDomainRecord 删除阿里云解析记录（删除前自动留存回滚快照）
func (h *HostHandler) DeleteCloudDomainRecord(c *gin.Context) {
	res, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(c.Param("record_id"))
	prevDomain, prevRR, prevType, prevVal, prevTTL := fetchAliyunDNSRecordInfo(ak, sk, recordID)
	_, _, err := callAliyunRPCPost("alidns.aliyuncs.com", "2015-01-09", "DeleteDomainRecord", ak, sk, map[string]string{
		"RecordId": recordID,
	})
	if err != nil {
		if isPermissionError(err) {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "当前云账号 AK 为只读权限，无法删除解析记录"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "删除解析记录失败: " + err.Error()})
		return
	}
	if prevVal != "" {
		h.recordCloudDNSSnapshot(res.AccountID, res.ID, firstNonEmpty(prevDomain, res.Name), recordID, prevRR, prevType, prevVal, prevTTL, "before_delete", c.GetString("username"))
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "解析记录已删除（已留存快照，可在历史快照中一键恢复）"})
}

// GetCloudECSSecurityGroups 实时查询 ECS 绑定的安全组规则并标记 0.0.0.0/0 高危端口
func (h *HostHandler) GetCloudECSSecurityGroups(c *gin.Context) {
	resource, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	region := firstNonEmpty(resource.Region, resource.Account.Region, "cn-hangzhou")
	endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", region)

	instJSON, _ := json.Marshal([]string{resource.ResourceID})
	descBody, _, err := callAliyunRPCPost(endpoint, "2014-05-26", "DescribeInstances", ak, sk, map[string]string{
		"RegionId":    region,
		"InstanceIds": string(instJSON),
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "查询实例安全组失败: " + err.Error()})
		return
	}
	var descResp struct {
		Instances struct {
			Instance []struct {
				SecurityGroupIds struct {
					SecurityGroupId []string `json:"SecurityGroupId"`
				} `json:"SecurityGroupIds"`
			} `json:"Instance"`
		} `json:"Instances"`
	}
	_ = json.Unmarshal(descBody, &descResp)
	if len(descResp.Instances.Instance) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"rules": []CloudSGRuleItem{}, "high_risk_count": 0, "sg_ids": []string{}}})
		return
	}
	sgIDs := descResp.Instances.Instance[0].SecurityGroupIds.SecurityGroupId

	var rules []CloudSGRuleItem
	highRisk := 0
	for _, sgID := range sgIDs {
		sgBody, _, sgErr := callAliyunRPC(endpoint, "2014-05-26", "DescribeSecurityGroupAttribute", ak, sk, map[string]string{
			"RegionId":        region,
			"SecurityGroupId": sgID,
			"Direction":       "ingress",
		})
		if sgErr != nil {
			continue
		}
		var sgResp struct {
			SecurityGroupId   string `json:"SecurityGroupId"`
			SecurityGroupName string `json:"SecurityGroupName"`
			Permissions       struct {
				Permission []struct {
					Direction    string `json:"Direction"`
					IpProtocol   string `json:"IpProtocol"`
					PortRange    string `json:"PortRange"`
					SourceCidrIp string `json:"SourceCidrIp"`
					Policy       string `json:"Policy"`
					Priority     string `json:"Priority"`
					Description  string `json:"Description"`
				} `json:"Permission"`
			} `json:"Permissions"`
		}
		if json.Unmarshal(sgBody, &sgResp) != nil {
			continue
		}
		for _, p := range sgResp.Permissions.Permission {
			level, reason := evaluateSGRuleRisk(p.Direction, p.Policy, p.IpProtocol, p.PortRange, p.SourceCidrIp)
			if level == "high" {
				highRisk++
			}
			rules = append(rules, CloudSGRuleItem{
				SecurityGroupID:   sgID,
				SecurityGroupName: firstNonEmpty(sgResp.SecurityGroupName, sgID),
				Direction:         p.Direction,
				IpProtocol:        strings.ToUpper(p.IpProtocol),
				PortRange:         p.PortRange,
				SourceCidrIp:      p.SourceCidrIp,
				Policy:            p.Policy,
				Priority:          p.Priority,
				Description:       p.Description,
				RiskLevel:         level,
				RiskReason:        reason,
			})
		}
	}

	sort.SliceStable(rules, func(i, j int) bool {
		order := map[string]int{"high": 0, "medium": 1, "low": 2}
		return order[rules[i].RiskLevel] < order[rules[j].RiskLevel]
	})

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"sg_ids":          sgIDs,
			"total":           len(rules),
			"high_risk_count": highRisk,
			"rules":           rules,
		},
	})
}

// GetCloudSLBDetail 实时查询阿里云 SLB 监听端口与后端挂载 ECS 服务器及健康状态
func (h *HostHandler) GetCloudSLBDetail(c *gin.Context) {
	resource, ak, sk, ok := h.loadCloudResourceWithAKSK(c)
	if !ok {
		return
	}
	region := firstNonEmpty(resource.Region, resource.Account.Region, "cn-hangzhou")
	body, _, err := callAliyunRPC("slb.aliyuncs.com", "2014-05-15", "DescribeLoadBalancerAttribute", ak, sk, map[string]string{
		"RegionId":       region,
		"LoadBalancerId": resource.ResourceID,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "查询 SLB 监听与后端失败: " + err.Error()})
		return
	}

	var attrResp struct {
		LoadBalancerId            string `json:"LoadBalancerId"`
		LoadBalancerName          string `json:"LoadBalancerName"`
		Address                   string `json:"Address"`
		AddressType               string `json:"AddressType"`
		LoadBalancerStatus        string `json:"LoadBalancerStatus"`
		ListenerPortsAndProtocal  struct {
			ListenerPortAndProtocal []struct {
				ListenerPort     int    `json:"ListenerPort"`
				ListenerProtocal string `json:"ListenerProtocal"`
			} `json:"ListenerPortAndProtocal"`
		} `json:"ListenerPortsAndProtocal"`
		ListenerPortsAndProtocol struct {
			ListenerPortAndProtocol []struct {
				ListenerPort     int    `json:"ListenerPort"`
				ListenerProtocol string `json:"ListenerProtocol"`
				Description      string `json:"Description"`
			} `json:"ListenerPortAndProtocol"`
		} `json:"ListenerPortsAndProtocol"`
		BackendServers struct {
			BackendServer []struct {
				ServerId string `json:"ServerId"`
				Weight   int    `json:"Weight"`
				Type     string `json:"Type"`
			} `json:"BackendServer"`
		} `json:"BackendServers"`
	}
	_ = json.Unmarshal(body, &attrResp)

	// 查询健康检查状态
	healthByServer := make(map[string]string)
	if hBody, _, hErr := callAliyunRPC("slb.aliyuncs.com", "2014-05-15", "DescribeHealthStatus", ak, sk, map[string]string{
		"RegionId":       region,
		"LoadBalancerId": resource.ResourceID,
	}); hErr == nil {
		var hResp struct {
			BackendServers struct {
				BackendServer []struct {
					ServerId           string `json:"ServerId"`
					ServerHealthStatus string `json:"ServerHealthStatus"`
					Port               int    `json:"Port"`
				} `json:"BackendServer"`
			} `json:"BackendServers"`
		}
		if json.Unmarshal(hBody, &hResp) == nil {
			for _, bs := range hResp.BackendServers.BackendServer {
				healthByServer[bs.ServerId] = bs.ServerHealthStatus
			}
		}
	}

	// 关联 CMDB ECS 资源信息
	var ecsList []CloudResource
	_ = h.db.Where("category = ?", "ecs").Find(&ecsList).Error
	ecsByID := make(map[string]CloudResource)
	for _, e := range ecsList {
		ecsByID[e.ResourceID] = e
	}

	type slbListener struct {
		Port        int    `json:"port"`
		Protocol    string `json:"protocol"`
		Description string `json:"description,omitempty"`
	}
	var listeners []slbListener
	for _, l := range attrResp.ListenerPortsAndProtocol.ListenerPortAndProtocol {
		listeners = append(listeners, slbListener{Port: l.ListenerPort, Protocol: strings.ToUpper(l.ListenerProtocol), Description: l.Description})
	}
	if len(listeners) == 0 {
		for _, l := range attrResp.ListenerPortsAndProtocal.ListenerPortAndProtocal {
			listeners = append(listeners, slbListener{Port: l.ListenerPort, Protocol: strings.ToUpper(l.ListenerProtocal)})
		}
	}

	type slbBackend struct {
		ServerID     string `json:"server_id"`
		Weight       int    `json:"weight"`
		Type         string `json:"type"`
		HealthStatus string `json:"health_status"`
		ECSName      string `json:"ecs_name,omitempty"`
		PublicIP     string `json:"public_ip,omitempty"`
		PrivateIP    string `json:"private_ip,omitempty"`
		Project      string `json:"project,omitempty"`
	}
	backends := make([]slbBackend, 0, len(attrResp.BackendServers.BackendServer))
	for _, b := range attrResp.BackendServers.BackendServer {
		item := slbBackend{
			ServerID:     b.ServerId,
			Weight:       b.Weight,
			Type:         firstNonEmpty(b.Type, "ecs"),
			HealthStatus: firstNonEmpty(healthByServer[b.ServerId], "normal"),
		}
		if ecs, ok := ecsByID[b.ServerId]; ok {
			item.ECSName = ecs.Name
			item.PublicIP = ecs.PublicIP
			item.PrivateIP = ecs.PrivateIP
			item.Project = firstNonEmpty(ecs.Project, inferProjectFromText(ecs.Remark, ecs.Name))
		}
		backends = append(backends, item)
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"load_balancer_id": attrResp.LoadBalancerId,
			"name":             firstNonEmpty(attrResp.LoadBalancerName, resource.Name),
			"address":          firstNonEmpty(attrResp.Address, resource.IP),
			"address_type":     attrResp.AddressType,
			"status":           attrResp.LoadBalancerStatus,
			"listeners":        listeners,
			"backends":         backends,
		},
	})
}

// estimateResourceMonthlyCost 规格兜底月成本估算（人民币）
func estimateResourceMonthlyCost(r *CloudResource) float64 {
	if r == nil {
		return 0
	}
	switch r.Category {
	case "ecs":
		cpu, mem := parseSpecCPUMem(r.Spec)
		cNum, _ := strconv.Atoi(strings.TrimSuffix(cpu, "核"))
		mNum, _ := strconv.ParseFloat(strings.TrimSuffix(strings.ToUpper(mem), "G"), 64)
		if cNum <= 0 {
			cNum = 2
		}
		if mNum <= 0 {
			mNum = 4
		}
		return math.Round((float64(cNum)*55+mNum*18)*100) / 100
	case "rds":
		low := strings.ToLower(r.Spec)
		if strings.Contains(low, "xlarge") {
			return 680
		}
		if strings.Contains(low, "large") {
			return 380
		}
		if strings.Contains(low, "medium") {
			return 240
		}
		return 150
	case "redis":
		return 160
	case "slb":
		return 45
	case "oss":
		return 25
	case "domain":
		return 6
	case "ssl":
		return 0
	default:
		return 30
	}
}

type billingMonthPoint struct {
	Cycle  string  `json:"cycle"`
	Amount float64 `json:"amount"`
}

type billingProductShare struct {
	Name     string  `json:"name"`
	Amount   float64 `json:"amount"`
	SharePct float64 `json:"share_pct"`
}

type billingExpiringItem struct {
	ID                   string     `json:"id"`
	Name                 string     `json:"name"`
	Category             string     `json:"category"`
	AccountName          string     `json:"account_name"`
	Project              string     `json:"project"`
	ExpiredAt            *time.Time `json:"expired_at"`
	ExpireDays           *int       `json:"expire_days"`
	ExpireStatus         string     `json:"expire_status"`
	EstimatedMonthlyCost float64    `json:"estimated_monthly_cost"`
}

type accountBillingItem struct {
	AccountID           string                `json:"account_id"`
	AccountName         string                `json:"account_name"`
	Company             string                `json:"company"`
	Provider            string                `json:"provider"`
	ResourceCount       int                   `json:"resource_count"`
	ByCategory          map[string]int        `json:"by_category"`
	ExpiredCount        int                   `json:"expired_count"`
	Expiring30Count     int                   `json:"expiring_30_count"`
	BillingSource       string                `json:"billing_source"` // official_bss | estimated
	BalanceSupported    bool                  `json:"balance_supported"`
	AvailableAmount     float64               `json:"available_amount"`
	AvailableCashAmount float64               `json:"available_cash_amount"`
	CreditAmount        float64               `json:"credit_amount"`
	Currency            string                `json:"currency"`
	CurrentMonthSpend   float64               `json:"current_month_spend"`
	LastMonthSpend      float64               `json:"last_month_spend"`
	AvgMonthlySpend     float64               `json:"avg_monthly_spend"`
	RunwayMonths        float64               `json:"runway_months"`
	LowBalanceAlert     bool                  `json:"low_balance_alert"`
	MomPct              float64               `json:"mom_pct"`
	Renewal30dEstimate  float64               `json:"renewal_30d_estimate"`
	ProductBreakdown    map[string]float64    `json:"product_breakdown"`
	ProductList         []billingProductShare `json:"product_list"`
	MonthlyTrend        []billingMonthPoint   `json:"monthly_trend"`
	BSSHint             string                `json:"bss_hint,omitempty"`
}

var (
	billingCacheMu    sync.Mutex
	billingCacheStore = make(map[string]cachedBillingEntry)
)

type cachedBillingEntry struct {
	ExpiresAt time.Time
	Payload   gin.H
}

func buildSortedProductShares(m map[string]float64) []billingProductShare {
	total := 0.0
	for _, v := range m {
		total += v
	}
	list := make([]billingProductShare, 0, len(m))
	for k, v := range m {
		if v <= 0 {
			continue
		}
		pct := 0.0
		if total > 0 {
			pct = math.Round((v/total)*1000) / 10
		}
		list = append(list, billingProductShare{
			Name:     k,
			Amount:   math.Round(v*100) / 100,
			SharePct: pct,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Amount > list[j].Amount
	})
	return list
}

func parseCNYNumber(raw string) float64 {
	s := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	v, _ := strconv.ParseFloat(s, 64)
	return math.Round(v*100) / 100
}

// detectAliyunAccountCompany 通过阿里云官方 OpenAPI 自动探测账号的公司主体名称
// 优先级：1) BSS 发票抬头(QueryInvoicingCustomerList / ListInvoiceTitle) -> 2) 域名企业实名模板(QueryRegistrantProfiles) -> 3) RAM 账号别名(GetAccountAlias)
func detectAliyunAccountCompany(ak, sk string) (company string, source string, err error) {
	var errs []string

	// 1. 优先查 BSS 发票抬头（企业实名认证对应的正式公司主体全称）
	if body, _, e := callAliyunRPC("business.aliyuncs.com", "2017-12-14", "QueryInvoicingCustomerList", ak, sk, nil); e == nil {
		var resp struct {
			Success bool   `json:"Success"`
			Message string `json:"Message"`
			Data    struct {
				CustomerInvoiceList struct {
					CustomerInvoice []struct {
						InvoiceTitle string `json:"InvoiceTitle"`
						Status       int    `json:"Status"` // 2: 通过
					} `json:"CustomerInvoice"`
				} `json:"CustomerInvoiceList"`
			} `json:"Data"`
		}
		if json.Unmarshal(body, &resp) == nil && resp.Success {
			fallback := ""
			for _, item := range resp.Data.CustomerInvoiceList.CustomerInvoice {
				title := strings.TrimSpace(item.InvoiceTitle)
				if title == "" {
					continue
				}
				if item.Status == 2 {
					return title, "阿里云发票抬头(BSS)", nil
				}
				if fallback == "" {
					fallback = title
				}
			}
			if fallback != "" {
				return fallback, "阿里云发票抬头(BSS)", nil
			}
		} else if resp.Message != "" {
			errs = append(errs, "BSS发票抬头: "+resp.Message)
		}
	} else {
		errs = append(errs, "BSS发票抬头: "+e.Error())
	}

	// 1b. 兼容新版 BSS ListInvoiceTitle 接口
	if body, _, e := callAliyunRPC("business.aliyuncs.com", "2017-12-14", "ListInvoiceTitle", ak, sk, nil); e == nil {
		var resp struct {
			Success bool `json:"Success"`
			Data    []struct {
				Title        string `json:"Title"`
				InvoiceTitle string `json:"InvoiceTitle"`
			} `json:"Data"`
		}
		if json.Unmarshal(body, &resp) == nil && resp.Success {
			for _, item := range resp.Data {
				title := firstNonEmpty(strings.TrimSpace(item.InvoiceTitle), strings.TrimSpace(item.Title))
				if title != "" {
					return title, "阿里云发票抬头(BSS)", nil
				}
			}
		}
	}

	// 2. 查域名实名认证持有者模板（企业模板包含中文公司全称）
	if body, _, e := callAliyunRPC("domain.aliyuncs.com", "2018-01-29", "QueryRegistrantProfiles", ak, sk, map[string]string{
		"PageNum":               "1",
		"PageSize":              "20",
		"RegistrantProfileType": "common",
	}); e == nil {
		var resp struct {
			RegistrantProfiles struct {
				RegistrantProfile []struct {
					DefaultRegistrantProfile bool   `json:"DefaultRegistrantProfile"`
					RealNameStatus           string `json:"RealNameStatus"`
					RegistrantType           string `json:"RegistrantType"` // 1:个人 2:企业
					ZhRegistrantOrganization string `json:"ZhRegistrantOrganization"`
					RegistrantOrganization   string `json:"RegistrantOrganization"`
				} `json:"RegistrantProfile"`
			} `json:"RegistrantProfiles"`
		}
		if json.Unmarshal(body, &resp) == nil {
			best := ""
			bestScore := -1
			for _, p := range resp.RegistrantProfiles.RegistrantProfile {
				org := firstNonEmpty(strings.TrimSpace(p.ZhRegistrantOrganization), strings.TrimSpace(p.RegistrantOrganization))
				if org == "" {
					continue
				}
				score := 0
				if p.RegistrantType == "2" {
					score += 4
				}
				if strings.EqualFold(p.RealNameStatus, "SUCCEED") {
					score += 2
				}
				if p.DefaultRegistrantProfile {
					score += 1
				}
				if score > bestScore {
					bestScore = score
					best = org
				}
			}
			if best != "" {
				return best, "阿里云域名企业实名模板", nil
			}
		}
	} else {
		errs = append(errs, "域名实名模板: "+e.Error())
	}

	// 3. 兜底查 RAM 账号别名
	if body, _, e := callAliyunRPC("ram.aliyuncs.com", "2015-05-01", "GetAccountAlias", ak, sk, nil); e == nil {
		var resp struct {
			AccountAlias string `json:"AccountAlias"`
		}
		if json.Unmarshal(body, &resp) == nil {
			alias := strings.TrimSpace(resp.AccountAlias)
			alias = strings.TrimSuffix(alias, ".onaliyun.com")
			if alias != "" {
				isAllDigits := true
				for _, r := range alias {
					if r < '0' || r > '9' {
						isAllDigits = false
						break
					}
				}
				if !isAllDigits {
					return alias, "阿里云 RAM 账号别名", nil
				}
			}
		}
	} else {
		errs = append(errs, "RAM账号别名: "+e.Error())
	}

	if len(errs) > 0 {
		return "", "", fmt.Errorf("未自动识别到公司主体（%s）", strings.Join(errs, "；"))
	}
	return "", "", fmt.Errorf("未查询到已配置的企业发票抬头或域名实名主体，请手工填写")
}

func detectCloudAccountCompanyLive(provider, ak, sk string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "aliyun", "ali":
		if strings.TrimSpace(ak) == "" || strings.TrimSpace(sk) == "" {
			return "", "", fmt.Errorf("未配置 AccessKey/SecretKey")
		}
		return detectAliyunAccountCompany(ak, sk)
	default:
		return "", "", fmt.Errorf("当前云厂商(%s)暂不支持自动获取公司主体，请手工填写", provider)
	}
}

func (h *HostHandler) DetectCloudAccountCompany(c *gin.Context) {
	id := c.Param("id")
	var account CloudAccount
	if err := h.db.First(&account, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "云账号不存在"})
		return
	}
	ak, sk := h.resolveCloudCredentials(&account)
	company, source, err := detectCloudAccountCompanyLive(account.Provider, ak, sk)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"data":    gin.H{"detected": false, "company": account.Company, "source": "", "reason": err.Error()},
			"message": err.Error(),
		})
		return
	}
	if err := h.db.Model(&CloudAccount{}).Where("id = ?", account.ID).Update("company", company).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存公司主体失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"data":    gin.H{"detected": true, "company": company, "source": source},
		"message": fmt.Sprintf("已从 %s 自动识别公司主体：%s", source, company),
	})
}

func (h *HostHandler) BatchDetectCloudAccountCompanies(c *gin.Context) {
	var req struct {
		AccountIDs []string `json:"account_ids"`
		Overwrite  bool     `json:"overwrite"`
	}
	_ = c.ShouldBindJSON(&req)

	var accounts []CloudAccount
	q := h.db.Order("updated_at DESC")
	if len(req.AccountIDs) > 0 {
		q = q.Where("id IN ?", req.AccountIDs)
	} else {
		q = q.Where("status != 0")
	}
	if err := q.Find(&accounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询云账号失败: " + err.Error()})
		return
	}

	type detectItem struct {
		AccountID   string `json:"account_id"`
		AccountName string `json:"account_name"`
		Company     string `json:"company"`
		Source      string `json:"source,omitempty"`
		Updated     bool   `json:"updated"`
		Skipped     bool   `json:"skipped,omitempty"`
		Reason      string `json:"reason,omitempty"`
	}

	results := make([]detectItem, len(accounts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	for i, acc := range accounts {
		if !req.Overwrite && strings.TrimSpace(acc.Company) != "" {
			results[i] = detectItem{
				AccountID:   acc.ID,
				AccountName: acc.Name,
				Company:     acc.Company,
				Skipped:     true,
				Reason:      "已存在公司主体，已跳过",
			}
			continue
		}
		wg.Add(1)
		go func(idx int, target CloudAccount) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ak, sk := h.resolveCloudCredentials(&target)
			company, source, err := detectCloudAccountCompanyLive(target.Provider, ak, sk)
			if err != nil {
				results[idx] = detectItem{
					AccountID:   target.ID,
					AccountName: target.Name,
					Company:     target.Company,
					Reason:      err.Error(),
				}
				return
			}
			_ = h.db.Model(&CloudAccount{}).Where("id = ?", target.ID).Update("company", company).Error
			results[idx] = detectItem{
				AccountID:   target.ID,
				AccountName: target.Name,
				Company:     company,
				Source:      source,
				Updated:     true,
			}
		}(i, acc)
	}
	wg.Wait()

	updatedCnt, skippedCnt, failedCnt := 0, 0, 0
	for _, r := range results {
		if r.Updated {
			updatedCnt++
		} else if r.Skipped {
			skippedCnt++
		} else {
			failedCnt++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"total":   len(accounts),
			"updated": updatedCnt,
			"skipped": skippedCnt,
			"failed":  failedCnt,
			"items":   results,
		},
		"message": fmt.Sprintf("公司主体识别完成：成功更新 %d 个，跳过 %d 个，未识别 %d 个", updatedCnt, skippedCnt, failedCnt),
	})
}

func queryAliyunBSSBalance(ak, sk string) (avail, cash, credit float64, currency string, err error) {
	body, _, err := callAliyunRPC("business.aliyuncs.com", "2017-12-14", "QueryAccountBalance", ak, sk, nil)
	if err != nil {
		return 0, 0, 0, "CNY", err
	}
	var resp struct {
		Success bool   `json:"Success"`
		Message string `json:"Message"`
		Data    struct {
			AvailableAmount     string `json:"AvailableAmount"`
			AvailableCashAmount string `json:"AvailableCashAmount"`
			CreditAmount        string `json:"CreditAmount"`
			Currency            string `json:"Currency"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, 0, 0, "CNY", err
	}
	if !resp.Success {
		return 0, 0, 0, "CNY", fmt.Errorf("%s", firstNonEmpty(resp.Message, "BSS 余额接口返回失败"))
	}
	return parseCNYNumber(resp.Data.AvailableAmount),
		parseCNYNumber(resp.Data.AvailableCashAmount),
		parseCNYNumber(resp.Data.CreditAmount),
		firstNonEmpty(resp.Data.Currency, "CNY"),
		nil
}

func queryAliyunBSSMonthBill(ak, sk, cycle string) (total float64, byProduct map[string]float64, err error) {
	byProduct = make(map[string]float64)
	body, _, err := callAliyunRPC("business.aliyuncs.com", "2017-12-14", "QueryAccountBill", ak, sk, map[string]string{
		"BillingCycle":     cycle,
		"Granularity":      "MONTHLY",
		"IsGroupByProduct": "true",
		"PageNum":          "1",
		"PageSize":         "300",
	})
	if err != nil {
		return 0, byProduct, err
	}
	var resp struct {
		Success bool   `json:"Success"`
		Message string `json:"Message"`
		Data    struct {
			Items struct {
				Item []struct {
					ProductName  string  `json:"ProductName"`
					ProductCode  string  `json:"ProductCode"`
					PretaxAmount float64 `json:"PretaxAmount"`
					CashAmount   float64 `json:"CashAmount"`
				} `json:"Item"`
			} `json:"Items"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, byProduct, err
	}
	if !resp.Success {
		return 0, byProduct, fmt.Errorf("%s", firstNonEmpty(resp.Message, "BSS 月度账单接口返回失败"))
	}
	for _, it := range resp.Data.Items.Item {
		amt := it.PretaxAmount
		if amt == 0 {
			amt = it.CashAmount
		}
		if amt <= 0 {
			continue
		}
		name := firstNonEmpty(it.ProductName, it.ProductCode, "其他")
		byProduct[name] = math.Round((byProduct[name]+amt)*100) / 100
		total += amt
	}
	return math.Round(total*100) / 100, byProduct, nil
}

// GetCloudBillingAnalysis 云账号账单、6个月消费趋势、产品占比、余额可用月数与30天续费预算综合分析
func (h *HostHandler) GetCloudBillingAnalysis(c *gin.Context) {
	now := time.Now()
	selectedCycle := strings.TrimSpace(c.Query("cycle"))
	if selectedCycle == "" {
		selectedCycle = now.Format("2006-01")
	}
	baseTime, err := time.Parse("2006-01", selectedCycle)
	if err != nil {
		baseTime = now
		selectedCycle = now.Format("2006-01")
	}
	filterAccountID := strings.TrimSpace(c.Query("account_id"))
	forceRefresh := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")

	cacheKey := fmt.Sprintf("%s|%s", selectedCycle, filterAccountID)
	if !forceRefresh {
		billingCacheMu.Lock()
		if entry, ok := billingCacheStore[cacheKey]; ok && time.Now().Before(entry.ExpiresAt) {
			payload := entry.Payload
			billingCacheMu.Unlock()
			c.JSON(http.StatusOK, gin.H{"code": 0, "data": payload})
			return
		}
		billingCacheMu.Unlock()
	}

	var accounts []CloudAccount
	acctQ := h.db.Order("created_at ASC")
	if filterAccountID != "" {
		acctQ = acctQ.Where("id = ?", filterAccountID)
	}
	if err := acctQ.Find(&accounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	var resources []CloudResource
	_ = h.db.Find(&resources).Error

	acctNameMap := make(map[string]string)
	for _, a := range accounts {
		acctNameMap[a.ID] = a.Name
	}

	resByAccount := make(map[string][]CloudResource)
	for i := range resources {
		fillCloudResourceMeta(&resources[i])
		resByAccount[resources[i].AccountID] = append(resByAccount[resources[i].AccountID], resources[i])
	}

	// 近 6 个月账期（按时间升序，用于趋势图）
	cycles := make([]string, 6)
	for i := 5; i >= 0; i-- {
		cycles[5-i] = baseTime.AddDate(0, -i, 0).Format("2006-01")
	}
	curCycle := cycles[5]
	lastCycle := cycles[4]

	// 可选历史账期列表（最近 12 个月）
	availableCycles := make([]string, 0, 12)
	for i := 0; i < 12; i++ {
		availableCycles = append(availableCycles, now.AddDate(0, -i, 0).Format("2006-01"))
	}

	items := make([]accountBillingItem, len(accounts))
	var expiringList []billingExpiringItem
	var expMu sync.Mutex
	var wg sync.WaitGroup

	for i := range accounts {
		wg.Add(1)
		go func(idx int, acct CloudAccount) {
			defer wg.Done()
			acctRes := resByAccount[acct.ID]
			byCat := map[string]int{"ecs": 0, "rds": 0, "oss": 0, "domain": 0, "redis": 0, "slb": 0, "ssl": 0, "other": 0}
			estBreakdown := make(map[string]float64)
			estMonthly := 0.0
			renewal30 := 0.0
			expiredCnt := 0
			expiring30Cnt := 0
			var localExpiring []billingExpiringItem

			for j := range acctRes {
				r := &acctRes[j]
				byCat[r.Category]++
				mCost := estimateResourceMonthlyCost(r)
				estMonthly += mCost
				catLabel := strings.ToUpper(r.Category)
				estBreakdown[catLabel] = math.Round((estBreakdown[catLabel]+mCost)*100) / 100
				if r.RenewStatus != "renewed" && r.RenewStatus != "ignored" && (r.ExpireStatus == "expired" || r.ExpireStatus == "expiring_7" || r.ExpireStatus == "expiring_30") {
					if r.ExpireStatus == "expired" {
						expiredCnt++
					} else {
						expiring30Cnt++
					}
					renewal30 += mCost
					localExpiring = append(localExpiring, billingExpiringItem{
						ID:                   r.ID,
						Name:                 firstNonEmpty(r.Name, r.ResourceID),
						Category:             r.Category,
						AccountName:          acct.Name,
						Project:              firstNonEmpty(r.Project, inferProjectFromText(r.Remark, r.Name)),
						ExpiredAt:            r.ExpiredAt,
						ExpireDays:           r.ExpireDays,
						ExpireStatus:         r.ExpireStatus,
						EstimatedMonthlyCost: mCost,
					})
				}
			}

			if len(localExpiring) > 0 {
				expMu.Lock()
				expiringList = append(expiringList, localExpiring...)
				expMu.Unlock()
			}

			defaultTrend := make([]billingMonthPoint, len(cycles))
			for ci, cyc := range cycles {
				defaultTrend[ci] = billingMonthPoint{Cycle: cyc, Amount: math.Round(estMonthly*100) / 100}
			}

			item := accountBillingItem{
				AccountID:          acct.ID,
				AccountName:        acct.Name,
				Company:            acct.Company,
				Provider:           acct.Provider,
				ResourceCount:      len(acctRes),
				ByCategory:         byCat,
				ExpiredCount:       expiredCnt,
				Expiring30Count:    expiring30Cnt,
				BillingSource:      "estimated",
				Currency:           "CNY",
				CurrentMonthSpend:  math.Round(estMonthly*100) / 100,
				LastMonthSpend:     math.Round(estMonthly*100) / 100,
				AvgMonthlySpend:    math.Round(estMonthly*100) / 100,
				Renewal30dEstimate: math.Round(renewal30*100) / 100,
				ProductBreakdown:   estBreakdown,
				MonthlyTrend:       defaultTrend,
			}

			if strings.EqualFold(acct.Provider, "aliyun") {
				ak, sk := h.resolveCloudCredentials(&acct)
				if ak != "" && sk != "" {
					if avail, cash, credit, curr, bErr := queryAliyunBSSBalance(ak, sk); bErr == nil {
						item.BalanceSupported = true
						item.AvailableAmount = avail
						item.AvailableCashAmount = cash
						item.CreditAmount = credit
						item.Currency = curr
					} else if isPermissionError(bErr) {
						item.BSSHint = "RAM 账号缺少 AliyunBSSReadOnlyAccess 权限，当前按 CMDB 实例规格估算"
					} else {
						item.BSSHint = "余额查询提示: " + trimRunes(bErr.Error(), 80)
					}

					// 并发拉取近 6 个月真实账单
					trendAmt := make([]float64, len(cycles))
					trendOK := make([]bool, len(cycles))
					var curProdMap map[string]float64
					var curBillErr error
					var mWg sync.WaitGroup
					for ci, cyc := range cycles {
						mWg.Add(1)
						go func(cIdx int, cycleStr string) {
							defer mWg.Done()
							tot, pMap, qErr := queryAliyunBSSMonthBill(ak, sk, cycleStr)
							if qErr == nil {
								trendAmt[cIdx] = tot
								trendOK[cIdx] = true
								if cIdx == len(cycles)-1 {
									curProdMap = pMap
								}
							} else if cIdx == len(cycles)-1 {
								curBillErr = qErr
							}
						}(ci, cyc)
					}
					mWg.Wait()

					if trendOK[len(cycles)-1] {
						item.BillingSource = "official_bss"
						item.CurrentMonthSpend = trendAmt[len(cycles)-1]
						if trendOK[len(cycles)-2] {
							item.LastMonthSpend = trendAmt[len(cycles)-2]
							if item.LastMonthSpend > 0 {
								item.MomPct = math.Round(((item.CurrentMonthSpend-item.LastMonthSpend)/item.LastMonthSpend)*1000) / 10
							}
						}
						if len(curProdMap) > 0 {
							item.ProductBreakdown = curProdMap
						}
						sum6 := 0.0
						cnt6 := 0
						for ci, cyc := range cycles {
							amt := trendAmt[ci]
							item.MonthlyTrend[ci] = billingMonthPoint{Cycle: cyc, Amount: amt}
							if trendOK[ci] {
								sum6 += amt
								cnt6++
							}
						}
						if cnt6 > 0 {
							item.AvgMonthlySpend = math.Round((sum6/float64(cnt6))*100) / 100
						}
					} else if curBillErr != nil && item.BSSHint == "" {
						if isPermissionError(curBillErr) {
							item.BSSHint = "RAM 账号缺少 AliyunBSSReadOnlyAccess 权限，当前按 CMDB 实例规格估算"
						} else {
							item.BSSHint = "账单查询降级为规格估算: " + trimRunes(curBillErr.Error(), 80)
						}
					}
				}
			}

			// 计算余额预计可用月数 (Runway) 与低余额预警
			if item.BalanceSupported {
				baseBurn := item.AvgMonthlySpend
				if baseBurn <= 0 {
					baseBurn = item.CurrentMonthSpend
				}
				if baseBurn > 0 {
					item.RunwayMonths = math.Round((item.AvailableAmount/baseBurn)*10) / 10
				} else if item.AvailableAmount > 0 {
					item.RunwayMonths = 99
				}
				if (baseBurn > 10 && item.RunwayMonths < 2.0) || (item.Renewal30dEstimate > 0 && item.AvailableAmount < item.Renewal30dEstimate) {
					item.LowBalanceAlert = true
				}
			}
			item.ProductList = buildSortedProductShares(item.ProductBreakdown)
			items[idx] = item
		}(i, accounts[i])
	}
	wg.Wait()

	// 汇总全局指标与 6 个月总趋势
	totalBalance := 0.0
	totalCurrent := 0.0
	totalLast := 0.0
	totalAvg := 0.0
	totalRenewal := 0.0
	totalExpiring30 := 0
	officialCount := 0
	lowBalanceCount := 0
	mergedProducts := make(map[string]float64)
	globalTrend := make([]billingMonthPoint, len(cycles))
	for ci, cyc := range cycles {
		globalTrend[ci] = billingMonthPoint{Cycle: cyc, Amount: 0}
	}

	for _, it := range items {
		totalBalance += it.AvailableAmount
		totalCurrent += it.CurrentMonthSpend
		totalLast += it.LastMonthSpend
		totalAvg += it.AvgMonthlySpend
		totalRenewal += it.Renewal30dEstimate
		totalExpiring30 += it.Expiring30Count + it.ExpiredCount
		if it.BillingSource == "official_bss" {
			officialCount++
		}
		if it.LowBalanceAlert {
			lowBalanceCount++
		}
		for k, v := range it.ProductBreakdown {
			mergedProducts[k] = math.Round((mergedProducts[k]+v)*100) / 100
		}
		for ci, pt := range it.MonthlyTrend {
			if ci < len(globalTrend) {
				globalTrend[ci].Amount = math.Round((globalTrend[ci].Amount+pt.Amount)*100) / 100
			}
		}
	}

	momPct := 0.0
	if totalLast > 0 {
		momPct = math.Round(((totalCurrent-totalLast)/totalLast)*1000) / 10
	}
	totalRunway := 0.0
	if totalAvg > 0 && totalBalance > 0 {
		totalRunway = math.Round((totalBalance/totalAvg)*10) / 10
	}

	sort.Slice(expiringList, func(i, j int) bool {
		di, dj := 9999, 9999
		if expiringList[i].ExpireDays != nil {
			di = *expiringList[i].ExpireDays
		}
		if expiringList[j].ExpireDays != nil {
			dj = *expiringList[j].ExpireDays
		}
		return di < dj
	})

	type companyBillingSummary struct {
		Company            string  `json:"company"`
		AccountCount       int     `json:"account_count"`
		ResourceCount      int     `json:"resource_count"`
		AvailableAmount    float64 `json:"available_amount"`
		CurrentMonthSpend  float64 `json:"current_month_spend"`
		LastMonthSpend     float64 `json:"last_month_spend"`
		AvgMonthlySpend    float64 `json:"avg_monthly_spend"`
		Renewal30dEstimate float64 `json:"renewal_30d_estimate"`
		Expiring30Count    int     `json:"expiring_30_count"`
		RunwayMonths       float64 `json:"runway_months"`
	}
	companyMap := make(map[string]*companyBillingSummary)
	for _, it := range items {
		compName := strings.TrimSpace(it.Company)
		if compName == "" {
			compName = "未归属公司主体"
		}
		cs, ok := companyMap[compName]
		if !ok {
			cs = &companyBillingSummary{Company: compName}
			companyMap[compName] = cs
		}
		cs.AccountCount++
		cs.ResourceCount += it.ResourceCount
		cs.AvailableAmount = math.Round((cs.AvailableAmount+it.AvailableAmount)*100) / 100
		cs.CurrentMonthSpend = math.Round((cs.CurrentMonthSpend+it.CurrentMonthSpend)*100) / 100
		cs.LastMonthSpend = math.Round((cs.LastMonthSpend+it.LastMonthSpend)*100) / 100
		cs.AvgMonthlySpend = math.Round((cs.AvgMonthlySpend+it.AvgMonthlySpend)*100) / 100
		cs.Renewal30dEstimate = math.Round((cs.Renewal30dEstimate+it.Renewal30dEstimate)*100) / 100
		cs.Expiring30Count += it.Expiring30Count + it.ExpiredCount
	}
	companies := make([]companyBillingSummary, 0, len(companyMap))
	for _, cs := range companyMap {
		if cs.AvgMonthlySpend > 0 && cs.AvailableAmount > 0 {
			cs.RunwayMonths = math.Round((cs.AvailableAmount/cs.AvgMonthlySpend)*10) / 10
		}
		companies = append(companies, *cs)
	}
	sort.Slice(companies, func(i, j int) bool {
		return companies[i].CurrentMonthSpend > companies[j].CurrentMonthSpend
	})

	payload := gin.H{
		"current_cycle":          curCycle,
		"last_cycle":             lastCycle,
		"available_cycles":       availableCycles,
		"official_accounts":      officialCount,
		"total_accounts":         len(items),
		"low_balance_accounts":   lowBalanceCount,
		"total_balance":          math.Round(totalBalance*100) / 100,
		"total_runway_months":    totalRunway,
		"avg_monthly_spend":      math.Round(totalAvg*100) / 100,
		"current_month_total":    math.Round(totalCurrent*100) / 100,
		"last_month_total":       math.Round(totalLast*100) / 100,
		"mom_pct":                momPct,
		"renewal_30d_estimate":   math.Round(totalRenewal*100) / 100,
		"expiring_30_total":      totalExpiring30,
		"monthly_trend":          globalTrend,
		"product_breakdown":      mergedProducts,
		"product_breakdown_list": buildSortedProductShares(mergedProducts),
		"expiring_items":         expiringList,
		"companies":              companies,
		"accounts":               items,
	}

	billingCacheMu.Lock()
	billingCacheStore[cacheKey] = cachedBillingEntry{
		ExpiresAt: time.Now().Add(5 * time.Minute),
		Payload:   payload,
	}
	billingCacheMu.Unlock()

	c.JSON(http.StatusOK, gin.H{"code": 0, "data": payload})
}
