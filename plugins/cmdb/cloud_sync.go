package cmdb

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CloudSyncResult 单次云账号同步结果汇总
type CloudSyncResult struct {
	Resources      []CloudResource
	ScannedRegions int
	CountsByType   map[string]int
	Warnings       []string
}

// normalizeCloudCategory 将各种云资源类型归一化为统一大类
func normalizeCloudCategory(resType string) string {
	t := strings.ToLower(strings.TrimSpace(resType))
	switch t {
	case "ecs", "cvm", "ec2", "vm", "instance", "compute", "server":
		return "ecs"
	case "rds", "cdb", "db", "mysql", "postgres", "postgresql", "sqlserver", "mariadb", "polardb", "database":
		return "rds"
	case "oss", "cos", "obs", "s3", "bucket", "storage", "oss_package":
		return "oss"
	case "domain", "dns", "alidns", "dnspod", "route53":
		return "domain"
	case "redis", "tair", "kvstore", "memcached", "cache":
		return "redis"
	case "slb", "clb", "alb", "nlb", "elb", "lb", "loadbalancer":
		return "slb"
	case "ssl", "cert", "certificate", "cas":
		return "ssl"
	case "vpc", "eip", "nat", "cdn", "nas", "disk", "ack", "k8s":
		return "other"
	default:
		if t == "" {
			return "other"
		}
		return "other"
	}
}

// fillCloudResourceMeta 填充分类、过期天数与过期预警状态
func fillCloudResourceMeta(r *CloudResource) {
	if r == nil {
		return
	}
	if strings.TrimSpace(r.Category) == "" {
		r.Category = normalizeCloudCategory(r.Type)
	}
	if r.Provider == "" && r.Account != nil {
		r.Provider = r.Account.Provider
	}
	if r.IP == "" {
		if r.PublicIP != "" {
			r.IP = r.PublicIP
		} else if r.PrivateIP != "" {
			r.IP = r.PrivateIP
		} else if r.Endpoint != "" {
			r.IP = r.Endpoint
		}
	}

	if r.ExpiredAt == nil || r.ExpiredAt.IsZero() || r.ExpiredAt.Year() >= 2090 || r.ExpiredAt.Year() < 1980 {
		r.ExpiredAt = nil
		r.ExpireDays = nil
		r.ExpireStatus = "none"
		return
	}

	now := time.Now()
	diffHours := r.ExpiredAt.Sub(now).Hours()
	var days int
	if diffHours < 0 {
		days = int(diffHours/24) - 1
		if diffHours > -24 {
			days = -1
		}
	} else {
		days = int(diffHours / 24)
	}
	r.ExpireDays = &days

	switch {
	case r.ExpiredAt.Before(now):
		r.ExpireStatus = "expired"
	case days <= 7:
		r.ExpireStatus = "expiring_7"
	case days <= 30:
		r.ExpireStatus = "expiring_30"
	default:
		r.ExpireStatus = "normal"
	}
}

// parseCloudTime 解析云厂商返回的多种时间格式
func parseCloudTime(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" || s == "0000-00-00 00:00:00" || s == "0000-00-00T00:00:00Z" || s == "-" {
		return nil
	}
	cst := time.FixedZone("CST", 8*3600)
	layouts := []struct {
		layout string
		loc    *time.Location
	}{
		{time.RFC3339, time.UTC},
		{"2006-01-02T15:04:05Z", time.UTC},
		{"2006-01-02T15:04Z", time.UTC},
		{"2006-01-02T15:04:05.000Z", time.UTC},
		{"2006-01-02 15:04:05", cst},
		{"2006-01-02 15:04", cst},
		{"2006-01-02", cst},
	}
	for _, item := range layouts {
		if t, err := time.ParseInLocation(item.layout, s, item.loc); err == nil {
			if t.Year() >= 2090 || t.Year() < 1980 {
				return nil
			}
			localT := t.In(cst)
			return &localT
		}
	}
	return nil
}

func normalizeChargeType(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "prepaid", "pre_paid", "subscription", "包年包月", "0":
		return "PrePaid"
	case "postpaid", "post_paid", "postpaid_by_hour", "payasyougo", "按量付费", "按量计费", "1":
		return "PostPaid"
	case "spot":
		return "Spot"
	case "domain":
		return "Domain"
	default:
		return strings.TrimSpace(raw)
	}
}

// ============================================================
// 阿里云 OpenAPI (POP RPC v1.0 & OSS XML V1) 纯 Go 实现
// ============================================================

func aliyunPercentEncode(s string) string {
	encoded := url.QueryEscape(s)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	encoded = strings.ReplaceAll(encoded, "*", "%2A")
	encoded = strings.ReplaceAll(encoded, "%7E", "~")
	return encoded
}

func callAliyunRPC(endpoint, version, action, accessKey, secretKey string, extra map[string]string) ([]byte, int, error) {
	params := map[string]string{
		"Action":           action,
		"Version":          version,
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

	var queryParts []string
	for _, k := range keys {
		queryParts = append(queryParts, aliyunPercentEncode(k)+"="+aliyunPercentEncode(params[k]))
	}
	canonicalizedQuery := strings.Join(queryParts, "&")
	stringToSign := "GET&%2F&" + aliyunPercentEncode(canonicalizedQuery)

	mac := hmac.New(sha1.New, []byte(secretKey+"&"))
	mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	reqURL := fmt.Sprintf("https://%s/?%s&Signature=%s", endpoint, canonicalizedQuery, aliyunPercentEncode(signature))
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Get(reqURL)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		var apiErr struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		}
		_ = json.Unmarshal(body, &apiErr)
		if apiErr.Code != "" {
			return body, resp.StatusCode, fmt.Errorf("%s: %s", apiErr.Code, apiErr.Message)
		}
		return body, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	return body, resp.StatusCode, nil
}

func isPermissionError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "forbidden") ||
		strings.Contains(msg, "nopermission") ||
		strings.Contains(msg, "unauthorized") ||
		strings.Contains(msg, "accessdenied") ||
		strings.Contains(msg, "authfailure")
}

func isRegionUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "invalidregionid") ||
		strings.Contains(msg, "region") && strings.Contains(msg, "not") ||
		strings.Contains(msg, "unsupported")
}

