package cmdb

import (
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const pkgBackupBaseDir = "/tmp/lazyops-pkg-backups"

func (h *HostHandler) uploadStreamViaSFTP(host Host, remoteTmpPath string, reader io.Reader) (int64, error) {
	if host.Credential == nil {
		return 0, fmt.Errorf("主机未关联有效 SSH 凭据")
	}
	credCopy := *host.Credential
	if err := DecryptCredentialFields(h.secretKey, &credCopy); err != nil {
		return 0, fmt.Errorf("解密凭据失败: %w", err)
	}
	user := strings.TrimSpace(credCopy.Username)
	if user == "" {
		user = "root"
	}
	port := host.Port
	if port <= 0 {
		port = 22
	}
	sshCfg, err := core.BuildCompatSSHClientConfig(user, credCopy.Password, credCopy.PrivateKey, credCopy.Passphrase, 15*time.Second)
	if err != nil {
		return 0, err
	}
	conn, err := ssh.Dial("tcp", fmt.Sprintf("%s:%d", host.IP, port), sshCfg)
	if err != nil {
		return 0, fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer conn.Close()

	sc, err := sftp.NewClient(conn)
	if err != nil {
		return 0, fmt.Errorf("SFTP 初始化失败: %w", err)
	}
	defer sc.Close()

	_ = sc.MkdirAll(path.Dir(remoteTmpPath))
	dst, err := sc.Create(remoteTmpPath)
	if err != nil {
		return 0, fmt.Errorf("创建远端临时文件失败: %w", err)
	}
	defer dst.Close()

	n, err := io.Copy(dst, reader)
	if err != nil {
		return n, fmt.Errorf("SFTP 传输中断: %w", err)
	}
	return n, nil
}

func safePkgSlug(s string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
	out := re.ReplaceAllString(strings.TrimSpace(s), "_")
	out = strings.Trim(out, "._-")
	if out == "" {
		return "app"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

// DeployHostPackage 主机直传大包发布（支持 .jar 更新后端 / .war 更新 Tomcat / .zip|.tar.gz 更新前端静态站点），自动备份旧版保留最近 5 份并重启服务
func (h *HostHandler) DeployHostPackage(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请上传发布包文件 (.jar / .war / .zip / .tar.gz)"})
		return
	}
	if fileHeader.Size > 256*1024*1024 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "单次上传发布包不能超过 256MB"})
		return
	}

	pkgType := strings.ToLower(strings.TrimSpace(c.PostForm("pkg_type"))) // jar | war | frontend
	if pkgType == "" {
		lowName := strings.ToLower(fileHeader.Filename)
		switch {
		case strings.HasSuffix(lowName, ".jar"):
			pkgType = "jar"
		case strings.HasSuffix(lowName, ".war"):
			pkgType = "war"
		default:
			pkgType = "frontend"
		}
	}

	targetPath := strings.TrimSpace(c.PostForm("target_path"))
	if targetPath == "" || !strings.HasPrefix(targetPath, "/") || strings.Contains(targetPath, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请填写合法的远端部署绝对路径"})
		return
	}
	serviceName := strings.TrimSuffix(strings.TrimSpace(c.PostForm("service_name")), ".service")
	if serviceName != "" && !safeSystemdUnitRe.MatchString(serviceName) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "关联服务名格式不合法"})
		return
	}
	restartCmd := strings.TrimSpace(c.PostForm("restart_command"))
	if restartCmd != "" {
		if dangerous, reason := checkDangerousCommand(restartCmd); dangerous {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "重启命令被高危安全策略拦截: " + reason})
			return
		}
	}

	// 1. 流式 SFTP 上传到远端临时文件
	srcFile, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "打开上传文件失败"})
		return
	}
	defer srcFile.Close()

	ts := time.Now().Format("20060102_150405")
	origBase := path.Base(fileHeader.Filename)
	tmpRemote := fmt.Sprintf("/tmp/lazyops-upload/%s_%s", ts, safePkgSlug(origBase))
	startUpload := time.Now()
	written, err := h.uploadStreamViaSFTP(host, tmpRemote, srcFile)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "上传发布包到目标主机失败: " + err.Error()})
		return
	}
	uploadMs := time.Since(startUpload).Milliseconds()

	// 2. 构造备份 + 原子部署 + 重启 + 状态验证脚本
	var finalTarget string
	var backupSlug string
	var deployCmd string

	switch pkgType {
	case "jar", "war":
		finalTarget = targetPath
		if strings.HasSuffix(finalTarget, "/") {
			finalTarget = path.Join(finalTarget, origBase)
		}
		backupSlug = safePkgSlug(path.Base(finalTarget))
		backupDir := fmt.Sprintf("%s/%s", pkgBackupBaseDir, backupSlug)
		backupFile := fmt.Sprintf("%s/%s_%s", backupDir, ts, path.Base(finalTarget))
		escTmp := escapeLogSingleQuote(tmpRemote)
		escDst := escapeLogSingleQuote(finalTarget)
		escDstDir := escapeLogSingleQuote(path.Dir(finalTarget))
		escBakDir := escapeLogSingleQuote(backupDir)
		escBakFile := escapeLogSingleQuote(backupFile)

		deployCmd = fmt.Sprintf(`set -e
mkdir -p '%s' '%s'
if [ -f '%s' ]; then
  cp -a '%s' '%s'
  echo "BACKUP_CREATED=%s"
  ls -1dt '%s'/* 2>/dev/null | tail -n +6 | xargs -r rm -f
fi
mv -f '%s' '%s'
chmod 0644 '%s'
ls -lh '%s'
`, escDstDir, escBakDir, escDst, escDst, escBakFile, escBakFile, escBakDir, escTmp, escDst, escDst, escDst)

	default: // frontend (.zip / .tar.gz / .tgz)
		finalTarget = strings.TrimRight(targetPath, "/")
		if finalTarget == "" {
			finalTarget = "/var/www/html"
		}
		backupSlug = "fe_" + safePkgSlug(path.Base(finalTarget))
		backupDir := fmt.Sprintf("%s/%s", pkgBackupBaseDir, backupSlug)
		backupFile := fmt.Sprintf("%s/%s_frontend.tar.gz", backupDir, ts)
		stageDir := fmt.Sprintf("/tmp/lazyops-stage/%s", ts)
		escTmp := escapeLogSingleQuote(tmpRemote)
		escDst := escapeLogSingleQuote(finalTarget)
		escBakDir := escapeLogSingleQuote(backupDir)
		escBakFile := escapeLogSingleQuote(backupFile)
		escStage := escapeLogSingleQuote(stageDir)
		lowName := strings.ToLower(origBase)

		extractLine := fmt.Sprintf(`tar -xzf '%s' -C '%s'`, escTmp, escStage)
		if strings.HasSuffix(lowName, ".zip") {
			extractLine = fmt.Sprintf(`unzip -oq '%s' -d '%s'`, escTmp, escStage)
		}

		deployCmd = fmt.Sprintf(`set -e
mkdir -p '%s' '%s' '%s'
if [ -d '%s' ] && [ "$(ls -A '%s' 2>/dev/null)" ]; then
  tar -czf '%s' -C '%s' . 2>/dev/null || true
  echo "BACKUP_CREATED=%s"
  ls -1dt '%s'/*.tar.gz 2>/dev/null | tail -n +6 | xargs -r rm -f
fi
%s
SRC_DIR='%s'
if [ -d '%s/dist' ] && [ "$(ls -1 '%s' | wc -l)" -eq 1 ]; then
  SRC_DIR='%s/dist'
elif [ -d '%s/build' ] && [ "$(ls -1 '%s' | wc -l)" -eq 1 ]; then
  SRC_DIR='%s/build'
fi
cp -rf "$SRC_DIR"/. '%s'/
rm -rf '%s' '%s'
echo "FRONTEND_DEPLOYED=%s"
`,
			escDst, escBakDir, escStage,
			escDst, escDst, escBakFile, escDst, escBakFile, escBakDir,
			extractLine,
			escStage, escStage, escStage, escStage, escStage, escStage, escStage,
			escDst, escStage, escTmp, escDst,
		)
	}

	// 附加重启与启动状态回显
	var postBlock strings.Builder
	if serviceName != "" {
		escSvc := escapeLogSingleQuote(serviceName)
		postBlock.WriteString(fmt.Sprintf(`
echo "--- 重启关联服务: %s ---"
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl restart '%s' 2>&1
  sleep 2
  systemctl status '%s' --no-pager -l 2>&1 | head -n 20 || true
  echo "--- 服务最新日志 ---"
  journalctl -u '%s' -n 30 --no-pager 2>&1 || true
else
  service '%s' restart 2>&1
  sleep 2
  service '%s' status 2>&1 || true
fi
`, escSvc, escSvc, escSvc, escSvc, escSvc, escSvc))
	} else if restartCmd != "" {
		postBlock.WriteString("\necho '--- 执行自定义重启/重载命令 ---'\n")
		postBlock.WriteString(restartCmd + "\n")
	}

	fullScript := "sh -c '" + escapeLogSingleQuote(deployCmd+postBlock.String()) + "'"
	execRes := h.execSingleHost(host, fullScript, 120*time.Second)

	if execRes.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "包已上传但部署/重启阶段出错: " + firstNonEmpty(execRes.Error, execRes.Stderr),
			"data": gin.H{
				"upload_bytes": written,
				"upload_ms":    uploadMs,
				"target_path":  finalTarget,
				"stdout":       execRes.Stdout,
				"stderr":       execRes.Stderr,
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已在 %s 成功更新 %s（上传 %.2f MB，耗时 %dms）", host.Name, finalTarget, float64(written)/(1024*1024), uploadMs+execRes.DurationMs),
		"data": gin.H{
			"pkg_type":     pkgType,
			"target_path":  finalTarget,
			"upload_bytes": written,
			"upload_ms":    uploadMs,
			"deploy_ms":    execRes.DurationMs,
			"stdout":       strings.TrimSpace(execRes.Stdout),
			"stderr":       strings.TrimSpace(execRes.Stderr),
		},
	})
}

