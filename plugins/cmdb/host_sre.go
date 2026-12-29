package cmdb

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// GetHostSRESnapshot 免 Agent 通过已有 SSH 连接一次性采集主机一秒排障快照：
// 系统概览（负载/运行时间/内存/僵尸进程）、Top 10 CPU/内存进程、磁盘挂载、监听端口、最近系统报错日志
func (h *HostHandler) GetHostSRESnapshot(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	const sep = "===LAZY_SRE_SEC==="
	script := `sh -c '
echo "` + sep + `SUMMARY"
uname -sr 2>/dev/null || true
echo "__UPTIME__"
uptime 2>/dev/null || true
echo "__MEM__"
awk '/^MemTotal:/{t=$2} /^MemAvailable:/{a=$2} /^MemFree:/{f=$2} /^Buffers:/{b=$2} /^Cached:/{c=$2} /^SReclaimable:/{r=$2} END{if(t>0){avail=(a>0)?a:(f+b+c+r); used=t-avail; if(used<0) used=0; printf "%.0f|%.0f|%.0f\n", t/1024, used/1024, avail/1024}}' /proc/meminfo 2>/dev/null || free -m 2>/dev/null | awk "/^Mem:/{printf \"%s|%s|%s\n\", \$2, \$3, \$7}" || true
echo "__ZOMBIE__"
ps -eo stat= 2>/dev/null | grep -c "^Z" || echo 0
echo "` + sep + `TOP_CPU"
ps aux --sort=-%cpu 2>/dev/null | head -n 11 || ps aux | head -n 11
echo "` + sep + `TOP_MEM"
ps aux --sort=-%mem 2>/dev/null | head -n 11 || ps aux | head -n 11
echo "` + sep + `DISK"
df -hP -x tmpfs -x devtmpfs -x overlay 2>/dev/null || df -hP 2>/dev/null
echo "` + sep + `PORTS"
(ss -tlnp 2>/dev/null || netstat -tlnp 2>/dev/null) | head -n 40
echo "` + sep + `LOGS"
(journalctl -p err -n 50 --no-pager 2>/dev/null || tail -n 50 /var/log/messages 2>/dev/null || tail -n 50 /var/log/syslog 2>/dev/null || dmesg | tail -n 40) 2>/dev/null | tail -n 60
'`

	res := h.execSingleHost(host, script, 20*time.Second)
	if res.Status != "success" {
		errMsg := strings.TrimSpace(res.Error)
		if errMsg == "" {
			errMsg = strings.TrimSpace(res.Stderr)
		}
		if errMsg == "" {
			errMsg = "SSH 连接或命令执行失败"
		}
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "采集主机诊断快照失败: " + errMsg})
		return
	}

	sections := map[string]string{}
	parts := strings.Split(res.Stdout, sep)
	for _, p := range parts {
		p = strings.TrimLeft(p, "\r\n")
		if p == "" {
			continue
		}
		idx := strings.IndexByte(p, '\n')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(p[:idx])
		val := strings.TrimSpace(p[idx+1:])
		sections[key] = val
	}

	// 解析 SUMMARY
	kernel, uptimeStr, memTotalMB, memUsedMB, zombieCnt := "", "", "", "", "0"
	sumLines := strings.Split(sections["SUMMARY"], "\n")
	mode := "kernel"
	for _, line := range sumLines {
		t := strings.TrimSpace(line)
		switch t {
		case "__UPTIME__":
			mode = "uptime"
			continue
		case "__MEM__":
			mode = "mem"
			continue
		case "__ZOMBIE__":
			mode = "zombie"
			continue
		}
		if t == "" {
			continue
		}
		switch mode {
		case "kernel":
			if kernel == "" {
				kernel = t
			}
		case "uptime":
			if uptimeStr == "" {
				uptimeStr = t
			}
		case "mem":
			f := strings.Split(t, "|")
			if len(f) >= 2 {
				memTotalMB = f[0]
				memUsedMB = f[1]
			}
		case "zombie":
			zombieCnt = t
		}
	}

	// 解析 DISK 表格
	type diskRow struct {
		Filesystem string `json:"filesystem"`
		Size       string `json:"size"`
		Used       string `json:"used"`
		Avail      string `json:"avail"`
		UsePercent int    `json:"use_percent"`
		Mount      string `json:"mount"`
	}
	var disks []diskRow
	maxDiskPct := 0
	for i, line := range strings.Split(sections["DISK"], "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		pctStr := strings.TrimSuffix(fields[4], "%")
		pct := 0
		_, _ = fmt.Sscanf(pctStr, "%d", &pct)
		if pct > maxDiskPct {
			maxDiskPct = pct
		}
		disks = append(disks, diskRow{
			Filesystem: fields[0],
			Size:       fields[1],
			Used:       fields[2],
			Avail:      fields[3],
			UsePercent: pct,
			Mount:      fields[5],
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"host_id":      host.ID,
			"host_name":    host.Name,
			"host_ip":      host.IP,
			"checked_at":   time.Now().Format("2006-01-02 15:04:05"),
			"duration_ms":  res.DurationMs,
			"kernel":       kernel,
			"uptime":       uptimeStr,
			"mem_total_mb": memTotalMB,
			"mem_used_mb":  memUsedMB,
			"zombie_count": zombieCnt,
			"max_disk_pct": maxDiskPct,
			"disks":        disks,
			"top_cpu":      sections["TOP_CPU"],
			"top_mem":      sections["TOP_MEM"],
			"ports":        sections["PORTS"],
			"logs":         sections["LOGS"],
		},
	})
}