func listAliyunRegions(accessKey, secretKey string) ([]string, error) {
	body, _, err := callAliyunRPC("ecs.aliyuncs.com", "2014-05-26", "DescribeRegions", accessKey, secretKey, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Regions struct {
			Region []struct {
				RegionId string `json:"RegionId"`
			} `json:"Region"`
		} `json:"Regions"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	regions := make([]string, 0, len(resp.Regions.Region))
	for _, r := range resp.Regions.Region {
		if r.RegionId != "" {
			regions = append(regions, r.RegionId)
		}
	}
	return regions, nil
}

func scanAliyunECS(account CloudAccount, accessKey, secretKey, region string) ([]CloudResource, error) {
	var all []CloudResource
	for page := 1; page <= 20; page++ {
		body, _, err := callAliyunRPC("ecs.aliyuncs.com", "2014-05-26", "DescribeInstances", accessKey, secretKey, map[string]string{
			"RegionId":   region,
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		})
		if err != nil {
			return all, err
		}
		var resp struct {
			TotalCount int `json:"TotalCount"`
			Instances  struct {
				Instance []struct {
					InstanceId         string `json:"InstanceId"`
					InstanceName       string `json:"InstanceName"`
					RegionId           string `json:"RegionId"`
					ZoneId             string `json:"ZoneId"`
					Status             string `json:"Status"`
					InstanceType       string `json:"InstanceType"`
					Cpu                int    `json:"Cpu"`
					Memory             int    `json:"Memory"`
					OSName             string `json:"OSName"`
					InstanceChargeType string `json:"InstanceChargeType"`
					CreationTime       string `json:"CreationTime"`
					ExpiredTime        string `json:"ExpiredTime"`
					PublicIpAddress    struct {
						IpAddress []string `json:"IpAddress"`
					} `json:"PublicIpAddress"`
					EipAddress struct {
						IpAddress string `json:"IpAddress"`
					} `json:"EipAddress"`
					VpcAttributes struct {
						PrivateIpAddress struct {
							IpAddress []string `json:"IpAddress"`
						} `json:"PrivateIpAddress"`
					} `json:"VpcAttributes"`
					InnerIpAddress struct {
						IpAddress []string `json:"IpAddress"`
					} `json:"InnerIpAddress"`
					Tags struct {
						Tag []struct {
							TagKey   string `json:"TagKey"`
							TagValue string `json:"TagValue"`
						} `json:"Tag"`
					} `json:"Tags"`
				} `json:"Instance"`
			} `json:"Instances"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return all, err
		}
		for _, inst := range resp.Instances.Instance {
			pubIP := ""
			if len(inst.PublicIpAddress.IpAddress) > 0 {
				pubIP = inst.PublicIpAddress.IpAddress[0]
			} else if inst.EipAddress.IpAddress != "" {
				pubIP = inst.EipAddress.IpAddress
			}
			privIP := ""
			if len(inst.VpcAttributes.PrivateIpAddress.IpAddress) > 0 {
				privIP = inst.VpcAttributes.PrivateIpAddress.IpAddress[0]
			} else if len(inst.InnerIpAddress.IpAddress) > 0 {
				privIP = inst.InnerIpAddress.IpAddress[0]
			}
			mainIP := pubIP
			if mainIP == "" {
				mainIP = privIP
			}
			memGB := inst.Memory / 1024
			spec := inst.InstanceType
			if inst.Cpu > 0 && memGB > 0 {
				spec = fmt.Sprintf("%s (%d核%dG)", inst.InstanceType, inst.Cpu, memGB)
			}
			var tagPairs []string
			for _, t := range inst.Tags.Tag {
				if t.TagKey != "" {
					tagPairs = append(tagPairs, fmt.Sprintf("%s=%s", t.TagKey, t.TagValue))
				}
			}
			chargeType := normalizeChargeType(inst.InstanceChargeType)
			var expiredAt *time.Time
			if chargeType != "PostPaid" {
				expiredAt = parseCloudTime(inst.ExpiredTime)
			}
			name := inst.InstanceName
			if name == "" {
				name = inst.InstanceId
			}
			all = append(all, CloudResource{
				AccountID:   account.ID,
				Provider:    "aliyun",
				ResourceID:  inst.InstanceId,
				Name:        name,
				Type:        "ecs",
				Category:    "ecs",
				Region:      inst.RegionId,
				Zone:        inst.ZoneId,
				IP:          mainIP,
				PublicIP:    pubIP,
				PrivateIP:   privIP,
				Status:      inst.Status,
				Spec:        spec,
				OSOrEngine:  inst.OSName,
				ChargeType:  chargeType,
				CreatedTime: parseCloudTime(inst.CreationTime),
				ExpiredAt:   expiredAt,
				Tags:        strings.Join(tagPairs, ","),
			})
		}
		if len(resp.Instances.Instance) < 100 || len(all) >= resp.TotalCount {
			break
		}
	}
	return all, nil
}

