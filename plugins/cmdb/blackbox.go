package cmdb

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// BlackboxTarget 黑盒业务拨测目标（HTTP/HTTPS 接口、状态码/关键字断言、TLS 证书、TCP 端口）
type BlackboxTarget struct {
	BaseModel
	Name            string     `gorm:"size:128" json:"name"`
	Type            string     `gorm:"size:16;default:http" json:"type"` // http | tcp
	Target          string     `gorm:"size:512" json:"target"`           // URL 或 host:port
	Method          string     `gorm:"size:16;default:GET" json:"method"`
	ExpectedCode    int        `gorm:"default:200" json:"expected_code"`
	Keyword         string     `gorm:"size:128" json:"keyword"`
	TimeoutSec      int        `gorm:"default:8" json:"timeout_sec"`
	IntervalSec     int        `gorm:"default:60" json:"interval_sec"`
	Enabled         bool       `gorm:"default:true" json:"enabled"`
	GroupName       string     `gorm:"size:64" json:"group_name"`
	LastStatus      string     `gorm:"size:16" json:"last_status"` // up | down | ""
	LastStatusCode  int        `json:"last_status_code"`
	LastLatencyMs   int64      `json:"last_latency_ms"`
	LastCertDays    *int       `json:"last_cert_days,omitempty"`
	LastError       string     `gorm:"size:512" json:"last_error"`
	LastCheckedAt   *time.Time `json:"last_checked_at,omitempty"`
	ConsecutiveFail int        `json:"consecutive_fail"`
}

// BlackboxResult 单次拨测历史记录
type BlackboxResult struct {
	BaseModel
	TargetID   string    `gorm:"size:36;index" json:"target_id"`
	Status     string    `gorm:"size:16" json:"status"` // up | down
	StatusCode int       `json:"status_code"`
	LatencyMs  int64     `json:"latency_ms"`
	CertDays   *int      `json:"cert_days,omitempty"`
	Error      string    `gorm:"size:512" json:"error"`
	CheckedAt  time.Time `gorm:"index" json:"checked_at"`
}