// QuickCleanHost 一键安全止血清理（支持清理 7 天前归档日志 / Docker 悬空镜像与构建缓存）
func (h *HostHandler) QuickCleanHost(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Action string `json:"action" binding:"required"` // clean_logs | clean_docker | clean_journal
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请指定清理动作"})
		return
	}

	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	var cmd, label string
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "clean_logs":
		label = "清理 7 天前归档日志"
		cmd = `sh -c 'before=$(df -hP / | tail -n1 | awk "{print \$5}"); find /var/log -type f \( -name "*.gz" -o -name "*.old" -o -name "*.1" \) -mtime +7 -delete 2>/dev/null; after=$(df -hP / | tail -n1 | awk "{print \$5}"); echo "根分区使用率: ${before} -> ${after}"'`
	case "clean_journal":
		label = "收缩 systemd 日志至 200M"
		cmd = `sh -c 'if command -v journalctl >/dev/null 2>&1; then journalctl --vacuum-size=200M 2>&1; else echo "当前系统未安装 systemd journalctl"; fi'`
	case "clean_docker":
		label = "清理 Docker 悬空镜像与缓存"
		cmd = `sh -c 'if command -v docker >/dev/null 2>&1; then docker image prune -f 2>&1 && docker builder prune -f 2>&1; else echo "当前主机未安装 Docker"; fi'`
	default:
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "不支持的清理动作，仅允许 clean_logs / clean_journal / clean_docker"})
		return
	}

	res := h.execSingleHost(host, cmd, 30*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{
			"code":    502,
			"message": fmt.Sprintf("%s失败: %s", label, firstNonEmpty(res.Error, res.Stderr)),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已在 %s 完成「%s」", host.Name, label),
		"data": gin.H{
			"action":      req.Action,
			"output":      strings.TrimSpace(res.Stdout),
			"duration_ms": res.DurationMs,
		},
	})
}

var (
	safeLogPathRe      = regexp.MustCompile(`^/[a-zA-Z0-9._/@:+-]+$`)
	safeDockerNameRe   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	safeShellKeywordRe = regexp.MustCompile(`^[a-zA-Z0-9._:@/ -]{1,64}$`)
)

func escapeLogSingleQuote(s string) string {
	return strings.ReplaceAll(s, `'`, `'\''`)
}

// ListHostLogSources 自动探测主机上可用的日志文件（系统日志 + 常见业务日志）与运行中的 Docker 容器
func (h *HostHandler) ListHostLogSources(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	const sep = "===LAZY_LOG_SRC==="
	script := `sh -c '
echo "` + sep + `JOURNAL"
if command -v journalctl >/dev/null 2>&1; then echo "1"; else echo "0"; fi
echo "` + sep + `FILES"
for f in /var/log/messages /var/log/syslog /var/log/secure /var/log/auth.log /var/log/nginx/error.log /var/log/nginx/access.log /var/log/cron /var/log/dmesg; do
  if [ -r "$f" ] && [ -f "$f" ]; then echo "$f"; fi
done
find /var/log /opt /data /usr/local/nginx/logs /home -maxdepth 4 -type f -name "*.log" -mtime -3 2>/dev/null | head -n 25
echo "` + sep + `CONTAINERS"
if command -v docker >/dev/null 2>&1; then
  docker ps --format "{{.Names}}|{{.Image}}|{{.Status}}" 2>/dev/null | head -n 30
fi
'`

	res := h.execSingleHost(host, script, 15*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{
			"code":    502,
			"message": "探测主机日志源失败: " + firstNonEmpty(res.Error, res.Stderr, "SSH 连接失败"),
		})
		return
	}

	sections := map[string]string{}
	for _, p := range strings.Split(res.Stdout, sep) {
		p = strings.TrimLeft(p, "\r\n")
		if p == "" {
			continue
		}
		idx := strings.IndexByte(p, '\n')
		if idx < 0 {
			continue
		}
		sections[strings.TrimSpace(p[:idx])] = strings.TrimSpace(p[idx+1:])
	}

	type logSourceItem struct {
		Type  string `json:"type"`  // file | journal | docker
		Value string `json:"value"` // path / unit / container name
		Label string `json:"label"`
		Group string `json:"group"`
	}

	var sources []logSourceItem
	if strings.TrimSpace(sections["JOURNAL"]) == "1" {
		sources = append(sources,
			logSourceItem{Type: "journal", Value: "all", Label: "系统日志 (journalctl 全部)", Group: "系统日志"},
			logSourceItem{Type: "journal", Value: "err", Label: "系统错误日志 (journalctl -p err)", Group: "系统日志"},
		)
	}

	seenFiles := map[string]bool{}
	for _, line := range strings.Split(sections["FILES"], "\n") {
		f := strings.TrimSpace(line)
		if f == "" || seenFiles[f] || !safeLogPathRe.MatchString(f) || strings.Contains(f, "..") {
			continue
		}
		seenFiles[f] = true
		grp := "应用日志文件"
		if strings.HasPrefix(f, "/var/log/") && !strings.Contains(f, "nginx") {
			grp = "系统日志"
		}
		sources = append(sources, logSourceItem{
			Type:  "file",
			Value: f,
			Label: f,
			Group: grp,
		})
	}

	for _, line := range strings.Split(sections["CONTAINERS"], "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		parts := strings.SplitN(t, "|", 3)
		name := strings.TrimSpace(parts[0])
		if name == "" || !safeDockerNameRe.MatchString(name) {
			continue
		}
		label := "容器: " + name
		if len(parts) >= 2 && strings.TrimSpace(parts[1]) != "" {
			label += " (" + strings.TrimSpace(parts[1]) + ")"
		}
		sources = append(sources, logSourceItem{
			Type:  "docker",
			Value: name,
			Label: label,
			Group: "Docker 容器日志",
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"host_id":   host.ID,
			"host_name": host.Name,
			"host_ip":   host.IP,
			"sources":   sources,
		},
	})
}

