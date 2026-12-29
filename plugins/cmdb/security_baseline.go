package cmdb

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type securityFinding struct {
	Level      string `json:"level"` // high | medium | low | ok
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	Suggestion string `json:"suggestion"`
}

type hostSecurityAuditReport struct {
	HostID          string            `json:"host_id"`
	HostName        string            `json:"host_name"`
	HostIP          string            `json:"host_ip"`
	Success         bool              `json:"success"`
	Error           string            `json:"error,omitempty"`
	Score           int               `json:"score"`
	Grade           string            `json:"grade"` // A | B | C | D
	SSHBruteCount   int               `json:"ssh_brute_count"`
	TopBruteIPs     []string          `json:"top_brute_ips"`
	UID0Accounts    []string          `json:"uid0_accounts"`
	ExposedPorts    []string          `json:"exposed_ports"`
	CrontabLines    []string          `json:"crontab_lines"`
	PasswordAuth    string            `json:"password_auth"`
	PermitRootLogin string            `json:"permit_root_login"`
	Findings        []securityFinding `json:"findings"`
	CheckedAt       string            `json:"checked_at"`
	DurationMs      int64             `json:"duration_ms"`
}

func (h *HostHandler) auditSingleHostSecurity(host Host) hostSecurityAuditReport {
	rep := hostSecurityAuditReport{
		HostID:    host.ID,
		HostName:  host.Name,
		HostIP:    host.IP,
		Score:     100,
		Grade:     "A",
		CheckedAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	const sep = "===LAZY_SEC_AUDIT==="
	script := `sh -c '
echo "` + sep + `UID0"
awk -F: "\$3==0 {print \$1}" /etc/passwd 2>/dev/null || true
echo "` + sep + `SSHD"
grep -iE "^[[:space:]]*(PasswordAuthentication|PermitRootLogin)[[:space:]]+" /etc/ssh/sshd_config 2>/dev/null | tail -n 10 || true
echo "` + sep + `BRUTE"
LOGF=""
if [ -r /var/log/secure ]; then LOGF=/var/log/secure; elif [ -r /var/log/auth.log ]; then LOGF=/var/log/auth.log; fi
if [ -n "$LOGF" ]; then
  grep -i "Failed password" "$LOGF" 2>/dev/null | tail -n 2000 | wc -l
  grep -i "Failed password" "$LOGF" 2>/dev/null | tail -n 2000 | grep -oE "([0-9]{1,3}\.){3}[0-9]{1,3}" | sort | uniq -c | sort -nr | head -n 5
else
  echo 0
fi
echo "` + sep + `EXPOSED"
(ss -tln 2>/dev/null || netstat -tln 2>/dev/null) | awk "/(0\.0\.0\.0|:::|\*):(3306|6379|27017|9200|11211|5432|2375)([^0-9]|$)/ {print \$4}" | sort -u
echo "` + sep + `CRON"
(crontab -l 2>/dev/null; ls -1 /etc/cron.d/ 2>/dev/null | sed "s|^|/etc/cron.d/|") | grep -v "^#" | grep -v "^$" | head -n 15
'`

	res := h.execSingleHost(host, script, 20*time.Second)
	rep.DurationMs = res.DurationMs
	if res.Status != "success" {
		rep.Error = firstNonEmpty(res.Error, res.Stderr, "SSH 连接失败")
		rep.Score = 0
		rep.Grade = "D"
		return rep
	}
	rep.Success = true

	sec := map[string]string{}
	for _, p := range strings.Split(res.Stdout, sep) {
		p = strings.TrimLeft(p, "\r\n")
		if p == "" {
			continue
		}
		idx := strings.IndexByte(p, '\n')
		if idx < 0 {
			continue
		}
		sec[strings.TrimSpace(p[:idx])] = strings.TrimSpace(p[idx+1:])
	}

	// 1. UID=0 账号检查
	for _, line := range strings.Split(sec["UID0"], "\n") {
		if u := strings.TrimSpace(line); u != "" {
			rep.UID0Accounts = append(rep.UID0Accounts, u)
		}
	}
	if len(rep.UID0Accounts) > 1 {
		rep.Score -= 25
		rep.Findings = append(rep.Findings, securityFinding{
			Level:      "high",
			Title:      "发现非 root 的 UID=0 超级权限账号",
			Detail:     "UID=0 账号列表：" + strings.Join(rep.UID0Accounts, ", "),
			Suggestion: "请立即核查是否存在后门账号，及时禁用或删除非授权 UID=0 用户。",
		})
	}

	// 2. SSH 配置检查
	for _, line := range strings.Split(sec["SSHD"], "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			k := strings.ToLower(fields[0])
			v := strings.ToLower(fields[1])
			if k == "passwordauthentication" {
				rep.PasswordAuth = v
			} else if k == "permitrootlogin" {
				rep.PermitRootLogin = v
			}
		}
	}
	if rep.PasswordAuth == "yes" {
		rep.Score -= 10
		rep.Findings = append(rep.Findings, securityFinding{
			Level:      "medium",
			Title:      "SSH 允许密码登录 (PasswordAuthentication yes)",
			Detail:     "开启密码登录容易遭受公网暴力破解攻击",
			Suggestion: "建议在确认密钥登录可用后，设置 PasswordAuthentication no 并重载 sshd。",
		})
	}

	// 3. SSH 爆破尝试统计
	bruteLines := strings.Split(sec["BRUTE"], "\n")
	if len(bruteLines) > 0 {
		rep.SSHBruteCount, _ = strconv.Atoi(strings.TrimSpace(bruteLines[0]))
		for _, bl := range bruteLines[1:] {
			if t := strings.TrimSpace(bl); t != "" {
				rep.TopBruteIPs = append(rep.TopBruteIPs, t)
			}
		}
	}
	if rep.SSHBruteCount >= 100 {
		rep.Score -= 15
		rep.Findings = append(rep.Findings, securityFinding{
			Level:      "high",
			Title:      fmt.Sprintf("检测到高频 SSH 暴力破解尝试（%d 次）", rep.SSHBruteCount),
			Detail:     "攻击来源 Top IP：" + strings.Join(rep.TopBruteIPs, "；"),
			Suggestion: "建议在云安全组限制 SSH 源 IP 白名单，或部署 fail2ban / 禁用密码登录。",
		})
	} else if rep.SSHBruteCount >= 20 {
		rep.Score -= 5
		rep.Findings = append(rep.Findings, securityFinding{
			Level:      "low",
			Title:      fmt.Sprintf("存在少量 SSH 登录失败记录（%d 次）", rep.SSHBruteCount),
			Detail:     "Top IP：" + strings.Join(rep.TopBruteIPs, "；"),
			Suggestion: "建议关注安全组策略并定期轮换密钥。",
		})
	}

	// 4. 高危中间件端口对全网暴露
	for _, line := range strings.Split(sec["EXPOSED"], "\n") {
		if t := strings.TrimSpace(line); t != "" {
			rep.ExposedPorts = append(rep.ExposedPorts, t)
		}
	}
	if len(rep.ExposedPorts) > 0 {
		rep.Score -= 25
		rep.Findings = append(rep.Findings, securityFinding{
			Level:      "high",
			Title:      fmt.Sprintf("高危数据库/中间件端口监听在 0.0.0.0 (%d 处)", len(rep.ExposedPorts)),
			Detail:     "监听地址：" + strings.Join(rep.ExposedPorts, ", "),
			Suggestion: "请核查云安全组是否已拦截公网访问，建议将 MySQL/Redis/MongoDB/Docker API 绑定到 127.0.0.1 或内网 IP。",
		})
	}

	// 5. 计划任务检查
	for _, line := range strings.Split(sec["CRON"], "\n") {
		if t := strings.TrimSpace(line); t != "" {
			rep.CrontabLines = append(rep.CrontabLines, t)
			low := strings.ToLower(t)
			if strings.Contains(low, "curl ") || strings.Contains(low, "wget ") || strings.Contains(low, "base64") {
				rep.Score -= 20
				rep.Findings = append(rep.Findings, securityFinding{
					Level:      "high",
					Title:      "发现可疑定时任务（含 curl/wget/base64）",
					Detail:     t,
					Suggestion: "请立即核查该 crontab 是否为合法业务任务，谨防挖矿木马持久化。",
				})
			}
		}
	}

	if rep.Score < 0 {
		rep.Score = 0
	}
	switch {
	case rep.Score >= 90:
		rep.Grade = "A"
	case rep.Score >= 75:
		rep.Grade = "B"
	case rep.Score >= 60:
		rep.Grade = "C"
	default:
		rep.Grade = "D"
	}
	if len(rep.Findings) == 0 {
		rep.Findings = append(rep.Findings, securityFinding{
			Level:      "ok",
			Title:      "核心安全基线检测全部通过",
			Detail:     "未发现异常 UID=0 账号、高频 SSH 爆破、可疑计划任务或高危全网监听端口。",
			Suggestion: "保持定期巡检与安全组最小权限原则。",
		})
	}
	return rep
}

