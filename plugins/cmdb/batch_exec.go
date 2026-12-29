package cmdb

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
)

type BatchExecRequest struct {
	HostIDs        []string `json:"host_ids" binding:"required"`
	Mode           string   `json:"mode"` // command (default) | script
	Command        string   `json:"command"`
	ScriptContent  string   `json:"script_content"`
	RemotePath     string   `json:"remote_path"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	ForceConfirm   bool     `json:"force_confirm"`
}

type HostExecResult struct {
	HostID     string `json:"host_id"`
	Hostname   string `json:"hostname"`
	IP         string `json:"ip"`
	Port       int    `json:"port"`
	Status     string `json:"status"` // success, failed, skipped
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

type BatchExecResponse struct {
	TotalCount   int              `json:"total_count"`
	SuccessCount int              `json:"success_count"`
	FailedCount  int              `json:"failed_count"`
	IsDangerous  bool             `json:"is_dangerous"`
	DangerReason string           `json:"danger_reason,omitempty"`
	Results      []HostExecResult `json:"results"`
}

// 常见高危命令黑名单检测正则
var dangerousPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\brm\s+-[rRfF]*\s+(/|\*|/\*)`),
	regexp.MustCompile(`(?i)\bmkfs\b`),
	regexp.MustCompile(`(?i)\bdd\s+if=`),
	regexp.MustCompile(`(?i)>\s*/dev/sd[a-z]`),
	regexp.MustCompile(`(?i)\bdrop\s+database\b`),
	regexp.MustCompile(`(?i)\btruncate\s+table\b`),
	regexp.MustCompile(`(?i)\biptables\s+-F\b`),
	regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`), // fork bomb
	regexp.MustCompile(`(?i)\bshutdown\b`),
	regexp.MustCompile(`(?i)\binit\s+0\b`),
	regexp.MustCompile(`(?i)\breboot\b`),
}

func checkDangerousCommand(cmd string) (bool, string) {
	trimmed := strings.TrimSpace(cmd)
	for _, p := range dangerousPatterns {
		if p.MatchString(trimmed) {
			return true, fmt.Sprintf("检测到潜在高危破坏性指令 [%s]，执行可能会导致系统崩溃或数据丢失", p.String())
		}
	}
	return false, ""
}

// BatchExec 执行主机批量命令下发
func (h *HostHandler) BatchExec(c *gin.Context) {
	var req BatchExecRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}

	if len(req.HostIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请至少选择一台目标主机"})
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "command"
	}
	var actualCommand string
	var checkText string
	if mode == "script" {
		script := strings.TrimSpace(req.ScriptContent)
		if script == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "脚本内容不能为空"})
			return
		}
		remotePath := strings.TrimSpace(req.RemotePath)
		if remotePath == "" {
			remotePath = fmt.Sprintf("/tmp/lazyops_batch_%d.sh", time.Now().Unix())
		}
		// 防路径注入：限制不能包含换行或引号
		if strings.ContainsAny(remotePath, "\n\r'\"`$;|&") {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "远程脚本路径包含非法字符"})
			return
		}
		checkText = script
		actualCommand = fmt.Sprintf("cat <<'__LAZYOPS_BATCH_EOF__' > '%s'\n%s\n__LAZYOPS_BATCH_EOF__\nchmod +x '%s' && bash '%s'", remotePath, script, remotePath, remotePath)
	} else {
		req.Command = strings.TrimSpace(req.Command)
		if req.Command == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "执行命令不能为空"})
			return
		}
		checkText = req.Command
		actualCommand = req.Command
	}

	// 1. 高危命令拦截检查
	isDangerous, dangerReason := checkDangerousCommand(checkText)
	if isDangerous && !req.ForceConfirm {
		c.JSON(http.StatusOK, gin.H{
			"code": 403,
			"data": BatchExecResponse{
				TotalCount:   len(req.HostIDs),
				IsDangerous:  true,
				DangerReason: dangerReason,
				Results:      make([]HostExecResult, 0),
			},
			"message": "高危命令被系统安全策略拦截，请输入 CONFIRM 完成二次确认后再执行",
		})
		return
	}

	// 2. 加载目标主机及凭据
	var hosts []Host
	if err := h.db.Preload("Credential").Where("id IN ?", req.HostIDs).Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询主机失败: " + err.Error()})
		return
	}

	timeout := 20 * time.Second
	if req.TimeoutSeconds > 0 && req.TimeoutSeconds <= 300 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}

	// 3. 并发执行 SSH 命令
	results := make([]HostExecResult, len(hosts))
	var wg sync.WaitGroup

	for i, host := range hosts {
		wg.Add(1)
		go func(idx int, target Host) {
			defer wg.Done()
			results[idx] = h.execSingleHost(target, actualCommand, timeout)
		}(i, host)
	}

	wg.Wait()

	successCount := 0
	failedCount := 0
	for _, r := range results {
		if r.Status == "success" {
			successCount++
		} else {
			failedCount++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": BatchExecResponse{
			TotalCount:   len(hosts),
			SuccessCount: successCount,
			FailedCount:  failedCount,
			IsDangerous:  isDangerous,
			DangerReason: dangerReason,
			Results:      results,
		},
		"message": fmt.Sprintf("批量执行完成: 成功 %d 台, 失败 %d 台", successCount, failedCount),
	})
}

