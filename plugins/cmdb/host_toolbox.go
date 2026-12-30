package cmdb

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

var (
	forbiddenTruncatePrefixes = []string{
		"/bin/", "/sbin/", "/usr/bin/", "/usr/sbin/", "/lib/", "/lib64/",
		"/etc/", "/boot/", "/proc/", "/sys/", "/dev/",
	}
	safeAbsFileRe = regexp.MustCompile(`^/[a-zA-Z0-9._/@:+-]*$`)
)

// ScanHostDiskTop 扫描主机大文件 Top 20 与大目录 Top 15（自动排除虚拟文件系统）
func (h *HostHandler) ScanHostDiskTop(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path string `json:"path"`
	}
	_ = c.ShouldBindJSON(&req)
	scanPath := strings.TrimSpace(req.Path)
	if scanPath == "" {
		scanPath = "/"
	}
	if !safeAbsFileRe.MatchString(scanPath) || strings.Contains(scanPath, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "扫描路径不合法"})
		return
	}

	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	const sep = "===LAZY_DISK_TOP==="
	escPath := escapeLogSingleQuote(scanPath)
	script := fmt.Sprintf(`sh -c '
echo "%sFILES"
find '%s' -xdev -type f -size +5M -printf "%%s|%%T@|%%p\n" 2>/dev/null | sort -t"|" -k1 -nr | head -n 20
echo "%sDIRS"
du -x -m --max-depth=2 '%s' 2>/dev/null | sort -nr | head -n 15
'`, sep, escPath, sep, escPath)

	res := h.execSingleHost(host, script, 35*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "扫描大文件失败: " + firstNonEmpty(res.Error, res.Stderr)})
		return
	}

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

	type bigFileItem struct {
		Path      string `json:"path"`
		SizeBytes int64  `json:"size_bytes"`
		SizeHuman string `json:"size_human"`
		ModTime   string `json:"mod_time"`
		CanTrunc  bool   `json:"can_trunc"`
	}
	type bigDirItem struct {
		Path      string `json:"path"`
		SizeMB    int64  `json:"size_mb"`
		SizeHuman string `json:"size_human"`
	}

	var files []bigFileItem
	for _, line := range strings.Split(sec["FILES"], "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(parts) != 3 {
			continue
		}
		var sz int64
		var ts float64
		_, _ = fmt.Sscanf(parts[0], "%d", &sz)
		_, _ = fmt.Sscanf(parts[1], "%f", &ts)
		fp := parts[2]
		canTrunc := true
		for _, pref := range forbiddenTruncatePrefixes {
			if strings.HasPrefix(fp, pref) {
				canTrunc = false
				break
			}
		}
		files = append(files, bigFileItem{
			Path:      fp,
			SizeBytes: sz,
			SizeHuman: formatBytesHuman(sz),
			ModTime:   time.Unix(int64(ts), 0).Format("2006-01-02 15:04"),
			CanTrunc:  canTrunc,
		})
	}

	var dirs []bigDirItem
	for _, line := range strings.Split(sec["DIRS"], "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		var mb int64
		_, _ = fmt.Sscanf(fields[0], "%d", &mb)
		dp := strings.Join(fields[1:], " ")
		human := fmt.Sprintf("%d MB", mb)
		if mb >= 1024 {
			human = fmt.Sprintf("%.2f GB", float64(mb)/1024.0)
		}
		dirs = append(dirs, bigDirItem{
			Path:      dp,
			SizeMB:    mb,
			SizeHuman: human,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"scan_path":   scanPath,
			"files":       files,
			"dirs":        dirs,
			"duration_ms": res.DurationMs,
		},
	})
}

func formatBytesHuman(sz int64) string {
	const gb = 1024 * 1024 * 1024
	const mb = 1024 * 1024
	if sz >= gb {
		return fmt.Sprintf("%.2f GB", float64(sz)/float64(gb))
	}
	if sz >= mb {
		return fmt.Sprintf("%.1f MB", float64(sz)/float64(mb))
	}
	return fmt.Sprintf("%.1f KB", float64(sz)/1024.0)
}

