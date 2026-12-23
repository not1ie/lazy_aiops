package cicd

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"github.com/lazyautoops/lazy-auto-ops/plugins/cmdb"
)

var dangerousReleasePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\brm\s+-[rRfF]*\s+(/|\*|/\*)(\s|$)`),
	regexp.MustCompile(`(?i)\bmkfs\b`),
	regexp.MustCompile(`(?i)\bdd\s+if=`),
	regexp.MustCompile(`(?i)\bshutdown\b`),
	regexp.MustCompile(`(?i)\binit\s+0\b`),
	regexp.MustCompile(`(?i)\breboot\b`),
}

func checkReleaseScriptSafety(scripts ...string) error {
	for _, s := range scripts {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		for _, re := range dangerousReleasePatterns {
			if re.MatchString(trimmed) {
				return fmt.Errorf("脚本命中高危安全拦截规则 [%s]，请检查后重试", re.String())
			}
		}
	}
	return nil
}

func parseReleaseHostIDs(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err == nil {
		var clean []string
		seen := make(map[string]bool)
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id != "" && !seen[id] {
				seen[id] = true
				clean = append(clean, id)
			}
		}
		return clean
	}
	// 兼容逗号分隔
	var clean []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" && !seen[part] {
			seen[part] = true
			clean = append(clean, part)
		}
	}
	return clean
}

func safePathSegment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "app"
	}
	re := regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
	out := re.ReplaceAllString(s, "_")
	out = strings.Trim(out, "._-")
	if out == "" {
		return "app"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

func renderReleaseScript(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	var envHeader strings.Builder
	envHeader.WriteString("set -e\n")
	for _, k := range []string{"APP_NAME", "VERSION", "ENVIRONMENT", "DEPLOY_DIR", "BACKUP_DIR", "ARTIFACT_URL", "HOST_NAME", "HOST_IP"} {
		if v, ok := vars[k]; ok {
			escaped := strings.ReplaceAll(v, `'`, `'\''`)
			envHeader.WriteString(fmt.Sprintf("export LAZYOPS_%s='%s'\n", k, escaped))
		}
	}
	return envHeader.String() + out
}

func splitHostBatches(hosts []cmdb.Host, strategy string, batchSize int) [][]cmdb.Host {
	if len(hosts) == 0 {
		return nil
	}
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if batchSize <= 0 {
		batchSize = 1
	}
	switch strategy {
	case "parallel":
		return [][]cmdb.Host{hosts}
	case "canary":
		batches := [][]cmdb.Host{{hosts[0]}}
		rest := hosts[1:]
		if len(rest) > 0 {
			step := batchSize
			if step < 2 {
				step = 2
			}
			for i := 0; i < len(rest); i += step {
				end := i + step
				if end > len(rest) {
					end = len(rest)
				}
				batches = append(batches, rest[i:end])
			}
		}
		return batches
	default: // rolling
		var batches [][]cmdb.Host
		for i := 0; i < len(hosts); i += batchSize {
			end := i + batchSize
			if end > len(hosts) {
				end = len(hosts)
			}
			batches = append(batches, hosts[i:end])
		}
		return batches
	}
}

func (h *CICDHandler) buildHostSSHClient(host *cmdb.Host, timeout time.Duration) (*core.SSHClient, error) {
	if host == nil {
		return nil, fmt.Errorf("主机不存在")
	}
	if host.Credential == nil {
		return nil, fmt.Errorf("主机 %s(%s) 未绑定 SSH 凭据", host.Name, host.IP)
	}
	credCopy := *host.Credential
	if err := cmdb.DecryptCredentialFields(h.secretKey, &credCopy); err != nil {
		return nil, fmt.Errorf("解密主机凭据失败: %w", err)
	}
	port := host.Port
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(credCopy.Username)
	if user == "" {
		user = "root"
	}
	return &core.SSHClient{
		Host:     host.IP,
		Port:     port,
		Username: user,
		Password: credCopy.Password,
		Key:      credCopy.PrivateKey,
		Timeout:  timeout,
	}, nil
}

func (h *CICDHandler) populateReleaseHostsMeta(release *CICDRelease) {
	if release == nil {
		return
	}
	if strings.TrimSpace(release.DeployMode) == "" {
		if strings.TrimSpace(release.PipelineID) != "" && strings.TrimSpace(release.HostIDs) == "" {
			release.DeployMode = "pipeline"
		} else {
			release.DeployMode = "host"
		}
	}
	if strings.TrimSpace(release.Strategy) == "" {
		release.Strategy = "rolling"
	}
	if release.BatchSize <= 0 {
		release.BatchSize = 1
	}
	if release.HealthTimeout <= 0 {
		release.HealthTimeout = 30
	}
	if strings.TrimSpace(release.ArtifactType) == "" {
		release.ArtifactType = "script"
	}
	if strings.TrimSpace(release.HealthCheckType) == "" {
		release.HealthCheckType = "none"
	}

	ids := parseReleaseHostIDs(release.HostIDs)
	release.HostCount = len(ids)
	if len(ids) > 0 {
		b, _ := json.Marshal(ids)
		release.HostIDs = string(b)
		var hosts []cmdb.Host
		if err := h.db.Where("id IN ?", ids).Find(&hosts).Error; err == nil {
			names := make([]string, 0, len(hosts))
			for _, item := range hosts {
				names = append(names, item.Name)
			}
			release.HostNames = strings.Join(names, ", ")
			release.HostCount = len(hosts)
		}
	} else {
		release.HostIDs = "[]"
		release.HostNames = ""
	}
}

// GetReleaseDetail 获取发布详情及逐台主机实时执行日志
func (h *CICDHandler) GetReleaseDetail(c *gin.Context) {
	id := c.Param("id")
	var release CICDRelease
	if err := h.db.First(&release, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "发布记录不存在"})
		return
	}
	var hostLogs []CICDReleaseHostLog
	_ = h.db.Where("release_id = ?", id).Order("created_at DESC, batch_no ASC, host_name ASC").Find(&hostLogs).Error

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"release":   release,
			"host_logs": hostLogs,
		},
	})
}

// PrecheckReleaseHosts 发布前检查目标主机 SSH 连通性、磁盘剩余空间与部署目录可写性
func (h *CICDHandler) PrecheckReleaseHosts(c *gin.Context) {
	id := c.Param("id")
	var release CICDRelease
	if err := h.db.First(&release, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "发布记录不存在"})
		return
	}
	hostIDs := parseReleaseHostIDs(release.HostIDs)
	if len(hostIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "该发布单尚未选择目标主机"})
		return
	}

	var hosts []cmdb.Host
	if err := h.db.Preload("Credential").Where("id IN ?", hostIDs).Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	type precheckHostResult struct {
		HostID      string `json:"host_id"`
		HostName    string `json:"host_name"`
		HostIP      string `json:"host_ip"`
		HostPort    int    `json:"host_port"`
		OK          bool   `json:"ok"`
		DiskFreeMB  int    `json:"disk_free_mb"`
		DirWritable bool   `json:"dir_writable"`
		Message     string `json:"message"`
	}

	results := make([]precheckHostResult, len(hosts))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	checkDir := strings.TrimSpace(release.DeployDir)
	if checkDir == "" {
		checkDir = "/tmp"
	}

	for i := range hosts {
		wg.Add(1)
		go func(idx int, host cmdb.Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			r := precheckHostResult{
				HostID:   host.ID,
				HostName: host.Name,
				HostIP:   host.IP,
				HostPort: host.Port,
			}
			client, err := h.buildHostSSHClient(&host, 8*time.Second)
			if err != nil {
				r.Message = err.Error()
				results[idx] = r
				return
			}
			escapedDir := strings.ReplaceAll(checkDir, `'`, `'\''`)
			script := fmt.Sprintf(`