// execSingleHost 单机 SSH 执行
func (h *HostHandler) execSingleHost(host Host, command string, timeout time.Duration) HostExecResult {
	start := time.Now()
	res := HostExecResult{
		HostID:   host.ID,
		Hostname: host.Name,
		IP:       host.IP,
		Port:     host.Port,
		Status:   "failed",
	}
	if res.Port <= 0 {
		res.Port = 22
	}

	if host.Credential == nil {
		res.DurationMs = time.Since(start).Milliseconds()
		res.Error = "主机未关联有效凭据"
		res.Stderr = res.Error
		return res
	}

	// 复制凭据以防并发冲突
	credCopy := *host.Credential
	if err := DecryptCredentialFields(h.secretKey, &credCopy); err != nil {
		res.DurationMs = time.Since(start).Milliseconds()
		res.Error = "解密凭据失败: " + err.Error()
		res.Stderr = res.Error
		return res
	}

	client := &core.SSHClient{
		Host:     host.IP,
		Port:     res.Port,
		Username: credCopy.Username,
		Password: credCopy.Password,
		Key:      credCopy.PrivateKey,
		Timeout:  timeout,
	}

	stdout, stderr, err := client.Execute(command)
	res.DurationMs = time.Since(start).Milliseconds()
	res.Stdout = stdout
	res.Stderr = stderr

	if err != nil {
		res.Error = err.Error()
		res.Status = "failed"
		res.ExitCode = 1
	} else {
		res.Status = "success"
		res.ExitCode = 0
	}

	return res
}

// BatchDistributeFile 批量分发文件到多台主机（支持权限设置与分发后置命令，单文件上限 15MB）
func (h *HostHandler) BatchDistributeFile(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请上传要分发的文件"})
		return
	}
	if fileHeader.Size > 15*1024*1024 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "批量分发单文件不能超过 15MB"})
		return
	}
	remotePath := strings.TrimSpace(c.PostForm("remote_path"))
	if remotePath == "" || !strings.HasPrefix(remotePath, "/") || strings.Contains(remotePath, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请填写合法的远端绝对路径（如 /etc/nginx/conf.d/app.conf）"})
		return
	}
	fileMode := strings.TrimSpace(c.PostForm("file_mode"))
	if fileMode == "" {
		fileMode = "0644"
	}
	if !regexp.MustCompile(`^[0-7]{3,4}$`).MatchString(fileMode) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "文件权限格式不合法（示例：0644 / 0755）"})
		return
	}
	postCmd := strings.TrimSpace(c.PostForm("post_command"))
	if postCmd != "" {
		if dangerous, reason := checkDangerousCommand(postCmd); dangerous {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "后置命令命中高危安全策略拦截: " + reason})
			return
		}
	}

	var hostIDs []string
	rawHostIDs := strings.TrimSpace(c.PostForm("host_ids"))
	if err := json.Unmarshal([]byte(rawHostIDs), &hostIDs); err != nil {
		for _, p := range strings.Split(rawHostIDs, ",") {
			if t := strings.TrimSpace(p); t != "" {
				hostIDs = append(hostIDs, t)
			}
		}
	}
	if len(hostIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择至少一台目标主机"})
		return
	}

	f, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "读取上传文件失败"})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 15*1024*1024+1))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "读取上传文件内容失败"})
		return
	}
	b64 := base64.StdEncoding.EncodeToString(data)

	var hosts []Host
	if err := h.db.Preload("Credential").Where("id IN ?", hostIDs).Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询目标主机失败: " + err.Error()})
		return
	}

	// 若目标路径以 / 结尾，自动拼上上传文件名
	finalPath := remotePath
	if strings.HasSuffix(finalPath, "/") {
		finalPath = path.Join(finalPath, path.Base(fileHeader.Filename))
	}
	parentDir := path.Dir(finalPath)
	escPath := escapeLogSingleQuote(finalPath)
	escDir := escapeLogSingleQuote(parentDir)

	var cmdBuilder strings.Builder
	cmdBuilder.WriteString("set -e\n")
	cmdBuilder.WriteString(fmt.Sprintf("mkdir -p '%s'\n", escDir))
	cmdBuilder.WriteString(fmt.Sprintf("cat <<'__LAZYOPS_FILE_B64__' | base64 -d > '%s'\n%s\n__LAZYOPS_FILE_B64__\n", escPath, b64))
	cmdBuilder.WriteString(fmt.Sprintf("chmod %s '%s'\n", fileMode, escPath))
	cmdBuilder.WriteString(fmt.Sprintf("ls -lh '%s'\n", escPath))
	if postCmd != "" {
		cmdBuilder.WriteString("echo '--- 执行后置命令 ---'\n")
		cmdBuilder.WriteString(postCmd + "\n")
	}
	fullScript := cmdBuilder.String()

	results := make([]HostExecResult, len(hosts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, host := range hosts {
		wg.Add(1)
		go func(idx int, target Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = h.execSingleHost(target, fullScript, 60*time.Second)
		}(i, host)
	}
	wg.Wait()

	okCnt, failCnt := 0, 0
	for _, r := range results {
		if r.Status == "success" {
			okCnt++
		} else {
			failCnt++
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": BatchExecResponse{
			TotalCount:   len(hosts),
			SuccessCount: okCnt,
			FailedCount:  failCnt,
			Results:      results,
		},
		"message": fmt.Sprintf("批量文件分发完成（%s -> %s）：成功 %d 台，失败 %d 台", fileHeader.Filename, finalPath, okCnt, failCnt),
	})
}