// TruncateHostFile 安全清空指定大日志文件（truncate -s 0，释放磁盘空间但不删除 inode、不中断业务进程）
func (h *HostHandler) TruncateHostFile(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path string `json:"path" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请指定要清空的文件路径"})
		return
	}
	fp := strings.TrimSpace(req.Path)
	if !safeAbsFileRe.MatchString(fp) || strings.Contains(fp, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "文件路径不合法"})
		return
	}
	for _, pref := range forbiddenTruncatePrefixes {
		if strings.HasPrefix(fp, pref) {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "禁止对系统核心目录文件执行清空操作: " + pref})
			return
		}
	}

	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	esc := escapeLogSingleQuote(fp)
	cmd := fmt.Sprintf(`sh -c 'set -e
if [ ! -f '%s' ]; then echo "文件不存在"; exit 1; fi
before=$(du -h '%s' | awk "{print \$1}")
: > '%s'
after=$(du -h '%s' | awk "{print \$1}")
echo "已安全清空 %s（${before} -> ${after}）"
'`, esc, esc, esc, esc, esc)

	res := h.execSingleHost(host, cmd, 20*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "清空文件失败: " + firstNonEmpty(res.Error, res.Stderr, res.Stdout)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": strings.TrimSpace(res.Stdout)})
}

// ==================== Nginx 站点配置可视化管理 ====================

// ListHostNginxConfigs 自动扫描主机上的 Nginx 配置文件并解析域名、监听端口、反代目标
func (h *HostHandler) ListHostNginxConfigs(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	script := `sh -c '
NGINX_VER=""
if command -v nginx >/dev/null 2>&1; then NGINX_VER=$(nginx -v 2>&1); elif [ -x /usr/local/nginx/sbin/nginx ]; then NGINX_VER=$(/usr/local/nginx/sbin/nginx -v 2>&1); fi
echo "===VER===$NGINX_VER"
for f in /etc/nginx/nginx.conf /usr/local/nginx/conf/nginx.conf /etc/nginx/conf.d/*.conf /etc/nginx/sites-enabled/* /usr/local/nginx/conf/vhost/*.conf /usr/local/nginx/conf/conf.d/*.conf; do
  [ -f "$f" ] && [ -r "$f" ] || continue
  echo "===FILE===$f"
  grep -iE "^[[:space:]]*(listen|server_name|proxy_pass|ssl_certificate)[[:space:]]+" "$f" 2>/dev/null | head -n 20 || true
done
'`

	res := h.execSingleHost(host, script, 20*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "扫描 Nginx 配置失败: " + firstNonEmpty(res.Error, res.Stderr)})
		return
	}

	type nginxConfItem struct {
		Path        string   `json:"path"`
		Name        string   `json:"name"`
		Listens     []string `json:"listens"`
		ServerNames []string `json:"server_names"`
		ProxyPasses []string `json:"proxy_passes"`
		HasSSL      bool     `json:"has_ssl"`
	}

	nginxVersion := ""
	var items []nginxConfItem
	var cur *nginxConfItem

	for _, line := range strings.Split(res.Stdout, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "===VER===") {
			nginxVersion = strings.TrimSpace(strings.TrimPrefix(t, "===VER==="))
			continue
		}
		if strings.HasPrefix(t, "===FILE===") {
			if cur != nil {
				items = append(items, *cur)
			}
			fp := strings.TrimSpace(strings.TrimPrefix(t, "===FILE==="))
			cur = &nginxConfItem{Path: fp, Name: path.Base(fp)}
			continue
		}
		if cur == nil || t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		clean := strings.TrimSuffix(t, ";")
		fields := strings.Fields(clean)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		val := strings.Join(fields[1:], " ")
		switch key {
		case "listen":
			cur.Listens = appendUniqueStr(cur.Listens, val)
			if strings.Contains(strings.ToLower(val), "ssl") {
				cur.HasSSL = true
			}
		case "server_name":
			for _, sn := range fields[1:] {
				cur.ServerNames = appendUniqueStr(cur.ServerNames, strings.TrimSuffix(sn, ";"))
			}
		case "proxy_pass":
			cur.ProxyPasses = appendUniqueStr(cur.ProxyPasses, val)
		case "ssl_certificate":
			cur.HasSSL = true
		}
	}
	if cur != nil {
		items = append(items, *cur)
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"version": nginxVersion,
			"configs": items,
		},
	})
}

func appendUniqueStr(arr []string, s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return arr
	}
	for _, x := range arr {
		if x == s {
			return arr
		}
	}
	return append(arr, s)
}

// GetHostNginxFile 读取指定 Nginx 配置文件全文
func (h *HostHandler) GetHostNginxFile(c *gin.Context) {
	id := c.Param("id")
	fp := strings.TrimSpace(c.Query("path"))
	if !safeAbsFileRe.MatchString(fp) || strings.Contains(fp, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "配置文件路径不合法"})
		return
	}
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}
	res := h.execSingleHost(host, fmt.Sprintf("cat '%s'", escapeLogSingleQuote(fp)), 15*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "读取配置文件失败: " + firstNonEmpty(res.Error, res.Stderr)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"path": fp, "content": res.Stdout}})
}