TARGET='%s'
CHECK_PATH="$TARGET"
while [ ! -d "$CHECK_PATH" ] && [ "$CHECK_PATH" != "/" ]; do
  CHECK_PATH="$(dirname "$CHECK_PATH")"
done
FREE_MB="$(df -Pm "$CHECK_PATH" 2>/dev/null | awk 'NR==2 {print $4}' | tr -dc '0-9')"
WRITABLE="0"
if [ -w "$CHECK_PATH" ]; then WRITABLE="1"; fi
echo "PRECHECK_OK=1"
echo "FREE_MB=${FREE_MB:-0}"
echo "WRITABLE=$WRITABLE"
`, escapedDir)

			out, stderr, execErr := client.Execute(script)
			if execErr != nil {
				r.Message = "SSH 预检失败: " + strings.TrimSpace(firstNonEmptyStr(stderr, out, execErr.Error()))
				results[idx] = r
				return
			}
			for _, line := range strings.Split(out, "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "FREE_MB=") {
					r.DiskFreeMB, _ = strconv.Atoi(strings.TrimPrefix(line, "FREE_MB="))
				}
				if line == "WRITABLE=1" {
					r.DirWritable = true
				}
			}
			if !r.DirWritable {
				r.Message = fmt.Sprintf("SSH 已连通，但目录 %s 无写权限", checkDir)
			} else if r.DiskFreeMB > 0 && r.DiskFreeMB < 200 {
				r.Message = fmt.Sprintf("SSH 已连通，但磁盘剩余仅 %d MB（低于 200 MB 安全阈值）", r.DiskFreeMB)
			} else {
				r.OK = true
				r.Message = fmt.Sprintf("SSH 连通正常，可用磁盘 %d MB，部署目录可写", r.DiskFreeMB)
			}
			results[idx] = r
		}(i, hosts[i])
	}
	wg.Wait()

	passCount := 0
	for _, r := range results {
		if r.OK {
			passCount++
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("预检完成：%d / %d 台主机就绪", passCount, len(results)),
		"data": gin.H{
			"total":   len(results),
			"passed":  passCount,
			"failed":  len(results) - passCount,
			"results": results,
		},
	})
}

// ExecuteRelease 启动真实生产主机滚动/灰度/并行发布
func (h *CICDHandler) ExecuteRelease(c *gin.Context) {
	id := c.Param("id")
	var release CICDRelease
	if err := h.db.First(&release, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "发布记录不存在"})
		return
	}
	if release.Status == 4 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "该发布单正在执行中，请勿重复触发"})
		return
	}
	if err := checkReleaseScriptSafety(release.PreScript, release.DeployScript, release.RollbackScript); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}

	hostIDs := parseReleaseHostIDs(release.HostIDs)
	if len(hostIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请先为该发布单选择至少 1 台目标主机"})
		return
	}

	var hosts []cmdb.Host
	if err := h.db.Preload("Credential").Where("id IN ?", hostIDs).Find(&hosts).Error; err != nil || len(hosts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未找到所选目标主机"})
		return
	}

	now := time.Now()
	operator := c.GetString("username")
	h.db.Model(&release).Updates(map[string]interface{}{
		"status":      4, // 发布中
		"release_at":  &now,
		"finished_at": nil,
		"summary":     fmt.Sprintf("正在按 %s 策略向 %d 台主机发布...", release.Strategy, len(hosts)),
		"operator":    firstNonEmptyStr(operator, release.Operator),
	})

	// 按顺序创建待执行主机日志条目
	batches := splitHostBatches(hosts, release.Strategy, release.BatchSize)
	logMap := make(map[string]*CICDReleaseHostLog)
	for bIdx, batch := range batches {
		for _, host := range batch {
			entry := CICDReleaseHostLog{
				ReleaseID: release.ID,
				Action:    "deploy",
				BatchNo:   bIdx + 1,
				HostID:    host.ID,
				HostName:  host.Name,
				HostIP:    host.IP,
				HostPort:  host.Port,
				Phase:     "pending",
				Status:    "pending",
			}
			if err := h.db.Create(&entry).Error; err == nil {
				eCopy := entry
				logMap[host.ID] = &eCopy
			}
		}
	}

	go h.executeHostReleaseAsync(release, batches, logMap)

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已启动生产发布：共 %d 台主机，分 %d 批执行", len(hosts), len(batches)),
		"data": gin.H{
			"release_id": release.ID,
			"host_count": len(hosts),
			"batches":    len(batches),
		},
	})
}

func (h *CICDHandler) executeHostReleaseAsync(release CICDRelease, batches [][]cmdb.Host, logMap map[string]*CICDReleaseHostLog) {
	overallStart := time.Now()
	successCount := 0
	failCount := 0
	skippedCount := 0
	circuitBroken := false

	for bIdx, batch := range batches {
		if circuitBroken {
			for _, host := range batch {
				if entry, ok := logMap[host.ID]; ok {
					now := time.Now()
					h.db.Model(entry).Updates(map[string]interface{}{
						"phase":       "skipped",
						"status":      "skipped",
						"error":       "因前置批次失败触发熔断保护，自动跳过",
						"finished_at": &now,
					})
				}
				skippedCount++
			}
			continue
		}

		var batchMu sync.Mutex
		batchFailed := false
		sem := make(chan struct{}, 5)
		var wg sync.WaitGroup

		for _, host := range batch {
			wg.Add(1)
			go func(target cmdb.Host, batchNum int) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				entry := logMap[target.ID]
				ok := h.runSingleHostDeploy(&release, &target, entry)
				batchMu.Lock()
				if ok {
					successCount++
				} else {
					failCount++
					batchFailed = true
				}
				batchMu.Unlock()
			}(host, bIdx+1)
		}
		wg.Wait()

		if batchFailed && release.StopOnError {
			circuitBroken = true
		}
	}

	finished := time.Now()
	finalStatus := 1 // 已发布
	if failCount > 0 && successCount == 0 {
		finalStatus = 3 // 失败
	} else if failCount > 0 && successCount > 0 {
		finalStatus = 5 // 部分失败
	}

	summary := fmt.Sprintf("共 %d 台主机：成功 %d 台，失败 %d 台", successCount+failCount+skippedCount, successCount, failCount)
	if skippedCount > 0 {
		summary += fmt.Sprintf("，熔断跳过 %d 台", skippedCount)
	}
	summary += fmt.Sprintf("（耗时 %.1fs）", finished.Sub(overallStart).Seconds())

	h.db.Model(&CICDRelease{}).Where("id = ?", release.ID).Updates(map[string]interface{}{
		"status":      finalStatus,
		"summary":     summary,
		"finished_at": &finished,
	})
}

func (h *CICDHandler) runSingleHostDeploy(release *CICDRelease, host *cmdb.Host, entry *CICDReleaseHostLog) bool {
	start := time.Now()
	var buf strings.Builder
	appendLog := func(phase, text string) {
		ts := time.Now().Format("15:04:05")
		buf.WriteString(fmt.Sprintf("[%s][%s] %s\n", ts, phase, text))
		if entry != nil {
			h.db.Model(entry).Updates(map[string]interface{}{
				"phase":  phase,
				"status": "running",
				"output": buf.String(),
			})
		}
	}
	finish := func(status, phase, errMsg, backupPath string) bool {
		end := time.Now()
		dur := end.Sub(start).Milliseconds()
		if entry != nil {
			updates := map[string]interface{}{
				"phase":       phase,
				"status":      status,
				"output":      buf.String(),
				"error":       errMsg,
				"started_at":  &start,
				"finished_at": &end,
				"duration_ms": dur,
			}
			if backupPath != "" {
				updates["backup_path"] = backupPath
			}
			h.db.Model(entry).Updates(updates)
		}
		return status == "success"
	}

	if entry != nil {
		h.db.Model(entry).Updates(map[string]interface{}{
			"started_at": &start,
			"status":     "running",
			"phase":      "precheck",
		})
	}

	client, err := h.buildHostSSHClient(host, 20*time.Second)
	if err != nil {
		appendLog("precheck", "连接准备失败: "+err.Error())
		return finish("failed", "precheck", err.Error(), "")
	}

	shortID := release.ID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	deployDir := strings.TrimSpace(release.DeployDir)
	backupPath := ""
	if deployDir != "" {
		backupPath = fmt.Sprintf("/tmp/lazyops-backups/%s/%s", safePathSegment(release.Name), shortID)
	}

	vars := map[string]string{
		"APP_NAME":     release.Name,
		"VERSION":      firstNonEmptyStr(release.Version, "latest"),
		"ENVIRONMENT":  firstNonEmptyStr(release.Environment, "prod"),
		"DEPLOY_DIR":   deployDir,
		"BACKUP_DIR":   backupPath,
		"ARTIFACT_URL": strings.TrimSpace(release.ArtifactURL),
		"HOST_NAME":    host.Name,
		"HOST_IP":      host.IP,
	}

	// 1. 自动版本备份（自动保留最近 5 份历史快照，避免撑爆磁盘）
	if release.BackupEnabled && deployDir != "" {
		backupRoot := fmt.Sprintf("/tmp/lazyops-backups/%s", safePathSegment(release.Name))
		appendLog("backup", fmt.Sprintf("开始备份现有目录 %s -> %s（自动保留最近 5 份）", deployDir, backupPath))
		backupCmd := fmt.Sprintf(`set -e