// FetchHostLogs 通过 SSH 实时读取主机系统日志、指定路径日志文件或 Docker 容器日志（支持行数、级别与关键词过滤）
func (h *HostHandler) FetchHostLogs(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		SourceType string `json:"source_type"` // file | journal | docker
		Target     string `json:"target"`
		Lines      int    `json:"lines"`
		Keyword    string `json:"keyword"`
		Level      string `json:"level"` // "" | error | warn
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	if req.Lines <= 0 {
		req.Lines = 200
	}
	if req.Lines > 1000 {
		req.Lines = 1000
	}

	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	srcType := strings.ToLower(strings.TrimSpace(req.SourceType))
	target := strings.TrimSpace(req.Target)
	var baseCmd string

	switch srcType {
	case "journal":
		if target == "err" {
			baseCmd = fmt.Sprintf("journalctl -p err -n %d --no-pager 2>&1", req.Lines)
		} else {
			baseCmd = fmt.Sprintf("journalctl -n %d --no-pager 2>&1", req.Lines)
		}
	case "docker":
		if !safeDockerNameRe.MatchString(target) {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "容器名称格式不合法"})
			return
		}
		baseCmd = fmt.Sprintf("docker logs --tail %d --timestamps '%s' 2>&1", req.Lines, escapeLogSingleQuote(target))
	default: // file
		if target == "" {
			target = "/var/log/messages"
		}
		if !safeLogPathRe.MatchString(target) || strings.Contains(target, "..") {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "日志文件路径必须为合法绝对路径且不能包含特殊字符或 .."})
			return
		}
		baseCmd = fmt.Sprintf("if [ -r '%s' ]; then tail -n %d '%s' 2>&1; else echo '[提示] 文件不存在或无读取权限: %s'; fi",
			escapeLogSingleQuote(target), req.Lines, escapeLogSingleQuote(target), escapeLogSingleQuote(target))
	}

	// 可选日志级别与关键词过滤
	cmd := baseCmd
	switch strings.ToLower(strings.TrimSpace(req.Level)) {
	case "error":
		cmd = fmt.Sprintf("(%s) | grep -iE 'error|err|fatal|exception|panic|fail|crit' | tail -n %d", cmd, req.Lines)
	case "warn":
		cmd = fmt.Sprintf("(%s) | grep -iE 'warn|warning|error|err|fatal|exception|panic' | tail -n %d", cmd, req.Lines)
	}
	kw := strings.TrimSpace(req.Keyword)
	if kw != "" {
		if !safeShellKeywordRe.MatchString(kw) {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "搜索关键词仅支持字母、数字、空格与常见符号（最多 64 字符）"})
			return
		}
		cmd = fmt.Sprintf("(%s) | grep -iF -- '%s' | tail -n %d", cmd, escapeLogSingleQuote(kw), req.Lines)
	}

	fullCmd := fmt.Sprintf("sh -c '%s; true'", escapeLogSingleQuote(cmd))
	res := h.execSingleHost(host, fullCmd, 20*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{
			"code":    502,
			"message": "读取主机日志失败: " + firstNonEmpty(res.Error, res.Stderr, "SSH 连接失败"),
		})
		return
	}

	content := strings.TrimRight(res.Stdout, "\r\n")
	lineCount := 0
	if content != "" {
		lineCount = strings.Count(content, "\n") + 1
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"host_id":     host.ID,
			"host_name":   host.Name,
			"host_ip":     host.IP,
			"source_type": srcType,
			"target":      target,
			"lines":       lineCount,
			"content":     content,
			"duration_ms": res.DurationMs,
			"fetched_at":  time.Now().Format("15:04:05"),
		},
	})
}