// SaveHostNginxFile 保存 Nginx 配置文件（自动备份 -> 写入 -> nginx -t 预检防挂 -> 失败自动回滚 -> 可选 reload）
func (h *HostHandler) SaveHostNginxFile(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path    string `json:"path" binding:"required"`
		Content string `json:"content" binding:"required"`
		Reload  bool   `json:"reload"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	fp := strings.TrimSpace(req.Path)
	if !safeAbsFileRe.MatchString(fp) || strings.Contains(fp, "..") || !strings.Contains(strings.ToLower(fp), "nginx") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "仅允许保存包含 nginx 的合法绝对配置路径"})
		return
	}
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	b64 := base64.StdEncoding.EncodeToString([]byte(req.Content))
	esc := escapeLogSingleQuote(fp)
	bak := fmt.Sprintf("/tmp/lazyops-nginx-bak/%s.%s.bak", safePkgSlug(path.Base(fp)), time.Now().Format("20060102_150405"))
	escBak := escapeLogSingleQuote(bak)
	reloadFlag := "0"
	if req.Reload {
		reloadFlag = "1"
	}

	script := fmt.Sprintf(`sh -c 'set -e
mkdir -p /tmp/lazyops-nginx-bak '%s'
NGINX_BIN=$(command -v nginx 2>/dev/null || echo /usr/local/nginx/sbin/nginx)
EXISTED=0
if [ -f '%s' ]; then
  cp -a '%s' '%s'
  EXISTED=1
fi
cat <<'\''__NGINX_B64__'\'' | base64 -d > '%s'
%s
__NGINX_B64__
if ! "$NGINX_BIN" -t 2>&1; then
  echo "NGINX_TEST_FAILED: 正在自动回滚旧配置..."
  if [ "$EXISTED" = "1" ]; then
    cp -a '%s' '%s'
  else
    rm -f '%s'
  fi
  exit 1
fi
if [ "%s" = "1" ]; then
  "$NGINX_BIN" -s reload 2>&1
  echo "NGINX_RELOAD_OK"
fi
'`, escapeLogSingleQuote(path.Dir(fp)), esc, esc, escBak, esc, b64, escBak, esc, esc, reloadFlag)

	res := h.execSingleHost(host, script, 30*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "Nginx 语法预检未通过（已自动回滚原配置）: " + firstNonEmpty(res.Stdout, res.Stderr, res.Error),
		})
		return
	}
	msg := "Nginx 配置语法检查通过并已保存"
	if req.Reload {
		msg = "Nginx 配置语法检查通过并已平滑重载 (reload)"
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg, "data": gin.H{"output": strings.TrimSpace(res.Stdout)}})
}

// ==================== Linux Crontab 定时任务可视化管理 ====================

type hostCronItem struct {
	Enabled  bool   `json:"enabled"`
	Schedule string `json:"schedule"` // 5段表达式或 @reboot/@daily
	Command  string `json:"command"`
	Comment  string `json:"comment"`
}

func parseCrontabText(raw string) []hostCronItem {
	var list []hostCronItem
	pendingComment := ""
	for _, line := range strings.Split(raw, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			pendingComment = ""
			continue
		}
		enabled := true
		body := t
		if strings.HasPrefix(t, "#") {
			uncommented := strings.TrimSpace(strings.TrimLeft(t, "#"))
			if looksLikeCronEntry(uncommented) {
				enabled = false
				body = uncommented
			} else {
				pendingComment = uncommented
				continue
			}
		}
		if !looksLikeCronEntry(body) {
			continue
		}
		fields := strings.Fields(body)
		var sched, cmd string
		if strings.HasPrefix(fields[0], "@") && len(fields) >= 2 {
			sched = fields[0]
			cmd = strings.Join(fields[1:], " ")
		} else if len(fields) >= 6 {
			sched = strings.Join(fields[:5], " ")
			cmd = strings.Join(fields[5:], " ")
		} else {
			continue
		}
		list = append(list, hostCronItem{
			Enabled:  enabled,
			Schedule: sched,
			Command:  cmd,
			Comment:  pendingComment,
		})
		pendingComment = ""
	}
	return list
}