// ListHostDeployBackups 列出主机上保留的历史发布备份包（用于一键回滚）
func (h *HostHandler) ListHostDeployBackups(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	cmd := fmt.Sprintf(`sh -c 'if [ -d '%s' ]; then find '%s' -maxdepth 2 -type f -printf "%%T@|%%s|%%p\n" 2>/dev/null | sort -rn | head -n 30; fi'`, pkgBackupBaseDir, pkgBackupBaseDir)
	res := h.execSingleHost(host, cmd, 15*time.Second)

	type backupFileItem struct {
		Path      string `json:"path"`
		Name      string `json:"name"`
		Group     string `json:"group"`
		SizeBytes int64  `json:"size_bytes"`
		SizeHuman string `json:"size_human"`
		ModTime   string `json:"mod_time"`
	}
	var items []backupFileItem
	for _, line := range strings.Split(res.Stdout, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(parts) != 3 {
			continue
		}
		var tsFloat float64
		var sz int64
		_, _ = fmt.Sscanf(parts[0], "%f", &tsFloat)
		_, _ = fmt.Sscanf(parts[1], "%d", &sz)
		fp := parts[2]
		sizeHuman := fmt.Sprintf("%.2f MB", float64(sz)/(1024*1024))
		if sz < 1024*1024 {
			sizeHuman = fmt.Sprintf("%.1f KB", float64(sz)/1024.0)
		}
		items = append(items, backupFileItem{
			Path:      fp,
			Name:      path.Base(fp),
			Group:     path.Base(path.Dir(fp)),
			SizeBytes: sz,
			SizeHuman: sizeHuman,
			ModTime:   time.Unix(int64(tsFloat), 0).Format("2006-01-02 15:04:05"),
		})
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": items})
}

// RollbackHostDeployBackup 一键从历史备份还原并重启关联服务
func (h *HostHandler) RollbackHostDeployBackup(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		BackupPath     string `json:"backup_path" binding:"required"`
		TargetPath     string `json:"target_path" binding:"required"`
		PkgType        string `json:"pkg_type"`
		ServiceName    string `json:"service_name"`
		RestartCommand string `json:"restart_command"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择备份文件和目标还原路径"})
		return
	}
	if !strings.HasPrefix(req.BackupPath, pkgBackupBaseDir+"/") || strings.Contains(req.BackupPath, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "备份路径不合法"})
		return
	}
	if !strings.HasPrefix(req.TargetPath, "/") || strings.Contains(req.TargetPath, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "目标还原路径不合法"})
		return
	}

	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	escBak := escapeLogSingleQuote(req.BackupPath)
	escDst := escapeLogSingleQuote(req.TargetPath)
	var cmd string
	if req.PkgType == "frontend" || strings.HasSuffix(req.BackupPath, "_frontend.tar.gz") {
		cmd = fmt.Sprintf(`set -e
mkdir -p '%s'
tar -xzf '%s' -C '%s'
echo "ROLLBACK_OK=%s"
`, escDst, escBak, escDst, escDst)
	} else {
		cmd = fmt.Sprintf(`set -e
cp -af '%s' '%s'
echo "ROLLBACK_OK=%s"
`, escBak, escDst, escDst)
	}

	svc := strings.TrimSuffix(strings.TrimSpace(req.ServiceName), ".service")
	if svc != "" && safeSystemdUnitRe.MatchString(svc) {
		escSvc := escapeLogSingleQuote(svc)
		cmd += fmt.Sprintf(`
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl restart '%s' 2>&1
else
  service '%s' restart 2>&1
fi
`, escSvc, escSvc)
	} else if rc := strings.TrimSpace(req.RestartCommand); rc != "" {
		if dangerous, reason := checkDangerousCommand(rc); !dangerous {
			cmd += "\n" + rc + "\n"
		} else {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "重启命令被安全策略拦截: " + reason})
			return
		}
	}

	res := h.execSingleHost(host, "sh -c '"+escapeLogSingleQuote(cmd)+"'", 60*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "回滚失败: " + firstNonEmpty(res.Error, res.Stderr)})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已在 %s 成功回滚至 %s", host.Name, path.Base(req.BackupPath)),
		"data":    gin.H{"output": strings.TrimSpace(res.Stdout)},
	})
}