func scanAliyunRDS(account CloudAccount, accessKey, secretKey, region string) ([]CloudResource, error) {
	var all []CloudResource
	for page := 1; page <= 20; page++ {
		body, _, err := callAliyunRPC("rds.aliyuncs.com", "2014-08-15", "DescribeDBInstances", accessKey, secretKey, map[string]string{
			"RegionId":   region,
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		})
		if err != nil {
			return all, err
		}
		var resp struct {
			TotalRecordCount int `json:"TotalRecordCount"`
			Items            struct {
				DBInstance []struct {
					DBInstanceId          string `json:"DBInstanceId"`
					DBInstanceDescription string `json:"DBInstanceDescription"`
					Engine                string `json:"Engine"`
					EngineVersion         string `json:"EngineVersion"`
					DBInstanceClass       string `json:"DBInstanceClass"`
					DBInstanceStatus      string `json:"DBInstanceStatus"`
					DBInstanceNetType     string `json:"DBInstanceNetType"`
					ConnectionString      string `json:"ConnectionString"`
					Category              string `json:"Category"`
					RegionId              string `json:"RegionId"`
					ZoneId                string `json:"ZoneId"`
					PayType               string `json:"PayType"`
					CreateTime            string `json:"CreateTime"`
					ExpireTime            string `json:"ExpireTime"`
				} `json:"DBInstance"`
			} `json:"Items"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return all, err
		}
		for _, db := range resp.Items.DBInstance {
			name := strings.TrimSpace(db.DBInstanceDescription)
			if name == "" {
				name = db.DBInstanceId
			}
			engine := strings.TrimSpace(db.Engine + " " + db.EngineVersion)
			spec := db.DBInstanceClass
			if db.Category != "" {
				spec = fmt.Sprintf("%s (%s)", db.DBInstanceClass, db.Category)
			}
			chargeType := normalizeChargeType(db.PayType)
			var expiredAt *time.Time
			if chargeType != "PostPaid" {
				expiredAt = parseCloudTime(db.ExpireTime)
			}
			all = append(all, CloudResource{
				AccountID:   account.ID,
				Provider:    "aliyun",
				ResourceID:  db.DBInstanceId,
				Name:        name,
				Type:        "rds",
				Category:    "rds",
				Region:      db.RegionId,
				Zone:        db.ZoneId,
				IP:          db.ConnectionString,
				Endpoint:    db.ConnectionString,
				Status:      db.DBInstanceStatus,
				Spec:        spec,
				OSOrEngine:  engine,
				ChargeType:  chargeType,
				CreatedTime: parseCloudTime(db.CreateTime),
				ExpiredAt:   expiredAt,
			})
		}
		if len(resp.Items.DBInstance) < 100 || len(all) >= resp.TotalRecordCount {
			break
		}
	}

	// 并发补充每个 RDS 实例的购买容量（DescribeDBInstanceAttribute）与已用空间（DescribeResourceUsage）
	if len(all) > 0 {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for i := range all {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				dbID := all[idx].ResourceID
				extraMap := map[string]interface{}{}
				var totalGB float64

				// 1. 查询购买容量与存储类型
				if attrBody, _, aErr := callAliyunRPC("rds.aliyuncs.com", "2014-08-15", "DescribeDBInstanceAttribute", accessKey, secretKey, map[string]string{
					"DBInstanceId": dbID,
				}); aErr == nil {
					var attrResp struct {
						Items struct {
							DBInstanceAttribute []struct {
								DBInstanceStorage     int    `json:"DBInstanceStorage"`
								DBInstanceStorageType string `json:"DBInstanceStorageType"`
								DBInstanceCPU         string `json:"DBInstanceCPU"`
								DBInstanceMemory      int64  `json:"DBInstanceMemory"`
							} `json:"DBInstanceAttribute"`
						} `json:"Items"`
					}
					if json.Unmarshal(attrBody, &attrResp) == nil && len(attrResp.Items.DBInstanceAttribute) > 0 {
						attr := attrResp.Items.DBInstanceAttribute[0]
						if attr.DBInstanceStorage > 0 {
							totalGB = float64(attr.DBInstanceStorage)
							extraMap["storage_total_gb"] = totalGB
						}
						if attr.DBInstanceStorageType != "" {
							extraMap["storage_type"] = attr.DBInstanceStorageType
						}
						if attr.DBInstanceCPU != "" {
							extraMap["cpu"] = attr.DBInstanceCPU
						}
						if attr.DBInstanceMemory > 0 {
							extraMap["memory_mb"] = attr.DBInstanceMemory
						}
					}
				}

				// 2. 查询已使用空间（DiskUsed/DataSize/LogSize/BackupSize 单位为 Byte）
				if usageBody, _, uErr := callAliyunRPC("rds.aliyuncs.com", "2014-08-15", "DescribeResourceUsage", accessKey, secretKey, map[string]string{
					"DBInstanceId": dbID,
				}); uErr == nil {
					var usageResp struct {
						DiskUsed   int64 `json:"DiskUsed"`
						DataSize   int64 `json:"DataSize"`
						LogSize    int64 `json:"LogSize"`
						BackupSize int64 `json:"BackupSize"`
					}
					if json.Unmarshal(usageBody, &usageResp) == nil {
						const gb = 1024.0 * 1024.0 * 1024.0
						usedGB := float64(usageResp.DiskUsed) / gb
						dataGB := float64(usageResp.DataSize) / gb
						logGB := float64(usageResp.LogSize) / gb
						backupGB := float64(usageResp.BackupSize) / gb
						extraMap["storage_used_gb"] = float64(int(usedGB*100+0.5)) / 100
						extraMap["data_size_gb"] = float64(int(dataGB*100+0.5)) / 100
						extraMap["log_size_gb"] = float64(int(logGB*100+0.5)) / 100
						extraMap["backup_size_gb"] = float64(int(backupGB*100+0.5)) / 100
						if totalGB > 0 {
							freeGB := totalGB - usedGB
							if freeGB < 0 {
								freeGB = 0
							}
							pct := (usedGB / totalGB) * 100
							if pct > 100 {
								pct = 100
							}
							extraMap["storage_free_gb"] = float64(int(freeGB*100+0.5)) / 100
							extraMap["storage_use_pct"] = float64(int(pct*10+0.5)) / 10
						}
					}
				}

				if len(extraMap) > 0 {
					if b, mErr := json.Marshal(extraMap); mErr == nil {
						all[idx].Extra = string(b)
					}
				}
			}(i)
		}
		wg.Wait()
	}

	return all, nil
}

func scanAliyunRedis(account CloudAccount, accessKey, secretKey, region string) ([]CloudResource, error) {
	var all []CloudResource
	for page := 1; page <= 10; page++ {
		body, _, err := callAliyunRPC("r-kvstore.aliyuncs.com", "2015-01-01", "DescribeInstances", accessKey, secretKey, map[string]string{
			"RegionId":   region,
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		})
		if err != nil {
			return all, err
		}
		var resp struct {
			TotalCount int `json:"TotalCount"`
			Instances  struct {
				KVStoreInstance []struct {
					InstanceId       string `json:"InstanceId"`
					InstanceName     string `json:"InstanceName"`
					InstanceClass    string `json:"InstanceClass"`
					EngineVersion    string `json:"EngineVersion"`
					ConnectionDomain string `json:"ConnectionDomain"`
					Port             int    `json:"Port"`
					PrivateIp        string `json:"PrivateIp"`
					InstanceStatus   string `json:"InstanceStatus"`
					ChargeType       string `json:"ChargeType"`
					CreateTime       string `json:"CreateTime"`
					EndTime          string `json:"EndTime"`
					RegionId         string `json:"RegionId"`
					ZoneId           string `json:"ZoneId"`
					Capacity         int    `json:"Capacity"`
				} `json:"KVStoreInstance"`
			} `json:"Instances"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return all, err
		}
		for _, item := range resp.Instances.KVStoreInstance {
			name := item.InstanceName
			if name == "" {
				name = item.InstanceId
			}
			spec := item.InstanceClass
			if item.Capacity > 0 {
				if item.Capacity >= 1024 {
					spec = fmt.Sprintf("%s (%dGB)", item.InstanceClass, item.Capacity/1024)
				} else {
					spec = fmt.Sprintf("%s (%dMB)", item.InstanceClass, item.Capacity)
				}
			}
			endpoint := item.ConnectionDomain
			if endpoint != "" && item.Port > 0 {
				endpoint = fmt.Sprintf("%s:%d", endpoint, item.Port)
			}
			chargeType := normalizeChargeType(item.ChargeType)
			var expiredAt *time.Time
			if chargeType != "PostPaid" {
				expiredAt = parseCloudTime(item.EndTime)
			}
			all = append(all, CloudResource{
				AccountID:   account.ID,
				Provider:    "aliyun",
				ResourceID:  item.InstanceId,
				Name:        name,
				Type:        "redis",
				Category:    "redis",
				Region:      item.RegionId,
				Zone:        item.ZoneId,
				IP:          item.PrivateIp,
				PrivateIP:   item.PrivateIp,
				Endpoint:    endpoint,
				Status:      item.InstanceStatus,
				Spec:        spec,
				OSOrEngine:  "Redis " + item.EngineVersion,
				ChargeType:  chargeType,
				CreatedTime: parseCloudTime(item.CreateTime),
				ExpiredAt:   expiredAt,
			})
		}
		if len(resp.Instances.KVStoreInstance) < 100 || len(all) >= resp.TotalCount {
			break
		}
	}
	return all, nil
}

