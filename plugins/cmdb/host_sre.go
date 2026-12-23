package cmdb

import (
	"fmt"
	"net/http"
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
free -m 2>/dev/null | awk "/^Mem:/{printf \"%s|%s|%s\n\", \$2, \$3, \$7}" || true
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