if [ -e '%s' ]; then
  mkdir -p '%s'
  cp -a '%s/.' '%s/' 2>/dev/null || cp -a '%s' '%s/'
  ls -1dt '%s'/* 2>/dev/null | tail -n +6 | xargs -r rm -rf 2>/dev/null || true
  echo "BACKUP_DONE=%s"
else
  mkdir -p '%s'
  echo "BACKUP_SKIPPED=fresh_dir"
fi`,
			escapeSingleQuote(deployDir), escapeSingleQuote(backupPath),
			escapeSingleQuote(deployDir), escapeSingleQuote(backupPath),
			escapeSingleQuote(deployDir), escapeSingleQuote(backupPath),
			escapeSingleQuote(backupRoot),
			escapeSingleQuote(backupPath), escapeSingleQuote(deployDir),
		)
		out, stderr, bErr := client.Execute(backupCmd)
		if strings.TrimSpace(out) != "" {
			appendLog("backup", strings.TrimSpace(out))
		}
		if bErr != nil {
			errTxt := firstNonEmptyStr(strings.TrimSpace(stderr), bErr.Error())
			appendLog("backup", "备份失败: "+errTxt)
			return finish("failed", "backup", "备份失败: "+errTxt, "")
		}
	}

	// 2. 拉取制品（URL / Git / Docker）
	switch strings.ToLower(strings.TrimSpace(release.ArtifactType)) {
	case "url":
		if urlStr := strings.TrimSpace(release.ArtifactURL); urlStr != "" {
			targetDir := firstNonEmptyStr(deployDir, "/tmp/lazyops-deploy")
			appendLog("deploy", fmt.Sprintf("下载制品包 %s -> %s", urlStr, targetDir))
			dlCmd := fmt.Sprintf(`set -e
mkdir -p '%s'
cd '%s'
FNAME="$(basename '%s' | cut -d'?' -f1)"
[ -z "$FNAME" ] && FNAME="artifact.pkg"
if command -v curl >/dev/null 2>&1; then
  curl -fsSL '%s' -o "$FNAME"
else
  wget -qO "$FNAME" '%s'
fi
ls -lh "$FNAME"
case "$FNAME" in
  *.tar.gz|*.tgz) tar -xzf "$FNAME" ;;
  *.zip) command -v unzip >/dev/null 2>&1 && unzip -qo "$FNAME" ;;
esac
`, escapeSingleQuote(targetDir), escapeSingleQuote(targetDir), escapeSingleQuote(urlStr), escapeSingleQuote(urlStr), escapeSingleQuote(urlStr))
			out, stderr, dlErr := client.Execute(dlCmd)
			if strings.TrimSpace(out) != "" {
				appendLog("deploy", strings.TrimSpace(out))
			}
			if dlErr != nil {
				errTxt := firstNonEmptyStr(strings.TrimSpace(stderr), dlErr.Error())
				appendLog("deploy", "制品下载失败: "+errTxt)
				return h.handleDeployFailure(release, host, entry, client, vars, backupPath, "deploy", "制品下载失败: "+errTxt, appendLog, finish)
			}
		}
	case "git":
		if repo := strings.TrimSpace(release.ArtifactURL); repo != "" {
			targetDir := firstNonEmptyStr(deployDir, "/tmp/lazyops-deploy")
			ver := firstNonEmptyStr(release.Version, "main")
			appendLog("deploy", fmt.Sprintf("拉取 Git 仓库 %s (%s) -> %s", repo, ver, targetDir))
			gitCmd := fmt.Sprintf(`set -e
if [ -d '%s/.git' ]; then
  cd '%s'
  git fetch --all --tags
  git checkout '%s'
  git pull --ff-only 2>/dev/null || true
else
  mkdir -p '%s'
  git clone '%s' '%s'
  cd '%s'
  git checkout '%s'
fi
git rev-parse --short HEAD
`, escapeSingleQuote(targetDir), escapeSingleQuote(targetDir), escapeSingleQuote(ver),
				escapeSingleQuote(targetDir), escapeSingleQuote(repo), escapeSingleQuote(targetDir),
				escapeSingleQuote(targetDir), escapeSingleQuote(ver))
			out, stderr, gErr := client.Execute(gitCmd)
			if strings.TrimSpace(out) != "" {
				appendLog("deploy", strings.TrimSpace(out))
			}
			if gErr != nil {
				errTxt := firstNonEmptyStr(strings.TrimSpace(stderr), gErr.Error())
				appendLog("deploy", "Git 拉取失败: "+errTxt)
				return h.handleDeployFailure(release, host, entry, client, vars, backupPath, "deploy", "Git 拉取失败: "+errTxt, appendLog, finish)
			}
		}
	case "docker":
		if img := strings.TrimSpace(release.ArtifactURL); img != "" {
			fullImg := img
			if !strings.Contains(img, ":") && strings.TrimSpace(release.Version) != "" {
				fullImg = img + ":" + strings.TrimSpace(release.Version)
			}
			appendLog("deploy", "拉取镜像 "+fullImg)
			out, stderr, dErr := client.Execute(fmt.Sprintf("set -e\ndocker pull '%s'", escapeSingleQuote(fullImg)))
			if strings.TrimSpace(out) != "" {
				appendLog("deploy", strings.TrimSpace(out))
			}
			if dErr != nil {
				errTxt := firstNonEmptyStr(strings.TrimSpace(stderr), dErr.Error())
				appendLog("deploy", "镜像拉取失败: "+errTxt)
				return h.handleDeployFailure(release, host, entry, client, vars, backupPath, "deploy", "镜像拉取失败: "+errTxt, appendLog, finish)
			}
		}
	}

	// 3. 执行前置脚本
	if strings.TrimSpace(release.PreScript) != "" {
		appendLog("deploy", "执行发布前置脚本...")
		script := renderReleaseScript(release.PreScript, vars)
		out, stderr, pErr := client.Execute(script)
		if strings.TrimSpace(out) != "" {
			appendLog("deploy", strings.TrimSpace(out))
		}
		if pErr != nil {
			errTxt := firstNonEmptyStr(strings.TrimSpace(stderr), pErr.Error())
			appendLog("deploy", "前置脚本失败: "+errTxt)
			return h.handleDeployFailure(release, host, entry, client, vars, backupPath, "deploy", "前置脚本失败: "+errTxt, appendLog, finish)
		}
	}

	// 4. 执行发布脚本
	if strings.TrimSpace(release.DeployScript) != "" {
		appendLog("deploy", "执行应用发布脚本...")
		script := renderReleaseScript(release.DeployScript, vars)
		out, stderr, dErr := client.Execute(script)
		if strings.TrimSpace(out) != "" {
			appendLog("deploy", strings.TrimSpace(out))
		}
		if strings.TrimSpace(stderr) != "" && dErr == nil {
			appendLog("deploy", "[stderr] "+strings.TrimSpace(stderr))
		}
		if dErr != nil {
			errTxt := firstNonEmptyStr(strings.TrimSpace(stderr), dErr.Error())
			appendLog("deploy", "发布脚本执行失败: "+errTxt)
			return h.handleDeployFailure(release, host, entry, client, vars, backupPath, "deploy", "发布脚本失败: "+errTxt, appendLog, finish)
		}
	}

	// 5. 发布后健康检查
	if hcErr := h.runHealthCheck(client, release, appendLog); hcErr != nil {
		appendLog("healthcheck", "健康检查未通过: "+hcErr.Error())
		return h.handleDeployFailure(release, host, entry, client, vars, backupPath, "healthcheck", "健康检查失败: "+hcErr.Error(), appendLog, finish)
	}

	appendLog("done", fmt.Sprintf("主机 %s(%s) 发布成功", host.Name, host.IP))
	return finish("success", "done", "", backupPath)
}

func (h *CICDHandler) runHealthCheck(client *core.SSHClient, release *CICDRelease, appendLog func(phase, text string)) error {
	hcType := strings.ToLower(strings.TrimSpace(release.HealthCheckType))
	hcVal := strings.TrimSpace(release.HealthCheckVal)
	if hcType == "" || hcType == "none" || hcVal == "" {
		return nil
	}
	timeoutSec := release.HealthTimeout
	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)
	appendLog("healthcheck", fmt.Sprintf("开始健康检查 (%s: %s，超时 %ds)...", hcType, hcVal, timeoutSec))

	var checkCmd string
	switch hcType {
	case "http":
		checkCmd = fmt.Sprintf(`if command -v curl >/dev/null 2>&1; then curl -fsS --max-time 3 '%s' >/dev/null; else wget -qO- -T 3 '%s' >/dev/null; fi`,
			escapeSingleQuote(hcVal), escapeSingleQuote(hcVal))
	case "port":
		portNum := strings.TrimLeft(hcVal, ":")
		checkCmd = fmt.Sprintf(`(ss -tlpn 2>/dev/null || netstat -tlpn 2>/dev/null) | grep -E ':%s[[:space:]]' >/dev/null`, escapeSingleQuote(portNum))
	case "cmd":
		checkCmd = hcVal
	default:
		return nil
	}

	attempt := 0
	for {
		attempt++
		_, _, err := client.Execute(checkCmd)
		if err == nil {
			appendLog("healthcheck", fmt.Sprintf("健康检查通过（第 %d 次探测）", attempt))
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("超过 %ds 仍未通过探测（共尝试 %d 次）", timeoutSec, attempt)
		}
		time.Sleep(2 * time.Second)
	}
}

func (h *CICDHandler) handleDeployFailure(
	release *CICDRelease,
	host *cmdb.Host,
	entry *CICDReleaseHostLog,
	client *core.SSHClient,
	vars map[string]string,
	backupPath, phase, errMsg string,
	appendLog func(phase, text string),
	finish func(status, phase, errMsg, backupPath string) bool,
) bool {
	if release.AutoRollback && (backupPath != "" || strings.TrimSpace(release.RollbackScript) != "") {
		appendLog("rollback", "触发失败自动回滚...")
		if rbErr := h.execRollbackOnClient(client, release, vars, backupPath, appendLog); rbErr != nil {
			appendLog("rollback", "自动回滚失败: "+rbErr.Error())
		} else {
			appendLog("rollback", "已自动回滚至备份版本")
			return finish("rolled_back", "rollback", errMsg+"（已自动回滚）", backupPath)
		}
	}
	return finish("failed", phase, errMsg, backupPath)
}

func (h *CICDHandler) execRollbackOnClient(client *core.SSHClient, release *CICDRelease, vars map[string]string, backupPath string, appendLog func(phase, text string)) error {
	deployDir := strings.TrimSpace(release.DeployDir)
	if backupPath != "" && deployDir != "" {
		appendLog("rollback", fmt.Sprintf("从备份目录恢复 %s -> %s", backupPath, deployDir))
		restoreCmd := fmt.Sprintf(`set -e
if [ -d '%s' ]; then
  mkdir -p '%s'
  cp -a '%s/.' '%s/'
  echo "RESTORE_OK"
else
  echo "BACKUP_NOT_FOUND"
fi`, escapeSingleQuote(backupPath), escapeSingleQuote(deployDir), escapeSingleQuote(backupPath), escapeSingleQuote(deployDir))
		out, stderr, err := client.Execute(restoreCmd)
		if strings.TrimSpace(out) != "" {
			appendLog("rollback", strings.TrimSpace(out))
		}
		if err != nil {
			return fmt.Errorf("恢复备份目录失败: %s", firstNonEmptyStr(strings.TrimSpace(stderr), err.Error()))
		}
	}
	if strings.TrimSpace(release.RollbackScript) != "" {
		appendLog("rollback", "执行回滚脚本...")
		out, stderr, err := client.Execute(renderReleaseScript(release.RollbackScript, vars))
		if strings.TrimSpace(out) != "" {
			appendLog("rollback", strings.TrimSpace(out))
		}
		if err != nil {
			return fmt.Errorf("回滚脚本失败: %s", firstNonEmptyStr(strings.TrimSpace(stderr), err.Error()))
		}
	}
	return nil
}

// executeHostRollback 真实 SSH 执行主机回滚
func (h *CICDHandler) executeHostRollback(c *gin.Context, release *CICDRelease) {
	hostIDs := parseReleaseHostIDs(release.HostIDs)
	if len(hostIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "该发布单未绑定主机"})
		return
	}
	var hosts []cmdb.Host
	if err := h.db.Preload("Credential").Where("id IN ?", hostIDs).Find(&hosts).Error; err != nil || len(hosts) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未找到目标主机"})
		return
	}

	// 查找每台主机最近一次发布的 backup_path
	backupByHost := make(map[string]string)
	var prevLogs []CICDReleaseHostLog
	_ = h.db.Where("release_id = ? AND action = ? AND backup_path <> ''", release.ID, "deploy").Order("created_at DESC").Find(&prevLogs).Error
	for _, pl := range prevLogs {
		if _, ok := backupByHost[pl.HostID]; !ok {
			backupByHost[pl.HostID] = pl.BackupPath
		}
	}

	now := time.Now()
	success := 0
	failed := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)

	for _, host := range hosts {
		wg.Add(1)
		go func(target cmdb.Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			start := time.Now()
			var buf strings.Builder
			entry := CICDReleaseHostLog{
				ReleaseID:  release.ID,
				Action:     "rollback",
				BatchNo:    1,
				HostID:     target.ID,
				HostName:   target.Name,
				HostIP:     target.IP,
				HostPort:   target.Port,
				Phase:      "rollback",
				Status:     "running",
				BackupPath: backupByHost[target.ID],
				StartedAt:  &start,
			}
			_ = h.db.Create(&entry).Error
			appendLog := func(phase, text string) {
				buf.WriteString(fmt.Sprintf("[%s][%s] %s\n", time.Now().Format("15:04:05"), phase, text))
			}

			client, err := h.buildHostSSHClient(&target, 20*time.Second)
			if err != nil {
				appendLog("rollback", err.Error())
				end := time.Now()
				h.db.Model(&entry).Updates(map[string]interface{}{
					"status": "failed", "error": err.Error(), "output": buf.String(), "finished_at": &end, "duration_ms": end.Sub(start).Milliseconds(),
				})
				mu.Lock()
				failed++
				mu.Unlock()
				return
			}

			vars := map[string]string{
				"APP_NAME":    release.Name,
				"VERSION":     firstNonEmptyStr(release.Version, "latest"),
				"ENVIRONMENT": firstNonEmptyStr(release.Environment, "prod"),
				"DEPLOY_DIR":  strings.TrimSpace(release.DeployDir),
				"BACKUP_DIR":  backupByHost[target.ID],
				"HOST_NAME":   target.Name,
				"HOST_IP":     target.IP,
			}
			rbErr := h.execRollbackOnClient(client, release, vars, backupByHost[target.ID], appendLog)
			if rbErr == nil {
				rbErr = h.runHealthCheck(client, release, appendLog)
			}
			end := time.Now()
			if rbErr != nil {
				appendLog("rollback", "回滚失败: "+rbErr.Error())
				h.db.Model(&entry).Updates(map[string]interface{}{
					"status": "failed", "error": rbErr.Error(), "output": buf.String(), "finished_at": &end, "duration_ms": end.Sub(start).Milliseconds(),
				})
				mu.Lock()
				failed++
				mu.Unlock()
				return
			}
			appendLog("done", "回滚并验证成功")
			h.db.Model(&entry).Updates(map[string]interface{}{
				"phase": "done", "status": "rolled_back", "output": buf.String(), "finished_at": &end, "duration_ms": end.Sub(start).Milliseconds(),
			})
			mu.Lock()
			success++
			mu.Unlock()
		}(host)
	}
	wg.Wait()

	status := 2 // 已回滚
	if failed > 0 && success == 0 {
		status = 3
	}
	summary := fmt.Sprintf("回滚完成：成功 %d 台，失败 %d 台", success, failed)
	h.db.Model(release).Updates(map[string]interface{}{
		"status":      status,
		"summary":     summary,
		"finished_at": &now,
	})
	log.Printf("[CICD] host rollback finished release=%s success=%d failed=%d", release.ID, success, failed)

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": summary,
		"data": gin.H{
			"release_id": release.ID,
			"success":    success,
			"failed":     failed,
		},
	})
}

func escapeSingleQuote(s string) string {
	return strings.ReplaceAll(s, `'`, `'\''`)
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