func looksLikeCronEntry(s string) bool {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return false
	}
	if strings.HasPrefix(fields[0], "@") {
		switch strings.ToLower(fields[0]) {
		case "@reboot", "@yearly", "@annually", "@monthly", "@weekly", "@daily", "@midnight", "@hourly":
			return true
		}
		return false
	}
	if len(fields) < 6 {
		return false
	}
	cronFieldRe := regexp.MustCompile(`^[0-9*,/-]+$`)
	for i := 0; i < 5; i++ {
		if !cronFieldRe.MatchString(fields[i]) {
			return false
		}
	}
	return true
}

// GetHostCrontab 获取主机当前用户的 Crontab 列表
func (h *HostHandler) GetHostCrontab(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}
	res := h.execSingleHost(host, `sh -c 'crontab -l 2>/dev/null || true'`, 15*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "读取 Crontab 失败: " + firstNonEmpty(res.Error, res.Stderr)})
		return
	}
	items := parseCrontabText(res.Stdout)
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"items": items,
			"raw":   res.Stdout,
		},
	})
}

// SaveHostCrontab 保存主机 Crontab（先自动备份原文件）
func (h *HostHandler) SaveHostCrontab(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Items []hostCronItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	var sb strings.Builder
	for _, it := range req.Items {
		sched := strings.TrimSpace(it.Schedule)
		cmd := strings.TrimSpace(it.Command)
		if sched == "" || cmd == "" {
			continue
		}
		if dangerous, reason := checkDangerousCommand(cmd); dangerous {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": fmt.Sprintf("定时任务命令 [%s] 被高危安全策略拦截: %s", cmd, reason)})
			return
		}
		if cmt := strings.TrimSpace(it.Comment); cmt != "" {
			sb.WriteString("# " + strings.ReplaceAll(cmt, "\n", " ") + "\n")
		}
		prefix := ""
		if !it.Enabled {
			prefix = "# "
		}
		sb.WriteString(fmt.Sprintf("%s%s %s\n", prefix, sched, cmd))
	}

	b64 := base64.StdEncoding.EncodeToString([]byte(sb.String()))
	script := fmt.Sprintf(`sh -c 'set -e
mkdir -p /tmp/lazyops-cron-backup
crontab -l > /tmp/lazyops-cron-backup/crontab.%s.bak 2>/dev/null || true
cat <<'\''__CRON_B64__'\'' | base64 -d | crontab -
%s
__CRON_B64__
echo "CRONTAB_SAVED"
'`, time.Now().Format("20060102_150405"), b64)

	res := h.execSingleHost(host, script, 20*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "保存 Crontab 失败: " + firstNonEmpty(res.Error, res.Stderr, res.Stdout)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": fmt.Sprintf("已更新 %s 的 Crontab（共 %d 条任务，原配置已自动备份）", host.Name, len(req.Items))})
}

// RunHostCronOnce 手动试跑单条 Crontab 命令
func (h *HostHandler) RunHostCronOnce(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Command string `json:"command" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Command) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请提供要试跑的命令"})
		return
	}
	if dangerous, reason := checkDangerousCommand(req.Command); dangerous {
		c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "命令命中高危安全拦截: " + reason})
		return
	}
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}
	res := h.execSingleHost(host, req.Command, 45*time.Second)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("试跑完成（状态: %s，耗时 %dms）", res.Status, res.DurationMs),
		"data":    res,
	})
}

// ==================== 两台主机配置文件一键 Diff 比对与同步 ====================

type configDiffLine struct {
	LineNo int    `json:"line_no"`
	Type   string `json:"type"` // same | changed | added | removed
	Left   string `json:"left"`
	Right  string `json:"right"`
}

// CompareHostConfigFiles 并发拉取两台主机的指定配置文件并生成逐行 Diff
func (h *HostHandler) CompareHostConfigFiles(c *gin.Context) {
	var req struct {
		HostAID  string `json:"host_a_id" binding:"required"`
		HostBID  string `json:"host_b_id" binding:"required"`
		FilePath string `json:"file_path" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择两台主机并填写配置文件路径"})
		return
	}
	fp := strings.TrimSpace(req.FilePath)
	if !safeAbsFileRe.MatchString(fp) || strings.Contains(fp, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "配置文件路径必须为合法绝对路径"})
		return
	}

	var hostA, hostB Host
	if err := h.db.Preload("Credential").First(&hostA, "id = ?", req.HostAID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机 A 不存在"})
		return
	}
	if err := h.db.Preload("Credential").First(&hostB, "id = ?", req.HostBID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机 B 不存在"})
		return
	}

	cmd := fmt.Sprintf(`sh -c 'if [ -r '%s' ]; then head -c 262144 '%s'; else echo "__LAZY_FILE_MISSING__"; fi'`, escapeLogSingleQuote(fp), escapeLogSingleQuote(fp))
	var resA, resB HostExecResult
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		resA = h.execSingleHost(hostA, cmd, 20*time.Second)
	}()
	go func() {
		defer wg.Done()
		resB = h.execSingleHost(hostB, cmd, 20*time.Second)
	}()
	wg.Wait()

	if resA.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": fmt.Sprintf("读取主机 A(%s) 失败: %s", hostA.Name, firstNonEmpty(resA.Error, resA.Stderr))})
		return
	}
	if resB.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": fmt.Sprintf("读取主机 B(%s) 失败: %s", hostB.Name, firstNonEmpty(resB.Error, resB.Stderr))})
		return
	}

	missingA := strings.TrimSpace(resA.Stdout) == "__LAZY_FILE_MISSING__"
	missingB := strings.TrimSpace(resB.Stdout) == "__LAZY_FILE_MISSING__"
	textA, textB := resA.Stdout, resB.Stdout
	if missingA {
		textA = ""
	}
	if missingB {
		textB = ""
	}

	linesA := strings.Split(strings.TrimRight(textA, "\n"), "\n")
	linesB := strings.Split(strings.TrimRight(textB, "\n"), "\n")
	if textA == "" {
		linesA = nil
	}
	if textB == "" {
		linesB = nil
	}

	maxLen := len(linesA)
	if len(linesB) > maxLen {
		maxLen = len(linesB)
	}
	diffLines := make([]configDiffLine, 0, maxLen)
	diffCount := 0
	for i := 0; i < maxLen; i++ {
		var l, r string
		hasL, hasR := i < len(linesA), i < len(linesB)
		if hasL {
			l = linesA[i]
		}
		if hasR {
			r = linesB[i]
		}
		tp := "same"
		if hasL && hasR {
			if l != r {
				tp = "changed"
				diffCount++
			}
		} else if hasL && !hasR {
			tp = "removed"
			diffCount++
		} else {
			tp = "added"
			diffCount++
		}
		diffLines = append(diffLines, configDiffLine{
			LineNo: i + 1,
			Type:   tp,
			Left:   l,
			Right:  r,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"file_path":  fp,
			"host_a":     gin.H{"id": hostA.ID, "name": hostA.Name, "ip": hostA.IP, "missing": missingA},
			"host_b":     gin.H{"id": hostB.ID, "name": hostB.Name, "ip": hostB.IP, "missing": missingB},
			"identical":  diffCount == 0 && missingA == missingB,
			"diff_count": diffCount,
			"total_lines": maxLen,
			"lines":      diffLines,
		},
	})
}