// SecurityAuditHosts 批量或单机执行 Linux 安全基线与防入侵体检
func (h *HostHandler) SecurityAuditHosts(c *gin.Context) {
	var req struct {
		HostIDs []string `json:"host_ids"`
	}
	_ = c.ShouldBindJSON(&req)

	var hosts []Host
	q := h.db.Preload("Credential").Order("name ASC")
	if len(req.HostIDs) > 0 {
		q = q.Where("id IN ?", req.HostIDs)
	} else {
		q = q.Where("status = 1")
	}
	if err := q.Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(hosts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "暂无可体检的在线主机"})
		return
	}

	reports := make([]hostSecurityAuditReport, len(hosts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, host := range hosts {
		wg.Add(1)
		go func(idx int, target Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			reports[idx] = h.auditSingleHostSecurity(target)
		}(i, host)
	}
	wg.Wait()

	highRiskHosts := 0
	totalScore := 0
	okCnt := 0
	for _, r := range reports {
		if r.Success {
			okCnt++
			totalScore += r.Score
		}
		for _, f := range r.Findings {
			if f.Level == "high" {
				highRiskHosts++
				break
			}
		}
	}
	avgScore := 0
	if okCnt > 0 {
		avgScore = totalScore / okCnt
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"total_hosts":     len(reports),
			"scanned_hosts":   okCnt,
			"high_risk_hosts": highRiskHosts,
			"avg_score":       avgScore,
			"reports":         reports,
		},
		"message": fmt.Sprintf("安全基线体检完成：扫描 %d 台主机，平均安全分 %d，高危风险主机 %d 台", okCnt, avgScore, highRiskHosts),
	})
}
