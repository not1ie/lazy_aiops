package cmdb

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// DistributeSSLCertToHosts 将 SSL 证书 PEM 与私钥并发热分发到多台 Nginx/Web 主机并执行 nginx -t && reload
func (h *HostHandler) DistributeSSLCertToHosts(c *gin.Context) {
	var req struct {
		HostIDs       []string `json:"host_ids" binding:"required"`
		CertPEM       string   `json:"cert_pem" binding:"required"`
		KeyPEM        string   `json:"key_pem" binding:"required"`
		CertPath      string   `json:"cert_path" binding:"required"`
		KeyPath       string   `json:"key_path" binding:"required"`
		ReloadCommand string   `json:"reload_command"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.HostIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择目标主机并填写完整的证书 PEM、私钥与远端路径"})
		return
	}
	certPath := strings.TrimSpace(req.CertPath)
	keyPath := strings.TrimSpace(req.KeyPath)
	if !strings.HasPrefix(certPath, "/") || !strings.HasPrefix(keyPath, "/") || strings.Contains(certPath, "..") || strings.Contains(keyPath, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "证书与私钥路径必须为合法绝对路径"})
		return
	}
	reloadCmd := strings.TrimSpace(req.ReloadCommand)
	if reloadCmd == "" {
		reloadCmd = "nginx -t && nginx -s reload"
	}
	if dangerous, reason := checkDangerousCommand(reloadCmd); dangerous {
		c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "重载命令被高危安全策略拦截: " + reason})
		return
	}

	var hosts []Host
	if err := h.db.Preload("Credential").Where("id IN ?", req.HostIDs).Find(&hosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	certB64 := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(req.CertPEM) + "\n"))
	keyB64 := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(req.KeyPEM) + "\n"))

	script := fmt.Sprintf(`set -e
mkdir -p '%s' '%s'
if [ -f '%s' ]; then cp -a '%s' '%s.bak.'$(date +%%Y%%m%%d%%H%%M%%S); fi
if [ -f '%s' ]; then cp -a '%s' '%s.bak.'$(date +%%Y%%m%%d%%H%%M%%S); fi
cat <<'__CERT_B64__' | base64 -d > '%s'
%s
__CERT_B64__
cat <<'__KEY_B64__' | base64 -d > '%s'
%s
__KEY_B64__
chmod 0644 '%s'
chmod 0600 '%s'
%s
echo "SSL_DISTRIBUTE_OK"
`,
		escapeLogSingleQuote(path.Dir(certPath)), escapeLogSingleQuote(path.Dir(keyPath)),
		escapeLogSingleQuote(certPath), escapeLogSingleQuote(certPath), escapeLogSingleQuote(certPath),
		escapeLogSingleQuote(keyPath), escapeLogSingleQuote(keyPath), escapeLogSingleQuote(keyPath),
		escapeLogSingleQuote(certPath), certB64,
		escapeLogSingleQuote(keyPath), keyB64,
		escapeLogSingleQuote(certPath),
		escapeLogSingleQuote(keyPath),
		reloadCmd,
	)

	results := make([]HostExecResult, len(hosts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, host := range hosts {
		wg.Add(1)
		go func(idx int, target Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = h.execSingleHost(target, script, 45*time.Second)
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
		"code":    0,
		"message": fmt.Sprintf("SSL 证书热分发完成：成功 %d 台，失败 %d 台", okCnt, failCnt),
		"data": BatchExecResponse{
			TotalCount:   len(hosts),
			SuccessCount: okCnt,
			FailedCount:  failCnt,
			Results:      results,
		},
	})
}

// IssueAliyunACMECert 通过已纳管阿里云 DNS 凭据在目标主机上自动执行 acme.sh DNS-01 签发/续签证书并可选重载 Nginx
func (h *HostHandler) IssueAliyunACMECert(c *gin.Context) {
	var req struct {
		AccountID     string `json:"account_id" binding:"required"`
		HostID        string `json:"host_id" binding:"required"`
		Domain        string `json:"domain" binding:"required"` // 支持泛域名 *.example.com
		CertPath      string `json:"cert_path"`
		KeyPath       string `json:"key_path"`
		ReloadCommand string `json:"reload_command"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请选择阿里云账号、执行主机并填写域名"})
		return
	}
	domain := strings.TrimSpace(req.Domain)
	if !safeShellKeywordRe.MatchString(strings.ReplaceAll(domain, "*", "x")) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "域名格式不合法"})
		return
	}
	var acct CloudAccount
	if err := h.db.First(&acct, "id = ?", req.AccountID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "阿里云账号不存在"})
		return
	}
	ak, sk := h.resolveCloudCredentials(&acct)
	if ak == "" || sk == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "所选云账号缺少 AccessKey / SecretKey"})
		return
	}
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", req.HostID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "目标执行主机不存在"})
		return
	}

	certPath := firstNonEmpty(strings.TrimSpace(req.CertPath), fmt.Sprintf("/etc/nginx/ssl/%s.fullchain.pem", strings.TrimPrefix(domain, "*.")))
	keyPath := firstNonEmpty(strings.TrimSpace(req.KeyPath), fmt.Sprintf("/etc/nginx/ssl/%s.key", strings.TrimPrefix(domain, "*.")))
	reloadCmd := firstNonEmpty(strings.TrimSpace(req.ReloadCommand), "nginx -t && nginx -s reload")

	script := fmt.Sprintf(`set -e
ACME_BIN="$HOME/.acme.sh/acme.sh"
if [ ! -x "$ACME_BIN" ]; then
  curl -sS https://get.acme.sh | sh -s email=ops@%s >/dev/null 2>&1 || true
fi
if [ ! -x "$ACME_BIN" ]; then
  echo "目标主机未安装 acme.sh 且自动下载失败，请先手动安装 acme.sh"
  exit 1
fi
export Ali_Key='%s'
export Ali_Secret='%s'
mkdir -p '%s' '%s'
"$ACME_BIN" --set-default-ca --server letsencrypt >/dev/null 2>&1 || true
"$ACME_BIN" --issue --dns dns_ali -d '%s' --force
"$ACME_BIN" --install-cert -d '%s' --fullchain-file '%s' --key-file '%s' --reloadcmd '%s'
`,
		escapeLogSingleQuote(strings.TrimPrefix(domain, "*.")),
		escapeLogSingleQuote(ak),
		escapeLogSingleQuote(sk),
		escapeLogSingleQuote(path.Dir(certPath)),
		escapeLogSingleQuote(path.Dir(keyPath)),
		escapeLogSingleQuote(domain),
		escapeLogSingleQuote(domain),
		escapeLogSingleQuote(certPath),
		escapeLogSingleQuote(keyPath),
		escapeLogSingleQuote(reloadCmd),
	)

	res := h.execSingleHost(host, script, 180*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "ACME 自动签发失败: " + firstNonEmpty(res.Error, res.Stderr),
			"data":    res,
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("证书 %s 已通过阿里云 DNS-01 自动签发并部署到 %s", domain, host.Name),
		"data":    res,
	})
}