func scanAliyunSLB(account CloudAccount, accessKey, secretKey, region string) ([]CloudResource, error) {
	var all []CloudResource
	for page := 1; page <= 10; page++ {
		body, _, err := callAliyunRPC("slb.aliyuncs.com", "2014-05-15", "DescribeLoadBalancers", accessKey, secretKey, map[string]string{
			"RegionId":   region,
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		})
		if err != nil {
			return all, err
		}
		var resp struct {
			TotalCount    int `json:"TotalCount"`
			LoadBalancers struct {
				LoadBalancer []struct {
					LoadBalancerId     string `json:"LoadBalancerId"`
					LoadBalancerName   string `json:"LoadBalancerName"`
					Address            string `json:"Address"`
					AddressType        string `json:"AddressType"`
					LoadBalancerStatus string `json:"LoadBalancerStatus"`
					LoadBalancerSpec   string `json:"LoadBalancerSpec"`
					PayType            string `json:"PayType"`
					CreateTime         string `json:"CreateTime"`
					RegionId           string `json:"RegionId"`
					MasterZoneId       string `json:"MasterZoneId"`
				} `json:"LoadBalancer"`
			} `json:"LoadBalancers"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return all, err
		}
		for _, lb := range resp.LoadBalancers.LoadBalancer {
			name := lb.LoadBalancerName
			if name == "" {
				name = lb.LoadBalancerId
			}
			pubIP, privIP := "", ""
			if strings.EqualFold(lb.AddressType, "internet") {
				pubIP = lb.Address
			} else {
				privIP = lb.Address
			}
			all = append(all, CloudResource{
				AccountID:   account.ID,
				Provider:    "aliyun",
				ResourceID:  lb.LoadBalancerId,
				Name:        name,
				Type:        "slb",
				Category:    "slb",
				Region:      lb.RegionId,
				Zone:        lb.MasterZoneId,
				IP:          lb.Address,
				PublicIP:    pubIP,
				PrivateIP:   privIP,
				Status:      lb.LoadBalancerStatus,
				Spec:        lb.LoadBalancerSpec,
				OSOrEngine:  lb.AddressType,
				ChargeType:  normalizeChargeType(lb.PayType),
				CreatedTime: parseCloudTime(lb.CreateTime),
			})
		}
		if len(resp.LoadBalancers.LoadBalancer) < 100 || len(all) >= resp.TotalCount {
			break
		}
	}
	return all, nil
}

func scanAliyunOSS(account CloudAccount, accessKey, secretKey string) ([]CloudResource, error) {
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	stringToSign := fmt.Sprintf("GET\n\n\n%s\n/", dateStr)
	mac := hmac.New(sha1.New, []byte(secretKey))
	mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequest("GET", "https://oss-cn-hangzhou.aliyuncs.com/", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Date", dateStr)
	req.Header.Set("Authorization", fmt.Sprintf("OSS %s:%s", accessKey, signature))

	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OSS HTTP %d: %s", resp.StatusCode, string(body))
	}

	var parsed struct {
		Buckets struct {
			Bucket []struct {
				Name             string `xml:"Name"`
				Location         string `xml:"Location"`
				Region           string `xml:"Region"`
				CreationDate     string `xml:"CreationDate"`
				ExtranetEndpoint string `xml:"ExtranetEndpoint"`
				IntranetEndpoint string `xml:"IntranetEndpoint"`
				StorageClass     string `xml:"StorageClass"`
			} `xml:"Bucket"`
		} `xml:"Buckets"`
	}
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	var result []CloudResource
	for _, b := range parsed.Buckets.Bucket {
		reg := b.Region
		if reg == "" {
			reg = strings.TrimPrefix(b.Location, "oss-")
		}
		endpoint := b.ExtranetEndpoint
		if endpoint == "" && b.Location != "" {
			endpoint = fmt.Sprintf("%s.%s.aliyuncs.com", b.Name, b.Location)
		} else if endpoint != "" && !strings.HasPrefix(endpoint, b.Name+".") {
			endpoint = fmt.Sprintf("%s.%s", b.Name, endpoint)
		}
		extraBytes, _ := json.Marshal(map[string]string{
			"extranet_endpoint": b.ExtranetEndpoint,
			"intranet_endpoint": b.IntranetEndpoint,
			"storage_class":     b.StorageClass,
		})
		storageClass := b.StorageClass
		if storageClass == "" {
			storageClass = "Standard"
		}
		result = append(result, CloudResource{
			AccountID:   account.ID,
			Provider:    "aliyun",
			ResourceID:  "oss://" + b.Name,
			Name:        b.Name,
			Type:        "oss",
			Category:    "oss",
			Region:      reg,
			IP:          endpoint,
			Endpoint:    endpoint,
			Status:      "Active",
			Spec:        "OSS Bucket / " + storageClass,
			OSOrEngine:  storageClass,
			ChargeType:  "PostPaid",
			CreatedTime: parseCloudTime(b.CreationDate),
			Extra:       string(extraBytes),
		})
	}

	// 尝试附加查询阿里云 OSS 存储资源包（含真实到期时间）；若 RAM 无 BSS 权限则静默跳过
	if pkgs, err := scanAliyunOSSPackages(account, accessKey, secretKey); err == nil && len(pkgs) > 0 {
		result = append(result, pkgs...)
	}

	return result, nil
}

func scanAliyunOSSPackages(account CloudAccount, accessKey, secretKey string) ([]CloudResource, error) {
	body, _, err := callAliyunRPC("business.aliyuncs.com", "2017-12-14", "QueryResourcePackageInstances", accessKey, secretKey, map[string]string{
		"ProductCode": "oss",
		"PageNum":     "1",
		"PageSize":    "100",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Instances struct {
				Instance []struct {
					InstanceId      string `json:"InstanceId"`
					Region          string `json:"Region"`
					TotalAmount     string `json:"TotalAmount"`
					RemainingAmount string `json:"RemainingAmount"`
					TotalAmountUnit string `json:"TotalAmountUnit"`
					EffectiveTime   string `json:"EffectiveTime"`
					ExpiryTime      string `json:"ExpiryTime"`
					Status          string `json:"Status"`
					PackageType     string `json:"PackageType"`
				} `json:"Instance"`
			} `json:"Instances"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	var result []CloudResource
	for _, pkg := range resp.Data.Instances.Instance {
		if strings.EqualFold(pkg.Status, "Expired") && pkg.ExpiryTime == "" {
			continue
		}
		spec := fmt.Sprintf("资源包 %s%s (剩余 %s%s)", pkg.TotalAmount, pkg.TotalAmountUnit, pkg.RemainingAmount, pkg.TotalAmountUnit)
		result = append(result, CloudResource{
			AccountID:   account.ID,
			Provider:    "aliyun",
			ResourceID:  pkg.InstanceId,
			Name:        fmt.Sprintf("OSS资源包-%s", pkg.PackageType),
			Type:        "oss",
			Category:    "oss",
			Region:      pkg.Region,
			Status:      pkg.Status,
			Spec:        spec,
			OSOrEngine:  pkg.PackageType,
			ChargeType:  "PrePaid",
			CreatedTime: parseCloudTime(pkg.EffectiveTime),
			ExpiredAt:   parseCloudTime(pkg.ExpiryTime),
		})
	}
	return result, nil
}

func scanAliyunDomains(account CloudAccount, accessKey, secretKey string) ([]CloudResource, []string) {
	domainMap := make(map[string]CloudResource)
	var warnings []string

	// 1. 阿里云域名注册服务（含精准域名到期时间）
	for page := 1; page <= 20; page++ {
		body, _, err := callAliyunRPC("domain.aliyuncs.com", "2018-01-29", "QueryDomainList", accessKey, secretKey, map[string]string{
			"PageNum":  strconv.Itoa(page),
			"PageSize": "100",
		})
		if err != nil {
			if isPermissionError(err) {
				warnings = append(warnings, "域名注册服务(Domain)无只读权限，已跳过")
			} else {
				warnings = append(warnings, "域名注册服务同步失败: "+err.Error())
			}
			break
		}
		var resp struct {
			TotalItemNum int `json:"TotalItemNum"`
			Data         struct {
				Domain []struct {
					DomainName             string `json:"DomainName"`
					InstanceId             string `json:"InstanceId"`
					DomainStatus           string `json:"DomainStatus"`
					DomainType             string `json:"DomainType"`
					ProductId              string `json:"ProductId"`
					RegistrationDate       string `json:"RegistrationDate"`
					ExpirationDate         string `json:"ExpirationDate"`
					ExpirationDateLong     int64  `json:"ExpirationDateLong"`
					ExpirationCurrDateDiff int    `json:"ExpirationCurrDateDiff"`
					DomainAuditStatus      string `json:"DomainAuditStatus"`
				} `json:"Domain"`
			} `json:"Data"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			break
		}
		for _, d := range resp.Data.Domain {
			statusText := "正常"
			switch d.DomainStatus {
			case "1":
				statusText = "急需续费"
			case "2":
				statusText = "急需赎回"
			case "3":
				statusText = "正常"
			default:
				if d.DomainStatus != "" {
					statusText = d.DomainStatus
				}
			}
			var expiredAt *time.Time
			if d.ExpirationDateLong > 0 {
				t := time.UnixMilli(d.ExpirationDateLong)
				expiredAt = &t
			} else {
				expiredAt = parseCloudTime(d.ExpirationDate)
			}
			resID := d.InstanceId
			if resID == "" {
				resID = "domain:" + d.DomainName
			}
			domainMap[strings.ToLower(d.DomainName)] = CloudResource{
				AccountID:   account.ID,
				Provider:    "aliyun",
				ResourceID:  resID,
				Name:        d.DomainName,
				Type:        "domain",
				Category:    "domain",
				Region:      "global",
				IP:          d.DomainName,
				Endpoint:    d.DomainName,
				Status:      statusText,
				Spec:        fmt.Sprintf("万网域名 (%s)", d.DomainType),
				OSOrEngine:  d.DomainType,
				ChargeType:  "Domain",
				CreatedTime: parseCloudTime(d.RegistrationDate),
				ExpiredAt:   expiredAt,
			}
		}
		if len(resp.Data.Domain) < 100 || len(domainMap) >= resp.TotalItemNum {
			break
		}
	}

	// 2. 阿里云云解析 DNS（补充仅托管解析的域名 + 补充解析记录数）
	for page := 1; page <= 20; page++ {
		body, _, err := callAliyunRPC("alidns.aliyuncs.com", "2015-01-09", "DescribeDomains", accessKey, secretKey, map[string]string{
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		})
		if err != nil {
			if isPermissionError(err) && len(domainMap) == 0 {
				warnings = append(warnings, "云解析(AliDNS)无只读权限，已跳过")
			}
			break
		}
		var resp struct {
			TotalCount int `json:"TotalCount"`
			Domains    struct {
				Domain []struct {
					DomainId        string `json:"DomainId"`
					DomainName      string `json:"DomainName"`
					RecordCount     int    `json:"RecordCount"`
					VersionName     string `json:"VersionName"`
					InstanceExpired bool   `json:"InstanceExpired"`
					InstanceEndTime string `json:"InstanceEndTime"`
					CreateTime      string `json:"CreateTime"`
				} `json:"Domain"`
			} `json:"Domains"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			break
		}
		for _, d := range resp.Domains.Domain {
			key := strings.ToLower(d.DomainName)
			if existing, ok := domainMap[key]; ok {
				if d.RecordCount > 0 {
					existing.Spec = fmt.Sprintf("%s · DNS %d条记录", existing.Spec, d.RecordCount)
				}
				domainMap[key] = existing
				continue
			}
			status := "正常"
			if d.InstanceExpired {
				status = "DNS版本已过期"
			}
			ver := d.VersionName
			if ver == "" {
				ver = "云解析免费版"
			}
			domainMap[key] = CloudResource{
				AccountID:   account.ID,
				Provider:    "aliyun",
				ResourceID:  "dns:" + d.DomainName,
				Name:        d.DomainName,
				Type:        "domain",
				Category:    "domain",
				Region:      "global",
				IP:          d.DomainName,
				Endpoint:    d.DomainName,
				Status:      status,
				Spec:        fmt.Sprintf("%s · %d条解析", ver, d.RecordCount),
				OSOrEngine:  ver,
				ChargeType:  "Domain",
				CreatedTime: parseCloudTime(d.CreateTime),
				ExpiredAt:   parseCloudTime(d.InstanceEndTime),
			}
		}
		if len(resp.Domains.Domain) < 100 {
			break
		}
	}

	result := make([]CloudResource, 0, len(domainMap))
	for _, r := range domainMap {
		result = append(result, r)
	}
	return result, warnings
}

// scanAliyunSSLCertificates 扫描阿里云数字证书管理服务 (CAS) 中的 SSL 证书与准确到期时间
func scanAliyunSSLCertificates(account CloudAccount, accessKey, secretKey string) ([]CloudResource, []string) {
	var warnings []string
	certMap := make(map[string]CloudResource)

	for _, orderType := range []string{"CERT", "UPLOAD"} {
		for page := 1; page <= 5; page++ {
			body, _, err := callAliyunRPC("cas.aliyuncs.com", "2020-04-07", "ListUserCertificateOrder", accessKey, secretKey, map[string]string{
				"OrderType":   orderType,
				"CurrentPage": strconv.Itoa(page),
				"ShowSize":    "100",
			})
			if err != nil {
				if isPermissionError(err) {
					warnings = append(warnings, "SSL 证书服务(CAS)无只读权限，已跳过")
				}
				break
			}
			var resp struct {
				TotalCount           int `json:"TotalCount"`
				CertificateOrderList []struct {
					CertificateId int64  `json:"CertificateId"`
					InstanceId    string `json:"InstanceId"`
					Name          string `json:"Name"`
					CommonName    string `json:"CommonName"`
					Sans          string `json:"Sans"`
					Issuer        string `json:"Issuer"`
					CertType      string `json:"CertType"`
					Status        string `json:"Status"`
					StartDate     string `json:"StartDate"`
					EndDate       string `json:"EndDate"`
					CertStartTime int64  `json:"CertStartTime"`
					CertEndTime   int64  `json:"CertEndTime"`
				} `json:"CertificateOrderList"`
			}
			if json.Unmarshal(body, &resp) != nil {
				break
			}
			for _, item := range resp.CertificateOrderList {
				resID := item.InstanceId
				if resID == "" && item.CertificateId > 0 {
					resID = fmt.Sprintf("ssl:%d", item.CertificateId)
				}
				if resID == "" {
					resID = "ssl:" + firstNonEmpty(item.CommonName, item.Name)
				}
				var expAt *time.Time
				if item.CertEndTime > 0 {
					t := time.UnixMilli(item.CertEndTime)
					expAt = &t
				} else if item.EndDate != "" {
					expAt = parseCloudTime(item.EndDate)
				}
				var startAt *time.Time
				if item.CertStartTime > 0 {
					t := time.UnixMilli(item.CertStartTime)
					startAt = &t
				} else if item.StartDate != "" {
					startAt = parseCloudTime(item.StartDate)
				}
				displayName := firstNonEmpty(item.CommonName, item.Name, resID)
				status := firstNonEmpty(item.Status, "ISSUED")
				if strings.EqualFold(status, "ISSUED") || strings.EqualFold(status, "normal") {
					status = "Running"
				}
				spec := strings.TrimSpace(strings.Join([]string{item.CertType, item.Issuer}, " · "))
				if spec == "" || spec == "·" {
					spec = "SSL 证书"
				}
				certMap[resID] = CloudResource{
					AccountID:   account.ID,
					Provider:    "aliyun",
					ResourceID:  resID,
					Name:        displayName,
					Type:        "ssl",
					Category:    "ssl",
					Region:      "global",
					IP:          displayName,
					Endpoint:    firstNonEmpty(item.Sans, displayName),
					Status:      status,
					Spec:        spec,
					OSOrEngine:  firstNonEmpty(item.Issuer, orderType),
					ChargeType:  "SSL",
					CreatedTime: startAt,
					ExpiredAt:   expAt,
				}
			}
			if len(resp.CertificateOrderList) < 100 {
				break
			}
		}
	}

	result := make([]CloudResource, 0, len(certMap))
	for _, r := range certMap {
		result = append(result, r)
	}
	return result, warnings
}

func syncAliyunAccount(account CloudAccount, accessKey, secretKey string, scanAllRegions bool) (*CloudSyncResult, error) {
	regions, err := listAliyunRegions(accessKey, secretKey)
	if err != nil {
		return nil, fmt.Errorf("获取阿里云地域列表失败: %w", err)
	}

	targetRegions := regions
	preferredRegion := strings.TrimSpace(account.Region)
	if !scanAllRegions && preferredRegion != "" && !strings.EqualFold(preferredRegion, "all") {
		targetRegions = []string{preferredRegion}
	} else if preferredRegion != "" && !strings.EqualFold(preferredRegion, "all") {
		// 将账号默认地域置前，但仍全地域并发扫，避免遗漏其他区域资产
		ordered := []string{preferredRegion}
		for _, r := range regions {
			if r != preferredRegion {
				ordered = append(ordered, r)
			}
		}
		targetRegions = ordered
	}

	var mu sync.Mutex
	var allResources []CloudResource
	var warnings []string
	warnSeen := map[string]bool{}
	addWarning := func(w string) {
		if w == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if !warnSeen[w] {
			warnSeen[w] = true
			warnings = append(warnings, w)
		}
	}
	addResources := func(items []CloudResource) {
		if len(items) == 0 {
			return
		}
		mu.Lock()
		allResources = append(allResources, items...)
		mu.Unlock()
	}

	var wg sync.WaitGroup

	// 1. 全局资源并发扫描：OSS、域名(Domain + AliDNS)、SSL证书(CAS)
	wg.Add(3)
	go func() {
		defer wg.Done()
		items, err := scanAliyunOSS(account, accessKey, secretKey)
		if err != nil {
			if isPermissionError(err) {
				addWarning("OSS 对象存储无只读权限，已跳过")
			} else {
				addWarning("OSS 同步失败: " + err.Error())
			}
			return
		}
		addResources(items)
	}()
	go func() {
		defer wg.Done()
		items, warns := scanAliyunDomains(account, accessKey, secretKey)
		addResources(items)
		for _, w := range warns {
			addWarning(w)
		}
	}()
	go func() {
		defer wg.Done()
		items, warns := scanAliyunSSLCertificates(account, accessKey, secretKey)
		addResources(items)
		for _, w := range warns {
			addWarning(w)
		}
	}()

	// 2. 分地域并发扫描：ECS / RDS / Redis / SLB（控制并发度 8，避免触发 QPS 限流）
	sem := make(chan struct{}, 8)
	var permFlags sync.Map // 避免无权限产品在 30 个地域重复报 30 次错

	for _, reg := range targetRegions {
		wg.Add(1)
		go func(regionID string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			// ECS
			if _, denied := permFlags.Load("ecs"); !denied {
				if items, err := scanAliyunECS(account, accessKey, secretKey, regionID); err != nil {
					if isPermissionError(err) {
						permFlags.Store("ecs", true)
						addWarning("ECS 云服务器无只读权限，已跳过")
					}
				} else {
					addResources(items)
				}
			}

			// RDS
			if _, denied := permFlags.Load("rds"); !denied {
				if items, err := scanAliyunRDS(account, accessKey, secretKey, regionID); err != nil {
					if isPermissionError(err) {
						permFlags.Store("rds", true)
						addWarning("RDS 数据库无只读权限，已跳过")
					}
				} else {
					addResources(items)
				}
			}

			// Redis
			if _, denied := permFlags.Load("redis"); !denied {
				if items, err := scanAliyunRedis(account, accessKey, secretKey, regionID); err != nil {
					if isPermissionError(err) {
						permFlags.Store("redis", true)
						addWarning("Redis 数据库无只读权限，已跳过")
					}
				} else {
					addResources(items)
				}
			}

			// SLB
			if _, denied := permFlags.Load("slb"); !denied {
				if items, err := scanAliyunSLB(account, accessKey, secretKey, regionID); err != nil {
					if isPermissionError(err) {
						permFlags.Store("slb", true)
						addWarning("SLB 负载均衡无只读权限，已跳过")
					}
				} else {
					addResources(items)
				}
			}
		}(reg)
	}

	wg.Wait()

	counts := make(map[string]int)
	for i := range allResources {
		fillCloudResourceMeta(&allResources[i])
		counts[allResources[i].Category]++
	}

	return &CloudSyncResult{
		Resources:      allResources,
		ScannedRegions: len(targetRegions),
		CountsByType:   counts,
		Warnings:       warnings,
	}, nil
}

// ============================================================
// 腾讯云 OpenAPI (TC3-HMAC-SHA256 & COS XML) 纯 Go 实现
// ============================================================

func sha256Hex(s string) string {
	b := sha256.Sum256([]byte(s))
	return hex.EncodeToString(b[:])
}

func hmacSHA256Bytes(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	return mac.Sum(nil)
}

func callTencentTC3(service, host, version, action, region, secretID, secretKey string, payload map[string]interface{}) ([]byte, error) {
	if payload == nil {
		payload = map[string]interface{}{}
	}
	payloadBytes, _ := json.Marshal(payload)
	payloadStr := string(payloadBytes)

	timestamp := time.Now().UTC().Unix()
	date := time.Unix(timestamp, 0).UTC().Format("2006-01-02")

	canonicalHeaders := fmt.Sprintf("content-type:application/json; charset=utf-8\nhost:%s\nx-tc-action:%s\n", host, strings.ToLower(action))
	signedHeaders := "content-type;host;x-tc-action"
	canonicalRequest := fmt.Sprintf("POST\n/\n\n%s\n%s\n%s", canonicalHeaders, signedHeaders, sha256Hex(payloadStr))

	credentialScope := fmt.Sprintf("%s/%s/tc3_request", date, service)
	stringToSign := fmt.Sprintf("TC3-HMAC-SHA256\n%d\n%s\n%s", timestamp, credentialScope, sha256Hex(canonicalRequest))

	secretDate := hmacSHA256Bytes([]byte("TC3"+secretKey), date)
	secretService := hmacSHA256Bytes(secretDate, service)
	secretSigning := hmacSHA256Bytes(secretService, "tc3_request")
	signature := hex.EncodeToString(hmacSHA256Bytes(secretSigning, stringToSign))

	authHeader := fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", secretID, credentialScope, signedHeaders, signature)

	req, err := http.NewRequest("POST", "https://"+host, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Host", host)
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", version)
	req.Header.Set("X-TC-Timestamp", strconv.FormatInt(timestamp, 10))
	if region != "" {
		req.Header.Set("X-TC-Region", region)
	}

	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var errWrapper struct {
		Response struct {
			Error *struct {
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"Error"`
		} `json:"Response"`
	}
	_ = json.Unmarshal(body, &errWrapper)
	if errWrapper.Response.Error != nil {
		return body, fmt.Errorf("%s: %s", errWrapper.Response.Error.Code, errWrapper.Response.Error.Message)
	}
	return body, nil
}

func verifyTencentAKSK(secretID, secretKey string) (bool, string) {
	_, err := callTencentTC3("cvm", "cvm.tencentcloudapi.com", "2017-03-12", "DescribeRegions", "", secretID, secretKey, nil)
	if err != nil {
		return false, "腾讯云 API 签名校验失败: " + err.Error()
	}
	return true, "腾讯云 API 连通性与 TC3 签名验证成功，密钥状态良好！"
}

func scanTencentCOS(account CloudAccount, secretID, secretKey string) ([]CloudResource, error) {
	now := time.Now().UTC().Unix()
	keyTime := fmt.Sprintf("%d;%d", now-60, now+600)
	signKeyMac := hmac.New(sha1.New, []byte(secretKey))
	signKeyMac.Write([]byte(keyTime))
	signKey := hex.EncodeToString(signKeyMac.Sum(nil))

	httpString := "get\n/\n\nhost=service.cos.myqcloud.com\n"
	h := sha1.Sum([]byte(httpString))
	stringToSign := fmt.Sprintf("sha1\n%s\n%s\n", keyTime, hex.EncodeToString(h[:]))

	sigMac := hmac.New(sha1.New, []byte(signKey))
	sigMac.Write([]byte(stringToSign))
	signature := hex.EncodeToString(sigMac.Sum(nil))

	auth := fmt.Sprintf("q-sign-algorithm=sha1&q-ak=%s&q-sign-time=%s&q-key-time=%s&q-header-list=host&q-url-param-list=&q-signature=%s",
		secretID, keyTime, keyTime, signature)

	req, err := http.NewRequest("GET", "https://service.cos.myqcloud.com/", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Host", "service.cos.myqcloud.com")
	req.Header.Set("Authorization", auth)

	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("COS HTTP %d: %s", resp.StatusCode, string(body))
	}

	var parsed struct {
		Buckets struct {
			Bucket []struct {
				Name         string `xml:"Name"`
				Location     string `xml:"Location"`
				CreationDate string `xml:"CreationDate"`
			} `xml:"Bucket"`
		} `xml:"Buckets"`
	}
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	var result []CloudResource
	for _, b := range parsed.Buckets.Bucket {
		endpoint := fmt.Sprintf("%s.cos.%s.myqcloud.com", b.Name, b.Location)
		result = append(result, CloudResource{
			AccountID:   account.ID,
			Provider:    "tencent",
			ResourceID:  "cos://" + b.Name,
			Name:        b.Name,
			Type:        "oss",
			Category:    "oss",
			Region:      b.Location,
			IP:          endpoint,
			Endpoint:    endpoint,
			Status:      "Active",
			Spec:        "腾讯云 COS 存储桶",
			OSOrEngine:  "COS",
			ChargeType:  "PostPaid",
			CreatedTime: parseCloudTime(b.CreationDate),
		})
	}
	return result, nil
}

func scanTencentDomains(account CloudAccount, secretID, secretKey string) ([]CloudResource, []string) {
	domainMap := make(map[string]CloudResource)
	var warnings []string

	// 1. 腾讯云域名注册
	body, err := callTencentTC3("domain", "domain.tencentcloudapi.com", "2018-08-08", "DescribeDomainNameList", "", secretID, secretKey, map[string]interface{}{
		"Offset": 0,
		"Limit":  100,
	})
	if err != nil {
		if isPermissionError(err) {
			warnings = append(warnings, "腾讯云域名服务无只读权限，已跳过")
		}
	} else {
		var resp struct {
			Response struct {
				DomainSet []struct {
					DomainId       string `json:"DomainId"`
					DomainName     string `json:"DomainName"`
					BuyStatus      string `json:"BuyStatus"`
					CreationDate   string `json:"CreationDate"`
					ExpirationDate string `json:"ExpirationDate"`
					Tld            string `json:"Tld"`
				} `json:"DomainSet"`
			} `json:"Response"`
		}
		if json.Unmarshal(body, &resp) == nil {
			for _, d := range resp.Response.DomainSet {
				resID := d.DomainId
				if resID == "" {
					resID = "domain:" + d.DomainName
				}
				domainMap[strings.ToLower(d.DomainName)] = CloudResource{
					AccountID:   account.ID,
					Provider:    "tencent",
					ResourceID:  resID,
					Name:        d.DomainName,
					Type:        "domain",
					Category:    "domain",
					Region:      "global",
					IP:          d.DomainName,
					Endpoint:    d.DomainName,
					Status:      d.BuyStatus,
					Spec:        fmt.Sprintf("腾讯云域名 (.%s)", d.Tld),
					OSOrEngine:  d.Tld,
					ChargeType:  "Domain",
					CreatedTime: parseCloudTime(d.CreationDate),
					ExpiredAt:   parseCloudTime(d.ExpirationDate),
				}
			}
		}
	}

	// 2. DNSPod 解析域名补充
	body2, err2 := callTencentTC3("dnspod", "dnspod.tencentcloudapi.com", "2021-03-23", "DescribeDomainList", "", secretID, secretKey, map[string]interface{}{
		"Offset": 0,
		"Limit":  100,
	})
	if err2 == nil {
		var resp struct {
			Response struct {
				DomainList []struct {
					DomainId    uint64 `json:"DomainId"`
					Name        string `json:"Name"`
					Status      string `json:"Status"`
					GradeTitle  string `json:"GradeTitle"`
					RecordCount uint64 `json:"RecordCount"`
					CreatedOn   string `json:"CreatedOn"`
				} `json:"DomainList"`
			} `json:"Response"`
		}
		if json.Unmarshal(body2, &resp) == nil {
			for _, d := range resp.Response.DomainList {
				key := strings.ToLower(d.Name)
				if existing, ok := domainMap[key]; ok {
					existing.Spec = fmt.Sprintf("%s · DNSPod %d条记录", existing.Spec, d.RecordCount)
					domainMap[key] = existing
					continue
				}
				domainMap[key] = CloudResource{
					AccountID:   account.ID,
					Provider:    "tencent",
					ResourceID:  fmt.Sprintf("dnspod:%d", d.DomainId),
					Name:        d.Name,
					Type:        "domain",
					Category:    "domain",
					Region:      "global",
					IP:          d.Name,
					Endpoint:    d.Name,
					Status:      d.Status,
					Spec:        fmt.Sprintf("%s · %d条解析", d.GradeTitle, d.RecordCount),
					OSOrEngine:  d.GradeTitle,
					ChargeType:  "Domain",
					CreatedTime: parseCloudTime(d.CreatedOn),
				}
			}
		}
	}

	result := make([]CloudResource, 0, len(domainMap))
	for _, r := range domainMap {
		result = append(result, r)
	}
	return result, warnings
}

func syncTencentAccount(account CloudAccount, secretID, secretKey string, scanAllRegions bool) (*CloudSyncResult, error) {
	body, err := callTencentTC3("cvm", "cvm.tencentcloudapi.com", "2017-03-12", "DescribeRegions", "", secretID, secretKey, nil)
	if err != nil {
		return nil, fmt.Errorf("获取腾讯云地域列表失败: %w", err)
	}
	var regResp struct {
		Response struct {
			RegionSet []struct {
				Region      string `json:"Region"`
				RegionState string `json:"RegionState"`
			} `json:"RegionSet"`
		} `json:"Response"`
	}
	if err := json.Unmarshal(body, &regResp); err != nil {
		return nil, err
	}
	var regions []string
	for _, r := range regResp.Response.RegionSet {
		if r.Region != "" && r.RegionState == "AVAILABLE" {
			regions = append(regions, r.Region)
		}
	}
	preferredRegion := strings.TrimSpace(account.Region)
	if !scanAllRegions && preferredRegion != "" && !strings.EqualFold(preferredRegion, "all") {
		regions = []string{preferredRegion}
	}

	var mu sync.Mutex
	var allResources []CloudResource
	var warnings []string
	warnSeen := map[string]bool{}
	addWarning := func(w string) {
		mu.Lock()
		defer mu.Unlock()
		if w != "" && !warnSeen[w] {
			warnSeen[w] = true
			warnings = append(warnings, w)
		}
	}
	addResources := func(items []CloudResource) {
		if len(items) == 0 {
			return
		}
		mu.Lock()
		allResources = append(allResources, items...)
		mu.Unlock()
	}

	var wg sync.WaitGroup
	// COS & Domain 全局扫描
	wg.Add(2)
	go func() {
		defer wg.Done()
		items, err := scanTencentCOS(account, secretID, secretKey)
		if err != nil {
			addWarning("COS 对象存储同步失败: " + err.Error())
			return
		}
		addResources(items)
	}()
	go func() {
		defer wg.Done()
		items, warns := scanTencentDomains(account, secretID, secretKey)
		addResources(items)
		for _, w := range warns {
			addWarning(w)
		}
	}()

	// 分地域扫描 CVM / CDB / Redis / CLB
	sem := make(chan struct{}, 6)
	for _, reg := range regions {
		wg.Add(1)
		go func(regionID string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			// CVM (ECS)
			if b, err := callTencentTC3("cvm", "cvm.tencentcloudapi.com", "2017-03-12", "DescribeInstances", regionID, secretID, secretKey, map[string]interface{}{"Limit": 100}); err == nil {
				var r struct {
					Response struct {
						InstanceSet []struct {
							InstanceId         string   `json:"InstanceId"`
							InstanceName       string   `json:"InstanceName"`
							InstanceType       string   `json:"InstanceType"`
							CPU                int      `json:"CPU"`
							Memory             int      `json:"Memory"`
							OsName             string   `json:"OsName"`
							InstanceState      string   `json:"InstanceState"`
							InstanceChargeType string   `json:"InstanceChargeType"`
							CreatedTime        string   `json:"CreatedTime"`
							ExpiredTime        string   `json:"ExpiredTime"`
							PrivateIpAddresses []string `json:"PrivateIpAddresses"`
							PublicIpAddresses  []string `json:"PublicIpAddresses"`
							Placement          struct {
								Zone string `json:"Zone"`
							} `json:"Placement"`
						} `json:"InstanceSet"`
					} `json:"Response"`
				}
				if json.Unmarshal(b, &r) == nil {
					var items []CloudResource
					for _, inst := range r.Response.InstanceSet {
						pubIP, privIP := "", ""
						if len(inst.PublicIpAddresses) > 0 {
							pubIP = inst.PublicIpAddresses[0]
						}
						if len(inst.PrivateIpAddresses) > 0 {
							privIP = inst.PrivateIpAddresses[0]
						}
						mainIP := pubIP
						if mainIP == "" {
							mainIP = privIP
						}
						ct := normalizeChargeType(inst.InstanceChargeType)
						var exp *time.Time
						if ct != "PostPaid" {
							exp = parseCloudTime(inst.ExpiredTime)
						}
						items = append(items, CloudResource{
							AccountID:   account.ID,
							Provider:    "tencent",
							ResourceID:  inst.InstanceId,
							Name:        inst.InstanceName,
							Type:        "ecs",
							Category:    "ecs",
							Region:      regionID,
							Zone:        inst.Placement.Zone,
							IP:          mainIP,
							PublicIP:    pubIP,
							PrivateIP:   privIP,
							Status:      inst.InstanceState,
							Spec:        fmt.Sprintf("%s (%d核%dG)", inst.InstanceType, inst.CPU, inst.Memory),
							OSOrEngine:  inst.OsName,
							ChargeType:  ct,
							CreatedTime: parseCloudTime(inst.CreatedTime),
							ExpiredAt:   exp,
						})
					}
					addResources(items)
				}
			}

			// CDB (RDS)
			if b, err := callTencentTC3("cdb", "cdb.tencentcloudapi.com", "2017-03-20", "DescribeDBInstances", regionID, secretID, secretKey, map[string]interface{}{"Limit": 100}); err == nil {
				var r struct {
					Response struct {
						Items []struct {
							InstanceId    string `json:"InstanceId"`
							InstanceName  string `json:"InstanceName"`
							EngineVersion string `json:"EngineVersion"`
							Vip           string `json:"Vip"`
							Vport         int    `json:"Vport"`
							Memory        int    `json:"Memory"`
							Volume        int    `json:"Volume"`
							Status        int    `json:"Status"`
							PayType       int    `json:"PayType"`
							Zone          string `json:"Zone"`
							CreateTime    string `json:"CreateTime"`
							DeadlineTime  string `json:"DeadlineTime"`
						} `json:"Items"`
					} `json:"Response"`
				}
				if json.Unmarshal(b, &r) == nil {
					var items []CloudResource
					for _, db := range r.Response.Items {
						ct := "PrePaid"
						if db.PayType == 1 {
							ct = "PostPaid"
						}
						var exp *time.Time
						if ct != "PostPaid" {
							exp = parseCloudTime(db.DeadlineTime)
						}
						ep := db.Vip
						if ep != "" && db.Vport > 0 {
							ep = fmt.Sprintf("%s:%d", db.Vip, db.Vport)
						}
						statusStr := "Running"
						if db.Status != 1 {
							statusStr = fmt.Sprintf("Status(%d)", db.Status)
						}
						items = append(items, CloudResource{
							AccountID:   account.ID,
							Provider:    "tencent",
							ResourceID:  db.InstanceId,
							Name:        db.InstanceName,
							Type:        "rds",
							Category:    "rds",
							Region:      regionID,
							Zone:        db.Zone,
							IP:          db.Vip,
							PrivateIP:   db.Vip,
							Endpoint:    ep,
							Status:      statusStr,
							Spec:        fmt.Sprintf("%dMB内存 / %dGB存储", db.Memory, db.Volume),
							OSOrEngine:  "MySQL " + db.EngineVersion,
							ChargeType:  ct,
							CreatedTime: parseCloudTime(db.CreateTime),
							ExpiredAt:   exp,
						})
					}
					addResources(items)
				}
			}

			// Redis
			if b, err := callTencentTC3("redis", "redis.tencentcloudapi.com", "2018-04-12", "DescribeInstances", regionID, secretID, secretKey, map[string]interface{}{"Limit": 100}); err == nil {
				var r struct {
					Response struct {
						InstanceSet []struct {
							InstanceId   string  `json:"InstanceId"`
							InstanceName string  `json:"InstanceName"`
							WanIp        string  `json:"WanIp"`
							Port         int     `json:"Port"`
							Size         float64 `json:"Size"`
							Engine       string  `json:"Engine"`
							Status       int     `json:"Status"`
							BillingMode  int     `json:"BillingMode"`
							Createtime   string  `json:"Createtime"`
							DeadlineTime string  `json:"DeadlineTime"`
						} `json:"InstanceSet"`
					} `json:"Response"`
				}
				if json.Unmarshal(b, &r) == nil {
					var items []CloudResource
					for _, rd := range r.Response.InstanceSet {
						ct := "PostPaid"
						if rd.BillingMode == 1 {
							ct = "PrePaid"
						}
						var exp *time.Time
						if ct != "PostPaid" {
							exp = parseCloudTime(rd.DeadlineTime)
						}
						ep := rd.WanIp
						if ep != "" && rd.Port > 0 {
							ep = fmt.Sprintf("%s:%d", rd.WanIp, rd.Port)
						}
						items = append(items, CloudResource{
							AccountID:   account.ID,
							Provider:    "tencent",
							ResourceID:  rd.InstanceId,
							Name:        rd.InstanceName,
							Type:        "redis",
							Category:    "redis",
							Region:      regionID,
							IP:          rd.WanIp,
							Endpoint:    ep,
							Status:      "Running",
							Spec:        fmt.Sprintf("%.0fMB", rd.Size),
							OSOrEngine:  rd.Engine,
							ChargeType:  ct,
							CreatedTime: parseCloudTime(rd.Createtime),
							ExpiredAt:   exp,
						})
					}
					addResources(items)
				}
			}

			// CLB (SLB)
			if b, err := callTencentTC3("clb", "clb.tencentcloudapi.com", "2018-03-17", "DescribeLoadBalancers", regionID, secretID, secretKey, map[string]interface{}{"Limit": 100}); err == nil {
				var r struct {
					Response struct {
						LoadBalancerSet []struct {
							LoadBalancerId   string   `json:"LoadBalancerId"`
							LoadBalancerName string   `json:"LoadBalancerName"`
							LoadBalancerType string   `json:"LoadBalancerType"`
							LoadBalancerVips []string `json:"LoadBalancerVips"`
							ChargeType       string   `json:"ChargeType"`
							CreateTime       string   `json:"CreateTime"`
						} `json:"LoadBalancerSet"`
					} `json:"Response"`
				}
				if json.Unmarshal(b, &r) == nil {
					var items []CloudResource
					for _, lb := range r.Response.LoadBalancerSet {
						vip := ""
						if len(lb.LoadBalancerVips) > 0 {
							vip = lb.LoadBalancerVips[0]
						}
						items = append(items, CloudResource{
							AccountID:   account.ID,
							Provider:    "tencent",
							ResourceID:  lb.LoadBalancerId,
							Name:        lb.LoadBalancerName,
							Type:        "slb",
							Category:    "slb",
							Region:      regionID,
							IP:          vip,
							Status:      "Active",
							Spec:        "CLB " + lb.LoadBalancerType,
							OSOrEngine:  lb.LoadBalancerType,
							ChargeType:  normalizeChargeType(lb.ChargeType),
							CreatedTime: parseCloudTime(lb.CreateTime),
						})
					}
					addResources(items)
				}
			}
		}(reg)
	}

	wg.Wait()

	counts := make(map[string]int)
	for i := range allResources {
		fillCloudResourceMeta(&allResources[i])
		counts[allResources[i].Category]++
	}

	return &CloudSyncResult{
		Resources:      allResources,
		ScannedRegions: len(regions),
		CountsByType:   counts,
		Warnings:       warnings,
	}, nil
}