func probeBlackboxTarget(t BlackboxTarget) BlackboxResult {
	now := time.Now()
	timeout := time.Duration(t.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	res := BlackboxResult{
		TargetID:  t.ID,
		Status:    "down",
		CheckedAt: now,
	}

	targetStr := strings.TrimSpace(t.Target)
	start := time.Now()

	if strings.EqualFold(t.Type, "tcp") {
		conn, err := net.DialTimeout("tcp", targetStr, timeout)
		res.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		_ = conn.Close()
		res.Status = "up"
		return res
	}

	// HTTP / HTTPS 拨测
	if !strings.HasPrefix(targetStr, "http://") && !strings.HasPrefix(targetStr, "https://") {
		targetStr = "https://" + targetStr
	}
	method := strings.ToUpper(strings.TrimSpace(t.Method))
	if method == "" {
		method = "GET"
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
	req, err := http.NewRequest(method, targetStr, nil)
	if err != nil {
		res.Error = "构造请求失败: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "LazyOps-Blackbox-Probe/1.0")

	resp, err := client.Do(req)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()

	res.StatusCode = resp.StatusCode
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		days := int(time.Until(resp.TLS.PeerCertificates[0].NotAfter).Hours() / 24)
		res.CertDays = &days
	}

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	expected := t.ExpectedCode
	if expected <= 0 {
		expected = 200
	}
	if resp.StatusCode != expected {
		res.Error = fmt.Sprintf("状态码不符：期望 %d，实际 %d", expected, resp.StatusCode)
		return res
	}
	if kw := strings.TrimSpace(t.Keyword); kw != "" {
		if !strings.Contains(string(bodyBytes), kw) {
			res.Error = fmt.Sprintf("响应体未包含预期关键字 [%s]", kw)
			return res
		}
	}

	res.Status = "up"
	return res
}

func (h *HostHandler) runAndSaveBlackboxProbe(target BlackboxTarget) BlackboxResult {
	res := probeBlackboxTarget(target)
	_ = h.db.Create(&res).Error

	consec := 0
	if res.Status != "up" {
		consec = target.ConsecutiveFail + 1
	}
	_ = h.db.Model(&BlackboxTarget{}).Where("id = ?", target.ID).Updates(map[string]interface{}{
		"last_status":      res.Status,
		"last_status_code": res.StatusCode,
		"last_latency_ms":  res.LatencyMs,
		"last_cert_days":   res.CertDays,
		"last_error":       res.Error,
		"last_checked_at":  &res.CheckedAt,
		"consecutive_fail": consec,
	}).Error

	// 清理 7 天前历史记录
	_ = h.db.Where("target_id = ? AND checked_at < ?", target.ID, time.Now().AddDate(0, 0, -7)).Delete(&BlackboxResult{}).Error
	return res
}

func (h *HostHandler) runEnabledBlackboxProbesBackground() {
	var targets []BlackboxTarget
	if err := h.db.Where("enabled = ?", true).Find(&targets).Error; err != nil || len(targets) == 0 {
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	now := time.Now()
	for _, t := range targets {
		interval := time.Duration(t.IntervalSec) * time.Second
		if interval < 30*time.Second {
			interval = 60 * time.Second
		}
		if t.LastCheckedAt != nil && now.Sub(*t.LastCheckedAt) < interval {
			continue
		}
		wg.Add(1)
		go func(item BlackboxTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			h.runAndSaveBlackboxProbe(item)
		}(t)
	}
	wg.Wait()
}

// ListBlackboxTargets 列出拨测目标及汇总统计
func (h *HostHandler) ListBlackboxTargets(c *gin.Context) {
	var targets []BlackboxTarget
	if err := h.db.Order("created_at DESC").Find(&targets).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	upCnt, downCnt := 0, 0
	var totalLat int64
	latCnt := 0
	for _, t := range targets {
		if t.LastStatus == "up" {
			upCnt++
		} else if t.LastStatus == "down" {
			downCnt++
		}
		if t.LastLatencyMs > 0 {
			totalLat += t.LastLatencyMs
			latCnt++
		}
	}
	avgLat := int64(0)
	if latCnt > 0 {
		avgLat = totalLat / int64(latCnt)
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"list": targets,
			"summary": gin.H{
				"total":          len(targets),
				"up":             upCnt,
				"down":           downCnt,
				"avg_latency_ms": avgLat,
			},
		},
	})
}

func (h *HostHandler) CreateBlackboxTarget(c *gin.Context) {
	var req BlackboxTarget
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	req.Target = strings.TrimSpace(req.Target)
	req.Name = firstNonEmpty(strings.TrimSpace(req.Name), req.Target)
	if req.Target == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "拨测目标不能为空"})
		return
	}
	if req.Type == "" {
		req.Type = "http"
	}
	if req.Method == "" {
		req.Method = "GET"
	}
	if req.ExpectedCode <= 0 {
		req.ExpectedCode = 200
	}
	if req.TimeoutSec <= 0 {
		req.TimeoutSec = 8
	}
	if req.IntervalSec <= 0 {
		req.IntervalSec = 60
	}
	if err := h.db.Create(&req).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	res := h.runAndSaveBlackboxProbe(req)
	req.LastStatus = res.Status
	req.LastStatusCode = res.StatusCode
	req.LastLatencyMs = res.LatencyMs
	req.LastCertDays = res.CertDays
	req.LastError = res.Error
	req.LastCheckedAt = &res.CheckedAt
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": req, "message": "拨测任务已创建并完成首次探测"})
}

func (h *HostHandler) UpdateBlackboxTarget(c *gin.Context) {
	id := c.Param("id")
	var req BlackboxTarget
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	updates := map[string]interface{}{
		"name":          firstNonEmpty(strings.TrimSpace(req.Name), strings.TrimSpace(req.Target)),
		"type":          firstNonEmpty(strings.TrimSpace(req.Type), "http"),
		"target":        strings.TrimSpace(req.Target),
		"method":        firstNonEmpty(strings.TrimSpace(req.Method), "GET"),
		"expected_code": req.ExpectedCode,
		"keyword":       strings.TrimSpace(req.Keyword),
		"timeout_sec":   req.TimeoutSec,
		"interval_sec":  req.IntervalSec,
		"enabled":       req.Enabled,
		"group_name":    strings.TrimSpace(req.GroupName),
	}
	if err := h.db.Model(&BlackboxTarget{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

func (h *HostHandler) DeleteBlackboxTarget(c *gin.Context) {
	id := c.Param("id")
	_ = h.db.Where("target_id = ?", id).Delete(&BlackboxResult{}).Error
	if err := h.db.Delete(&BlackboxTarget{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

func (h *HostHandler) RunBlackboxTargetNow(c *gin.Context) {
	id := c.Param("id")
	var target BlackboxTarget
	if err := h.db.First(&target, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "拨测目标不存在"})
		return
	}
	res := h.runAndSaveBlackboxProbe(target)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"data":    res,
		"message": fmt.Sprintf("拨测完成：状态 %s，耗时 %dms", strings.ToUpper(res.Status), res.LatencyMs),
	})
}

func (h *HostHandler) ListBlackboxResults(c *gin.Context) {
	id := c.Param("id")
	var list []BlackboxResult
	if err := h.db.Where("target_id = ?", id).Order("checked_at DESC").Limit(50).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": list})
}