// SyncHostConfigFile 将基准机 A 的配置文件安全备份并同步覆盖到目标机 B
func (h *HostHandler) SyncHostConfigFile(c *gin.Context) {
	var req struct {
		SourceHostID string `json:"source_host_id" binding:"required"`
		TargetHostID string `json:"target_host_id" binding:"required"`
		FilePath     string `json:"file_path" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	fp := strings.TrimSpace(req.FilePath)
	if !safeAbsFileRe.MatchString(fp) || strings.Contains(fp, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "文件路径不合法"})
		return
	}
	var srcHost, dstHost Host
	if err := h.db.Preload("Credential").First(&srcHost, "id = ?", req.SourceHostID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "基准主机不存在"})
		return
	}
	if err := h.db.Preload("Credential").First(&dstHost, "id = ?", req.TargetHostID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "目标主机不存在"})
		return
	}

	esc := escapeLogSingleQuote(fp)
	readRes := h.execSingleHost(srcHost, fmt.Sprintf("cat '%s'", esc), 15*time.Second)
	if readRes.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "读取基准主机文件失败: " + firstNonEmpty(readRes.Error, readRes.Stderr)})
		return
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(readRes.Stdout))
	writeScript := fmt.Sprintf(`sh -c 'set -e
mkdir -p '%s'
if [ -f '%s' ]; then cp -a '%s' '%s.bak.%s'; fi
cat <<'\''__CFG_B64__'\'' | base64 -d > '%s'
%s
__CFG_B64__
echo "SYNC_OK"
'`, escapeLogSingleQuote(path.Dir(fp)), esc, esc, esc, time.Now().Format("20060102_150405"), esc, b64)

	writeRes := h.execSingleHost(dstHost, writeScript, 20*time.Second)
	if writeRes.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "同步到目标主机失败: " + firstNonEmpty(writeRes.Error, writeRes.Stderr)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": fmt.Sprintf("已将 %s 的 %s 同步至 %s（旧文件已自动备份）", srcHost.Name, fp, dstHost.Name)})
}
