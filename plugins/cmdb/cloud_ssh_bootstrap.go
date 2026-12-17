package cmdb

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
)

const (
	managedCloudSSHCredBaseName = "LazyOps-云主机统一免密密钥"
	managedAliyunKeyPairName    = "lazyops-managed-rsa"
)

var (
	validSSHUserRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,32}$`)

	egressIPMu        sync.Mutex
	cachedEgressIP    string
	cachedEgressIPAt  time.Time
	egressIPCacheTTL  = 5 * time.Minute
)

// CloudSSHBootstrapOptions 云主机免密 SSH 自动接入参数
type CloudSSHBootstrapOptions struct {
	AutoSetupSSH        bool   `json:"auto_setup_ssh"`
	SSHUser             string `json:"ssh_user"`
	AuthMethod          string `json:"auth_method"` // auto | cloud_assistant | password | attach_keypair
	BootstrapPassword   string `json:"bootstrap_password"`
	BootstrapPrivateKey string `json:"bootstrap_private_key"`
	AutoDetectPort      bool   `json:"auto_detect_port"`
	AllowSecurityGroup  bool   `json:"allow_security_group"`
	EgressIP            string `json:"egress_ip"`
}

// CloudSSHBootstrapResult 单台云主机免密接入执行结果
type CloudSSHBootstrapResult struct {
	ResourceID       string `json:"resource_id"`
	InstanceID       string `json:"instance_id"`
	HostID           string `json:"host_id,omitempty"`
	Name             string `json:"name"`
	IP               string `json:"ip"`
	Port             int    `json:"port"`
	SSHUser          string `json:"ssh_user"`
	CredentialID     string `json:"credential_id,omitempty"`
	CredentialName   string `json:"credential_name,omitempty"`
	Method           string `json:"method"` // cloud_assistant | password_bootstrap | attach_keypair | existing_key | skipped
	CloudAssistant   bool   `json:"cloud_assistant"`
	KeyInjected      bool   `json:"key_injected"`
	SGAuthorized     bool   `json:"sg_authorized"`
	SSHReady         bool   `json:"ssh_ready"`
	DetectedPort     int    `json:"detected_port,omitempty"`
	PubkeyDisabled   bool   `json:"pubkey_disabled,omitempty"`
	Status           string `json:"status"` // ready | injected_unreachable | pending_reboot | failed | skipped
	Message          string `json:"message"`
}

type aliyunAssistantInfo struct {
	Online                bool
	Version               string
	OSType                string
	SupportSessionManager bool
}

type managedSSHKeyBundle struct {
	CredentialID   string
	CredentialName string
	Username       string
	PrivateKeyPEM  string
	PublicKeyLine  string
	CreatedNew     bool
}

func callAliyunRPCPost(endpoint, version, action, accessKey, secretKey string, extra map[string]string) ([]byte, int, error) {
	params := map[string]string{
		"Action":           action,
		"Version":          version,
		"Format":           "JSON",
		"AccessKeyId":      accessKey,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureVersion": "1.0",
		"SignatureNonce":   uuid.New().String(),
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
	stringToSign := "POST&%2F&" + aliyunPercentEncode(canonicalizedQuery)

	mac := hmac.New(sha1.New, []byte(secretKey+"&"))
	mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("Signature", signature)

	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("https://%s/", endpoint), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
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

// generateCompatRSAKeyPair 生成 2048 位 RSA 密钥对（PKCS#1 PEM + OpenSSH authorized_keys，兼容 CentOS 6.5 与现代 Linux）
func generateCompatRSAKeyPair(comment string) (privateKeyPEM string, publicKeyLine string, err error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", fmt.Errorf("生成 RSA 密钥对失败: %w", err)
	}
	privBytes := x509.MarshalPKCS1PrivateKey(priv)
	privPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: privBytes,
	})
	pub, err := ssh.NewPublicKey(&priv.PublicKey)
	if err != nil {
		return "", "", fmt.Errorf("导出 OpenSSH 公钥失败: %w", err)
	}
	pubStr := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if strings.TrimSpace(comment) != "" {
		pubStr = pubStr + " " + strings.TrimSpace(comment)
	}
	return string(privPEM), pubStr, nil
}

func derivePublicKeyFromPrivateKey(privateKeyPEM, passphrase string) (string, error) {
	var (
		signer ssh.Signer
		err    error
	)
	if strings.TrimSpace(passphrase) != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(privateKeyPEM), []byte(passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey([]byte(privateKeyPEM))
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " lazyops-managed", nil
}

// ensureManagedCloudSSHCredential 解析指定私钥凭据或自动创建/复用系统统一的云主机免密 RSA 密钥凭据
func (h *HostHandler) ensureManagedCloudSSHCredential(preferredCredID, sshUser string) (*managedSSHKeyBundle, error) {
	sshUser = strings.TrimSpace(sshUser)
	if sshUser == "" {
		sshUser = "root"
	}
	if !validSSHUserRe.MatchString(sshUser) {
		return nil, fmt.Errorf("非法的 SSH 用户名: %s", sshUser)
	}

	// 1. 若用户指定了已有密钥凭据，直接解密并导出公钥复用
	if credID := strings.TrimSpace(preferredCredID); credID != "" {
		var cred Credential
		if err := h.db.First(&cred, "id = ?", credID).Error; err == nil {
			credCopy := cred
			if decErr := DecryptCredentialFields(h.secretKey, &credCopy); decErr == nil && strings.TrimSpace(credCopy.PrivateKey) != "" {
				if pubLine, pubErr := derivePublicKeyFromPrivateKey(credCopy.PrivateKey, credCopy.Passphrase); pubErr == nil {
					user := firstNonEmpty(credCopy.Username, sshUser)
					return &managedSSHKeyBundle{
						CredentialID:   cred.ID,
						CredentialName: cred.Name,
						Username:       user,
						PrivateKeyPEM:  credCopy.PrivateKey,
						PublicKeyLine:  pubLine,
						CreatedNew:     false,
					}, nil
				}
			}
		}
	}

	// 2. 查找已有系统托管的统一免密密钥
	credName := managedCloudSSHCredBaseName
	if sshUser != "root" {
		credName = fmt.Sprintf("%s-%s", managedCloudSSHCredBaseName, sshUser)
	}
	var existing Credential
	if err := h.db.Where("name = ? AND type = ?", credName, "key").First(&existing).Error; err == nil {
		credCopy := existing
		if decErr := DecryptCredentialFields(h.secretKey, &credCopy); decErr == nil && strings.TrimSpace(credCopy.PrivateKey) != "" {
			if pubLine, pubErr := derivePublicKeyFromPrivateKey(credCopy.PrivateKey, credCopy.Passphrase); pubErr == nil {
				return &managedSSHKeyBundle{
					CredentialID:   existing.ID,
					CredentialName: existing.Name,
					Username:       firstNonEmpty(credCopy.Username, sshUser),
					PrivateKeyPEM:  credCopy.PrivateKey,
					PublicKeyLine:  pubLine,
					CreatedNew:     false,
				}, nil
			}
		}
	}

	// 3. 自动生成 2048 位 RSA 密钥对并加密存入 CMDB 凭据库
	privPEM, pubLine, err := generateCompatRSAKeyPair("lazyops-managed")
	if err != nil {
		return nil, err
	}
	cred := Credential{
		Name:       credName,
		Type:       "key",
		Username:   sshUser,
		PrivateKey: privPEM,
		Notes:      "由 LazyOps 自动生成的云主机统一免密 RSA 密钥对（兼容 CentOS 6/7/8 与现代 Linux）",
	}
	if err := EncryptCredentialFields(h.secretKey, &cred); err != nil {
		return nil, fmt.Errorf("加密保存统一免密私钥失败: %w", err)
	}
	if err := h.db.Create(&cred).Error; err != nil {
		return nil, fmt.Errorf("写入 CMDB 凭据失败: %w", err)
	}
	return &managedSSHKeyBundle{
		CredentialID:   cred.ID,
		CredentialName: cred.Name,
		Username:       sshUser,
		PrivateKeyPEM:  privPEM,
		PublicKeyLine:  pubLine,
		CreatedNew:     true,
	}, nil
}

// detectServerEgressIP 探测 LazyOps 服务当前公网出口 IPv4（带 5 分钟缓存）
func detectServerEgressIP() string {
	egressIPMu.Lock()
	if cachedEgressIP != "" && time.Since(cachedEgressIPAt) < egressIPCacheTTL {
		ip := cachedEgressIP
		egressIPMu.Unlock()
		return ip
	}
	egressIPMu.Unlock()

	endpoints := []string{
		"https://4.ipw.cn",
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
	}
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	for _, ep := range endpoints {
		resp, err := client.Get(ep)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		candidate := strings.TrimSpace(string(body))
		if parsed := net.ParseIP(candidate); parsed != nil && parsed.To4() != nil {
			ipStr := parsed.To4().String()
			egressIPMu.Lock()
			cachedEgressIP = ipStr
			cachedEgressIPAt = time.Now()
			egressIPMu.Unlock()
			return ipStr
		}
	}
	return ""
}

func validateSingleIPv4(ip string) (string, error) {
	ip = strings.TrimSpace(ip)
	ip = strings.TrimSuffix(ip, "/32")
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() == nil {
		return "", fmt.Errorf("无效的 IPv4 地址: %s", ip)
	}
	v4 := parsed.To4().String()
	if v4 == "0.0.0.0" {
		return "", fmt.Errorf("出于安全策略禁止放行 0.0.0.0，请提供单个出口 IP")
	}
	return v4, nil
}

// buildSSHKeyInjectScript 构造幂等、兼容 CentOS 6.5 ~ 现代 Linux 的免密公钥写入 + 端口探测脚本
func buildSSHKeyInjectScript(sshUser, pubKeyLine string) string {
	pubB64 := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(pubKeyLine)))
	return fmt.Sprintf(`#!/bin/sh
set -e
TARGET_USER="%s"
PUB_B64="%s"
PUB_KEY="$(printf '%%s' "$PUB_B64" | base64 -d 2>/dev/null || printf '%%s' "$PUB_B64" | base64 -D 2>/dev/null)"
if [ -z "$PUB_KEY" ]; then
  echo "LAZYOPS_ERR=empty_pubkey"
  exit 1
fi
if [ "$TARGET_USER" = "root" ]; then
  HOME_DIR="/root"
else
  HOME_DIR="$(getent passwd "$TARGET_USER" 2>/dev/null | cut -d: -f6 || true)"
  [ -z "$HOME_DIR" ] && HOME_DIR="/home/$TARGET_USER"
fi
mkdir -p "$HOME_DIR/.ssh"
chmod 700 "$HOME_DIR/.ssh"
AUTH_FILE="$HOME_DIR/.ssh/authorized_keys"
touch "$AUTH_FILE"
KEY_BODY="$(printf '%%s' "$PUB_KEY" | awk '{print $2}')"
if [ -n "$KEY_BODY" ] && ! grep -Fq "$KEY_BODY" "$AUTH_FILE" 2>/dev/null; then
  if [ -s "$AUTH_FILE" ]; then
    printf '\n' >> "$AUTH_FILE"
  fi
  printf '%%s\n' "$PUB_KEY" >> "$AUTH_FILE"
fi
chmod 600 "$AUTH_FILE"
chown -R "$TARGET_USER:$TARGET_USER" "$HOME_DIR/.ssh" 2>/dev/null || chown -R "$TARGET_USER" "$HOME_DIR/.ssh" 2>/dev/null || true
if command -v restorecon >/dev/null 2>&1; then
  restorecon -R "$HOME_DIR/.ssh" 2>/dev/null || true
fi
SSH_PORT=""
if command -v ss >/dev/null 2>&1; then
  SSH_PORT="$(ss -tlpn 2>/dev/null | grep -i sshd | awk '{print $4}' | sed -E 's/.*:([0-9]+)$/\1/' | grep -E '^[0-9]+$' | head -n1 || true)"
fi
if [ -z "$SSH_PORT" ] && command -v netstat >/dev/null 2>&1; then
  SSH_PORT="$(netstat -tlpn 2>/dev/null | grep -i sshd | awk '{print $4}' | sed -E 's/.*:([0-9]+)$/\1/' | grep -E '^[0-9]+$' | head -n1 || true)"
fi
if [ -z "$SSH_PORT" ] && [ -f /etc/ssh/sshd_config ]; then
  SSH_PORT="$(grep -iE '^[[:space:]]*Port[[:space:]]+[0-9]+' /etc/ssh/sshd_config 2>/dev/null | awk '{print $2}' | head -n1 || true)"
fi
[ -z "$SSH_PORT" ] && SSH_PORT="22"
PUBKEY_OFF="$(grep -iE '^[[:space:]]*PubkeyAuthentication[[:space:]]+no' /etc/ssh/sshd_config 2>/dev/null | head -n1 || true)"
echo "LAZYOPS_SSH_PORT=$SSH_PORT"
[ -n "$PUBKEY_OFF" ] && echo "LAZYOPS_PUBKEY_DISABLED=1"
echo "LAZYOPS_KEY_OK=1"
`, sshUser, pubB64)
}

func parseBootstrapScriptOutput(output string) (ok bool, port int, pubkeyDisabled bool) {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "LAZYOPS_KEY_OK=1" {
			ok = true
		}
		if line == "LAZYOPS_PUBKEY_DISABLED=1" {
			pubkeyDisabled = true
		}
		if strings.HasPrefix(line, "LAZYOPS_SSH_PORT=") {
			pStr := strings.TrimPrefix(line, "LAZYOPS_SSH_PORT=")
			if p, err := strconv.Atoi(strings.TrimSpace(pStr)); err == nil && p > 0 && p <= 65535 {
				port = p
			}
		}
	}
	return
}

func describeAliyunCloudAssistantStatus(region, ak, sk string, instanceIDs []string) map[string]aliyunAssistantInfo {
	out := make(map[string]aliyunAssistantInfo)
	if len(instanceIDs) == 0 || ak == "" || sk == "" {
		return out
	}
	region = firstNonEmpty(region, "cn-hangzhou")
	endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", region)

	// 阿里云单次最多查询 50 台
	for start := 0; start < len(instanceIDs); start += 50 {
		end := start + 50
		if end > len(instanceIDs) {
			end = len(instanceIDs)
		}
		params := map[string]string{
			"RegionId": region,
		}
		for idx, iid := range instanceIDs[start:end] {
			params[fmt.Sprintf("InstanceId.%d", idx+1)] = iid
		}
		body, _, err := callAliyunRPCPost(endpoint, "2014-05-26", "DescribeCloudAssistantStatus", ak, sk, params)
		if err != nil {
			log.Printf("[CMDB] DescribeCloudAssistantStatus(%s) failed: %v", region, err)
			continue
		}
		var resp struct {
			InstanceCloudAssistantStatusSet struct {
				InstanceCloudAssistantStatus []struct {
					InstanceId            string `json:"InstanceId"`
					CloudAssistantStatus  string `json:"CloudAssistantStatus"`
					CloudAssistantVersion string `json:"CloudAssistantVersion"`
					OSType                string `json:"OSType"`
					SupportSessionManager bool   `json:"SupportSessionManager"`
				} `json:"InstanceCloudAssistantStatus"`
			} `json:"InstanceCloudAssistantStatusSet"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			continue
		}
		for _, item := range resp.InstanceCloudAssistantStatusSet.InstanceCloudAssistantStatus {
			out[item.InstanceId] = aliyunAssistantInfo{
				Online:                strings.EqualFold(item.CloudAssistantStatus, "true"),
				Version:               item.CloudAssistantVersion,
				OSType:                item.OSType,
				SupportSessionManager: item.SupportSessionManager,
			}
		}
	}
	return out
}

func runAliyunCloudAssistantScript(region, ak, sk, instanceID, script string) (output string, err error) {
	region = firstNonEmpty(region, "cn-hangzhou")
	endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", region)
	b64Script := base64.StdEncoding.EncodeToString([]byte(script))

	runBody, _, err := callAliyunRPCPost(endpoint, "2014-05-26", "RunCommand", ak, sk, map[string]string{
		"RegionId":        region,
		"Type":            "RunShellScript",
		"Name":            "lazyops-ssh-bootstrap",
		"CommandContent":  b64Script,
		"ContentEncoding": "Base64",
		"InstanceId.1":    instanceID,
		"Timeout":         "60",
	})
	if err != nil {
		return "", fmt.Errorf("云助手 RunCommand 下发失败: %w", err)
	}
	var runResp struct {
		InvokeId string `json:"InvokeId"`
	}
	if err := json.Unmarshal(runBody, &runResp); err != nil || runResp.InvokeId == "" {
		return "", fmt.Errorf("云助手返回异常，未获得 InvokeId")
	}

	// 轮询执行结果（最多 16 次 × 1.5s ≈ 24s）
	for attempt := 0; attempt < 16; attempt++ {
		time.Sleep(1500 * time.Millisecond)
		resBody, _, pollErr := callAliyunRPCPost(endpoint, "2014-05-26", "DescribeInvocationResults", ak, sk, map[string]string{
			"RegionId":        region,
			"InvokeId":        runResp.InvokeId,
			"InstanceId":      instanceID,
			"ContentEncoding": "PlainText",
		})
		if pollErr != nil {
			continue
		}
		var pollResp struct {
			Invocation struct {
				InvocationResults struct {
					InvocationResult []struct {
						InvocationStatus string `json:"InvocationStatus"`
						ExitCode         int    `json:"ExitCode"`
						Output           string `json:"Output"`
						ErrorInfo        string `json:"ErrorInfo"`
					} `json:"InvocationResult"`
				} `json:"InvocationResults"`
			} `json:"Invocation"`
		}
		if err := json.Unmarshal(resBody, &pollResp); err != nil {
			continue
		}
		if len(pollResp.Invocation.InvocationResults.InvocationResult) == 0 {
			continue
		}
		r := pollResp.Invocation.InvocationResults.InvocationResult[0]
		status := strings.ToLower(strings.TrimSpace(r.InvocationStatus))
		if status == "pending" || status == "running" || status == "stopping" || status == "" {
			continue
		}

		decodedOut := r.Output
		if !strings.Contains(decodedOut, "LAZYOPS_") && decodedOut != "" {
			if raw, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(decodedOut)); decErr == nil {
				decodedOut = string(raw)
			}
		}

		if status == "success" && r.ExitCode == 0 {
			return decodedOut, nil
		}
		errDetail := firstNonEmpty(strings.TrimSpace(r.ErrorInfo), strings.TrimSpace(decodedOut), r.InvocationStatus)
		return decodedOut, fmt.Errorf("云助手脚本执行失败 (%s, exit=%d): %s", r.InvocationStatus, r.ExitCode, trimRunes(errDetail, 180))
	}
	return "", fmt.Errorf("云助手执行超时（24s 内未返回完成状态）")
}

func authorizeAliyunSecurityGroupSingleIP(region, ak, sk, instanceID, egressIP string, port int) (bool, string, error) {
	safeIP, err := validateSingleIPv4(egressIP)
	if err != nil {
		return false, "", err
	}
	if port <= 0 || port > 65535 {
		port = 22
	}
	region = firstNonEmpty(region, "cn-hangzhou")
	endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", region)

	instJSON, _ := json.Marshal([]string{instanceID})
	descBody, _, err := callAliyunRPCPost(endpoint, "2014-05-26", "DescribeInstances", ak, sk, map[string]string{
		"RegionId":    region,
		"InstanceIds": string(instJSON),
	})
	if err != nil {
		return false, "", fmt.Errorf("查询实例安全组失败: %w", err)
	}
	var descResp struct {
		Instances struct {
			Instance []struct {
				SecurityGroupIds struct {
					SecurityGroupId []string `json:"SecurityGroupId"`
				} `json:"SecurityGroupIds"`
			} `json:"Instance"`
		} `json:"Instances"`
	}
	if err := json.Unmarshal(descBody, &descResp); err != nil || len(descResp.Instances.Instance) == 0 {
		return false, "", fmt.Errorf("未找到实例 %s 的安全组信息", instanceID)
	}
	sgIDs := descResp.Instances.Instance[0].SecurityGroupIds.SecurityGroupId
	if len(sgIDs) == 0 {
		return false, "", fmt.Errorf("实例 %s 未绑定安全组", instanceID)
	}
	sgID := sgIDs[0]
	portRange := fmt.Sprintf("%d/%d", port, port)
	cidr := safeIP + "/32"

	_, _, authErr := callAliyunRPCPost(endpoint, "2014-05-26", "AuthorizeSecurityGroup", ak, sk, map[string]string{
		"RegionId":        region,
		"SecurityGroupId": sgID,
		"IpProtocol":      "tcp",
		"PortRange":       portRange,
		"SourceCidrIp":    cidr,
		"Policy":          "accept",
		"Priority":        "1",
		"Description":     "LazyOps SSH auto-access (single IP)",
	})
	if authErr != nil {
		if strings.Contains(strings.ToLower(authErr.Error()), "duplicate") {
			return true, sgID, nil
		}
		return false, sgID, fmt.Errorf("安全组 %s 放行失败: %w", sgID, authErr)
	}
	return true, sgID, nil
}

func attachAliyunKeyPair(region, ak, sk, instanceID, pubKeyLine string) error {
	region = firstNonEmpty(region, "cn-hangzhou")
	endpoint := fmt.Sprintf("ecs.%s.aliyuncs.com", region)

	_, _, impErr := callAliyunRPCPost(endpoint, "2014-05-26", "ImportKeyPair", ak, sk, map[string]string{
		"RegionId":      region,
		"KeyPairName":   managedAliyunKeyPairName,
		"PublicKeyBody": strings.TrimSpace(pubKeyLine),
	})
	if impErr != nil && !strings.Contains(strings.ToLower(impErr.Error()), "duplicate") {
		return fmt.Errorf("导入阿里云密钥对失败: %w", impErr)
	}

	instJSON, _ := json.Marshal([]string{instanceID})
	_, _, attErr := callAliyunRPCPost(endpoint, "2014-05-26", "AttachKeyPair", ak, sk, map[string]string{
		"RegionId":    region,
		"KeyPairName": managedAliyunKeyPairName,
		"InstanceIds": string(instJSON),
	})
	if attErr != nil {
		return fmt.Errorf("绑定阿里云密钥对失败: %w", attErr)
	}
	return nil
}

func injectSSHKeyViaBootstrapSSH(ip string, port int, sshUser, bootstrapPassword, bootstrapPrivKey, script string) (string, error) {
	client := &core.SSHClient{
		Host:     ip,
		Port:     port,
		Username: sshUser,
		Password: bootstrapPassword,
		Key:      bootstrapPrivKey,
		Timeout:  8 * time.Second,
	}
	stdout, stderr, err := client.Execute(script)
	if err != nil {
		detail := firstNonEmpty(strings.TrimSpace(stderr), strings.TrimSpace(stdout), err.Error())
		return stdout, fmt.Errorf("引导 SSH 写入公钥失败: %s", trimRunes(detail, 180))
	}
	return stdout, nil
}

func verifySSHKeyAuth(ip string, port int, sshUser, privKeyPEM string) error {
	cfg, err := core.BuildCompatSSHClientConfig(sshUser, "", privKeyPEM, "", 5*time.Second)
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("%s:%d", ip, port)
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(6 * time.Second))

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(sshConn, chans, reqs)
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	var buf bytes.Buffer
	sess.Stdout = &buf
	if err := sess.Run("echo LAZYOPS_SSH_READY"); err != nil {
		return err
	}
	if !strings.Contains(buf.String(), "LAZYOPS_SSH_READY") {
		return fmt.Errorf("验证回显异常")
	}
	return nil
}

// PrecheckCloudSSHBootstrap 纳管前批量检测选中 ECS 的云助手在线状态、推荐接入方式及 LazyOps 出口 IP
func (h *HostHandler) PrecheckCloudSSHBootstrap(c *gin.Context) {
	var req struct {
		ResourceIDs []string `json:"resource_ids"`
		SSHUser     string   `json:"ssh_user"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}

	query := h.db.Preload("Account")
	if len(req.ResourceIDs) > 0 {
		query = query.Where("id IN ?", req.ResourceIDs)
	} else {
		query = query.Where("category = ? OR type = ?", "ecs", "ecs")
	}
	var resources []CloudResource
	if err := query.Find(&resources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}

	// 按 (account_id, region) 分组批量查询阿里云云助手状态
	type groupKey struct {
		AccountID string
		Region    string
	}
	groupedIDs := make(map[groupKey][]string)
	accountMap := make(map[string]*CloudAccount)
	for i := range resources {
		r := &resources[i]
		fillCloudResourceMeta(r)
		if r.Category != "ecs" || r.Account == nil {
			continue
		}
		if strings.EqualFold(r.Account.Provider, "aliyun") && r.ResourceID != "" {
			region := firstNonEmpty(r.Region, r.Account.Region, "cn-hangzhou")
			k := groupKey{AccountID: r.AccountID, Region: region}
			groupedIDs[k] = append(groupedIDs[k], r.ResourceID)
			accountMap[r.AccountID] = r.Account
		}
	}

	assistantMap := make(map[string]aliyunAssistantInfo)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for k, ids := range groupedIDs {
		acct := accountMap[k.AccountID]
		ak, sk := h.resolveCloudCredentials(acct)
		if ak == "" || sk == "" {
			continue
		}
		wg.Add(1)
		go func(region, ak, sk string, iids []string) {
			defer wg.Done()
			res := describeAliyunCloudAssistantStatus(region, ak, sk, iids)
			mu.Lock()
			for id, info := range res {
				assistantMap[id] = info
			}
			mu.Unlock()
		}(k.Region, ak, sk, ids)
	}

	var egressIP string
	wg.Add(1)
	go func() {
		defer wg.Done()
		egressIP = detectServerEgressIP()
	}()
	wg.Wait()

	// 检查是否已有托管免密凭据
	sshUser := firstNonEmpty(req.SSHUser, "root")
	credName := managedCloudSSHCredBaseName
	if sshUser != "root" {
		credName = fmt.Sprintf("%s-%s", managedCloudSSHCredBaseName, sshUser)
	}
	var managedCred Credential
	hasManagedCred := h.db.Where("name = ? AND type = ?", credName, "key").First(&managedCred).Error == nil

	type precheckItem struct {
		ResourceID            string `json:"resource_id"`
		InstanceID            string `json:"instance_id"`
		Name                  string `json:"name"`
		Provider              string `json:"provider"`
		Region                string `json:"region"`
		OS                    string `json:"os"`
		PublicIP              string `json:"public_ip"`
		PrivateIP             string `json:"private_ip"`
		CloudAssistantOnline  bool   `json:"cloud_assistant_online"`
		CloudAssistantVersion string `json:"cloud_assistant_version"`
		RecommendedMethod     string `json:"recommended_method"`
	}

	items := make([]precheckItem, 0, len(resources))
	onlineCount := 0
	for i := range resources {
		r := &resources[i]
		if r.Category != "ecs" {
			continue
		}
		info := assistantMap[r.ResourceID]
		recMethod := "password_bootstrap"
		if info.Online {
			onlineCount++
			recMethod = "cloud_assistant"
		}
		items = append(items, precheckItem{
			ResourceID:            r.ID,
			InstanceID:            r.ResourceID,
			Name:                  firstNonEmpty(r.Name, r.ResourceID),
			Provider:              r.Provider,
			Region:                r.Region,
			OS:                    r.OSOrEngine,
			PublicIP:              r.PublicIP,
			PrivateIP:             r.PrivateIP,
			CloudAssistantOnline:  info.Online,
			CloudAssistantVersion: info.Version,
			RecommendedMethod:     recMethod,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"total":                   len(items),
			"cloud_assistant_online":  onlineCount,
			"cloud_assistant_offline": len(items) - onlineCount,
			"egress_ip":               egressIP,
			"managed_credential": gin.H{
				"exists": hasManagedCred,
				"id":     managedCred.ID,
				"name":   credName,
			},
			"items": items,
		},
	})
}

// bootstrapSingleCloudECS 对单台云主机执行免密公钥下发、端口探测、可选安全组单 IP 放行及免密实测验证
func (h *HostHandler) bootstrapSingleCloudECS(
	r *CloudResource,
	ip string,
	defaultPort int,
	bundle *managedSSHKeyBundle,
	opts CloudSSHBootstrapOptions,
	assistantOnline bool,
	resolvedEgressIP string,
) CloudSSHBootstrapResult {
	res := CloudSSHBootstrapResult{
		ResourceID:     r.ID,
		InstanceID:     r.ResourceID,
		Name:           firstNonEmpty(r.Name, r.ResourceID, ip),
		IP:             ip,
		Port:           defaultPort,
		SSHUser:        bundle.Username,
		CredentialID:   bundle.CredentialID,
		CredentialName: bundle.CredentialName,
		CloudAssistant: assistantOnline,
		Method:         "skipped",
		Status:         "failed",
	}

	method := strings.ToLower(strings.TrimSpace(opts.AuthMethod))
	if method == "" {
		method = "auto"
	}

	var ak, sk, region string
	isAliyun := r.Account != nil && strings.EqualFold(r.Account.Provider, "aliyun")
	if isAliyun {
		ak, sk = h.resolveCloudCredentials(r.Account)
		region = firstNonEmpty(r.Region, r.Account.Region, "cn-hangzhou")
	}

	script := buildSSHKeyInjectScript(bundle.Username, bundle.PublicKeyLine)
	effectivePort := defaultPort

	// 1. 先试试是否本来就能用统一免密私钥直连（幂等快速通道，不重复发云助手）
	if verifyErr := verifySSHKeyAuth(ip, effectivePort, bundle.Username, bundle.PrivateKeyPEM); verifyErr == nil {
		res.Method = "existing_key"
		res.KeyInjected = true
		res.SSHReady = true
		res.Status = "ready"
		res.Message = fmt.Sprintf("已通过统一免密密钥连通 %s:%d，可直接 WebSSH 登录", ip, effectivePort)
		return res
	}

	// 2. 按策略选择公钥注入路径
	var injectErr error
	switch method {
	case "cloud_assistant":
		if !isAliyun || ak == "" || sk == "" {
			res.Message = "当前实例非阿里云或缺少 AK/SK，无法使用云助手注入"
			return res
		}
		res.Method = "cloud_assistant"
		out, err := runAliyunCloudAssistantScript(region, ak, sk, r.ResourceID, script)
		if err != nil {
			injectErr = err
		} else {
			ok, detPort, pubOff := parseBootstrapScriptOutput(out)
			res.KeyInjected = ok
			res.PubkeyDisabled = pubOff
			if opts.AutoDetectPort && detPort > 0 {
				effectivePort = detPort
				res.Port = detPort
				res.DetectedPort = detPort
			}
		}

	case "password":
		if strings.TrimSpace(opts.BootstrapPassword) == "" && strings.TrimSpace(opts.BootstrapPrivateKey) == "" {
			res.Message = "请提供一次性引导密码或已有旧私钥以写入免密公钥"
			return res
		}
		res.Method = "password_bootstrap"
		out, err := injectSSHKeyViaBootstrapSSH(ip, effectivePort, bundle.Username, opts.BootstrapPassword, opts.BootstrapPrivateKey, script)
		if err != nil {
			injectErr = err
		} else {
			ok, detPort, pubOff := parseBootstrapScriptOutput(out)
			res.KeyInjected = ok
			res.PubkeyDisabled = pubOff
			if opts.AutoDetectPort && detPort > 0 {
				effectivePort = detPort
				res.Port = detPort
				res.DetectedPort = detPort
			}
		}

	case "attach_keypair":
		if !isAliyun || ak == "" || sk == "" {
			res.Message = "当前实例非阿里云或缺少 AK/SK，无法绑定云密钥对"
			return res
		}
		res.Method = "attach_keypair"
		if err := attachAliyunKeyPair(region, ak, sk, r.ResourceID, bundle.PublicKeyLine); err != nil {
			res.Message = err.Error()
			return res
		}
		res.KeyInjected = true
		res.Status = "pending_reboot"
		res.Message = fmt.Sprintf("已绑定阿里云密钥对 %s，重启 ECS 实例后即可免密直连", managedAliyunKeyPairName)
		return res

	default: // "auto"
		if isAliyun && ak != "" && sk != "" && assistantOnline {
			res.Method = "cloud_assistant"
			out, err := runAliyunCloudAssistantScript(region, ak, sk, r.ResourceID, script)
			if err == nil {
				ok, detPort, pubOff := parseBootstrapScriptOutput(out)
				res.KeyInjected = ok
				res.PubkeyDisabled = pubOff
				if opts.AutoDetectPort && detPort > 0 {
					effectivePort = detPort
					res.Port = detPort
					res.DetectedPort = detPort
				}
			} else {
				injectErr = err
			}
		}
		// 若云助手离线或失败，且提供了临时引导密码/私钥，自动降级到密码引导模式
		if !res.KeyInjected && (strings.TrimSpace(opts.BootstrapPassword) != "" || strings.TrimSpace(opts.BootstrapPrivateKey) != "") {
			res.Method = "password_bootstrap"
			out, err := injectSSHKeyViaBootstrapSSH(ip, effectivePort, bundle.Username, opts.BootstrapPassword, opts.BootstrapPrivateKey, script)
			if err == nil {
				ok, detPort, pubOff := parseBootstrapScriptOutput(out)
				res.KeyInjected = ok
				res.PubkeyDisabled = pubOff
				if opts.AutoDetectPort && detPort > 0 {
					effectivePort = detPort
					res.Port = detPort
					res.DetectedPort = detPort
				}
				injectErr = nil
			} else {
				injectErr = err
			}
		}
		if !res.KeyInjected && injectErr == nil {
			if isAliyun && !assistantOnline {
				res.Message = "该 ECS 未运行阿里云云助手 Agent，请填写一次性引导密码（或安装云助手 / 选择绑定云密钥对）"
			} else {
				res.Message = "未检测到云助手且未提供一次性引导密码，跳过公钥注入（仍已绑定统一免密凭据）"
			}
			res.Status = "skipped"
			return res
		}
	}

	if injectErr != nil {
		res.Status = "failed"
		res.Message = injectErr.Error()
		return res
	}
	if !res.KeyInjected {
		res.Status = "failed"
		res.Message = "公钥写入脚本未返回成功标记，请检查目标主机磁盘空间或 /root/.ssh 权限"
		return res
	}

	// 3. 如用户显式开启「单 IP 安全组放行」，放行 LazyOps 出口 IP/32 到目标 SSH 端口
	if opts.AllowSecurityGroup && isAliyun && ak != "" && sk != "" {
		targetIP := firstNonEmpty(opts.EgressIP, resolvedEgressIP)
		if targetIP != "" {
			if ok, _, sgErr := authorizeAliyunSecurityGroupSingleIP(region, ak, sk, r.ResourceID, targetIP, effectivePort); ok {
				res.SGAuthorized = true
			} else if sgErr != nil {
				log.Printf("[CMDB] authorize SG failed for %s: %v", r.ResourceID, sgErr)
			}
		}
	}

	// 4. 立即做一次真实免密 SSH 握手校验，给用户准确反馈
	if verifyErr := verifySSHKeyAuth(ip, effectivePort, bundle.Username, bundle.PrivateKeyPEM); verifyErr != nil {
		res.SSHReady = false
		res.Status = "injected_unreachable"
		extra := ""
		if res.PubkeyDisabled {
			extra = "；检测到 sshd_config 中 PubkeyAuthentication 为 no"
		}
		if !opts.AllowSecurityGroup && isAliyun {
			extra += "；如公网安全组未放行，可勾选「安全组单 IP 放行」重试"
		}
		res.Message = fmt.Sprintf("免密公钥已写入（端口 %d），但当前直连 %s:%d 未通（%s）%s", effectivePort, ip, effectivePort, trimRunes(verifyErr.Error(), 90), extra)
		return res
	}

	res.SSHReady = true
	res.Status = "ready"
	if res.SGAuthorized {
		res.Message = fmt.Sprintf("免密公钥已写入并放行单 IP 安全组，%s:%d 验证连通，可直接 WebSSH", ip, effectivePort)
	} else {
		res.Message = fmt.Sprintf("免密公钥已自动写入，%s:%d 验证连通，可直接 WebSSH 登录", ip, effectivePort)
	}
	return res
}

// SetupCloudResourcesSSH 独立接口：为已选 ECS 批量配置免密 SSH 并同步更新 CMDB 主机与堡垒机
func (h *HostHandler) SetupCloudResourcesSSH(c *gin.Context) {
	var req struct {
		ResourceIDs []string `json:"resource_ids"`
		CredentialID string  `json:"credential_id"`
		GroupID      string  `json:"group_id"`
		SSHPort      int     `json:"ssh_port"`
		IPPrefer     string  `json:"ip_prefer"`
		SyncJump     bool    `json:"sync_jump"`
		CloudSSHBootstrapOptions
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	req.AutoSetupSSH = true
	if !req.SyncJump {
		req.SyncJump = true
	}
	h.executeAdoptAndBootstrap(c, adoptCloudHostsRequest{
		ResourceIDs:              req.ResourceIDs,
		CredentialID:             req.CredentialID,
		GroupID:                  req.GroupID,
		SSHPort:                  req.SSHPort,
		IPPrefer:                 req.IPPrefer,
		SyncJump:                 req.SyncJump,
		CloudSSHBootstrapOptions: req.CloudSSHBootstrapOptions,
	})
}

type adoptCloudHostsRequest struct {
	ResourceIDs  []string `json:"resource_ids"`
	CredentialID string   `json:"credential_id"`
	GroupID      string   `json:"group_id"`
	SSHPort      int      `json:"ssh_port"`
	IPPrefer     string   `json:"ip_prefer"` // public | private
	SyncJump     bool     `json:"sync_jump"`
	CloudSSHBootstrapOptions
}

// executeAdoptAndBootstrap 执行「一键纳管 + 可选自动配置免密 SSH + 同步 CMDB 主机与堡垒机」完整闭环
func (h *HostHandler) executeAdoptAndBootstrap(c *gin.Context, req adoptCloudHostsRequest) {
	if req.SSHPort <= 0 || req.SSHPort > 65535 {
		req.SSHPort = 22
	}
	if req.IPPrefer != "private" {
		req.IPPrefer = "public"
	}

	query := h.db.Preload("Account")
	if len(req.ResourceIDs) > 0 {
		query = query.Where("id IN ?", req.ResourceIDs)
	} else {
		query = query.Where("category = ? OR type = ?", "ecs", "ecs")
	}

	var resources []CloudResource
	if err := query.Find(&resources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": err.Error()})
		return
	}
	if len(resources) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "未找到可纳管的云主机资源"})
		return
	}

	// 验证外部传入的 credential_id / group_id 是否真实存在
	validCredID := strings.TrimSpace(req.CredentialID)
	if validCredID != "" {
		var cnt int64
		h.db.Model(&Credential{}).Where("id = ?", validCredID).Count(&cnt)
		if cnt == 0 {
			validCredID = ""
		}
	}
	validGroupID := strings.TrimSpace(req.GroupID)
	if validGroupID != "" {
		var cnt int64
		h.db.Model(&HostGroup{}).Where("id = ?", validGroupID).Count(&cnt)
		if cnt == 0 {
			validGroupID = ""
		}
	}

	// 若开启自动免密 SSH：准备/生成统一 RSA 密钥凭据 + 批量查询云助手在线状态 + 探测出口 IP
	var (
		keyBundle       *managedSSHKeyBundle
		assistantStatus map[string]aliyunAssistantInfo
		resolvedEgress  string
		sshResultByRes  = make(map[string]CloudSSHBootstrapResult)
	)
	if req.AutoSetupSSH {
		var err error
		keyBundle, err = h.ensureManagedCloudSSHCredential(validCredID, req.SSHUser)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "初始化免密 SSH 密钥失败: " + err.Error()})
			return
		}
		validCredID = keyBundle.CredentialID

		// 并发查询阿里云云助手状态与公网出口 IP
		type groupKey struct {
			AccountID string
			Region    string
		}
		groupedIDs := make(map[groupKey][]string)
		accountMap := make(map[string]*CloudAccount)
		for i := range resources {
			r := &resources[i]
			fillCloudResourceMeta(r)
			if r.Category == "ecs" && r.Account != nil && strings.EqualFold(r.Account.Provider, "aliyun") && r.ResourceID != "" {
				region := firstNonEmpty(r.Region, r.Account.Region, "cn-hangzhou")
				k := groupKey{AccountID: r.AccountID, Region: region}
				groupedIDs[k] = append(groupedIDs[k], r.ResourceID)
				accountMap[r.AccountID] = r.Account
			}
		}
		assistantStatus = make(map[string]aliyunAssistantInfo)
		var preMu sync.Mutex
		var preWg sync.WaitGroup
		for k, iids := range groupedIDs {
			acct := accountMap[k.AccountID]
			ak, sk := h.resolveCloudCredentials(acct)
			if ak == "" || sk == "" {
				continue
			}
			preWg.Add(1)
			go func(region, ak, sk string, ids []string) {
				defer preWg.Done()
				m := describeAliyunCloudAssistantStatus(region, ak, sk, ids)
				preMu.Lock()
				for id, info := range m {
					assistantStatus[id] = info
				}
				preMu.Unlock()
			}(k.Region, ak, sk, iids)
		}
		if req.AllowSecurityGroup && strings.TrimSpace(req.EgressIP) == "" {
			preWg.Add(1)
			go func() {
				defer preWg.Done()
				resolvedEgress = detectServerEgressIP()
			}()
		} else {
			resolvedEgress = strings.TrimSpace(req.EgressIP)
		}
		preWg.Wait()

		// 并发对目标 ECS 执行免密注入与端口/连通性验证（限制 5 并发，避免触发阿里云限流）
		sem := make(chan struct{}, 5)
		var bootMu sync.Mutex
		var bootWg sync.WaitGroup
		for i := range resources {
			r := &resources[i]
			fillCloudResourceMeta(r)
			if r.Category != "ecs" {
				continue
			}
			ip := firstNonEmpty(r.PublicIP, r.PrivateIP, r.IP)
			if req.IPPrefer == "private" {
				ip = firstNonEmpty(r.PrivateIP, r.PublicIP, r.IP)
			}
			if ip == "" {
				continue
			}
			bootWg.Add(1)
			go func(resCopy CloudResource, targetIP string) {
				defer bootWg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				bRes := h.bootstrapSingleCloudECS(
					&resCopy,
					targetIP,
					req.SSHPort,
					keyBundle,
					req.CloudSSHBootstrapOptions,
					assistantStatus[resCopy.ResourceID].Online,
					resolvedEgress,
				)
				bootMu.Lock()
				sshResultByRes[resCopy.ID] = bRes
				bootMu.Unlock()
			}(*r, ip)
		}
		bootWg.Wait()
	}

	adopted := 0
	updated := 0
	skipped := 0
	jumpSynced := 0
	sshReadyCount := 0
	sshInjectedCount := 0
	var errMsgs []string
	var resultHosts []Host
	var sshResults []CloudSSHBootstrapResult

	hasJumpTable := req.SyncJump && h.db.Migrator().HasTable("jump_assets")

	for i := range resources {
		r := &resources[i]
		fillCloudResourceMeta(r)
		if r.Category != "ecs" {
			skipped++
			continue
		}

		ip := ""
		if req.IPPrefer == "private" {
			ip = firstNonEmpty(r.PrivateIP, r.PublicIP, r.IP)
		} else {
			ip = firstNonEmpty(r.PublicIP, r.PrivateIP, r.IP)
		}
		if ip == "" {
			skipped++
			continue
		}

		effectivePort := req.SSHPort
		hostStatus := 1
		statusReason := "从云资源一键纳管"
		sshRes, hasSSHRes := sshResultByRes[r.ID]
		if hasSSHRes {
			if sshRes.Port > 0 && sshRes.Port <= 65535 {
				effectivePort = sshRes.Port
			}
			if sshRes.SSHReady {
				hostStatus = 1
				statusReason = "免密 SSH 已自动打通"
				sshReadyCount++
			} else if sshRes.KeyInjected {
				hostStatus = 2
				statusReason = trimRunes(sshRes.Message, 240)
				sshInjectedCount++
			} else if sshRes.Message != "" {
				statusReason = trimRunes(sshRes.Message, 240)
			}
		}

		cpu, mem := parseSpecCPUMem(r.Spec)
		proj := strings.TrimSpace(r.Project)
		if proj == "" {
			proj = inferProjectFromText(r.Remark, r.Name)
		}
		tagParts := []string{}
		if r.Provider != "" {
			tagParts = append(tagParts, "provider:"+r.Provider)
		}
		if r.Region != "" {
			tagParts = append(tagParts, "region:"+r.Region)
		}
		if r.ResourceID != "" {
			tagParts = append(tagParts, "instance:"+r.ResourceID)
		}
		if proj != "" {
			tagParts = append(tagParts, "project:"+proj)
		}
		tags := trimRunes(strings.Join(tagParts, ","), 250)

		desc := strings.TrimSpace(r.Remark)
		if desc == "" && proj != "" {
			desc = proj
		}
		desc = trimRunes(desc, 500)

		targetGroupID := validGroupID
		if targetGroupID == "" {
			grpName := trimRunes(proj, 60)
			if grpName == "" {
				grpName = "云主机"
			}
			var grp HostGroup
			if err := h.db.Where("name = ?", grpName).First(&grp).Error; err == gorm.ErrRecordNotFound {
				grp = HostGroup{Name: grpName, Description: "从云资源一键纳管自动创建"}
				if err := h.db.Create(&grp).Error; err == nil {
					targetGroupID = grp.ID
				}
			} else if err == nil {
				targetGroupID = grp.ID
			}
		}

		var existing Host
		err := h.db.Where("ip = ?", ip).First(&existing).Error
		var hostRecord Host
		now := time.Now()
		if err == gorm.ErrRecordNotFound {
			hostRecord = Host{
				Name:         trimRunes(firstNonEmpty(r.Name, r.ResourceID, ip), 120),
				IP:           trimRunes(ip, 60),
				Port:         effectivePort,
				OS:           trimRunes(r.OSOrEngine, 60),
				Status:       hostStatus,
				StatusReason: statusReason,
				GroupID:      targetGroupID,
				CredentialID: validCredID,
				CPU:          trimRunes(cpu, 60),
				Memory:       trimRunes(mem, 60),
				Tags:         tags,
				Description:  desc,
			}
			if hasSSHRes && sshRes.SSHReady {
				hostRecord.LastCheckAt = &now
				hostRecord.LastOnlineAt = &now
			}
			createTx := h.db
			var omitCols []string
			if hostRecord.GroupID == "" {
				omitCols = append(omitCols, "GroupID")
			}
			if hostRecord.CredentialID == "" {
				omitCols = append(omitCols, "CredentialID")
			}
			if len(omitCols) > 0 {
				createTx = createTx.Omit(omitCols...)
			}
			if createErr := createTx.Create(&hostRecord).Error; createErr != nil {
				log.Printf("[CMDB] adopt host create failed (%s/%s): %v", hostRecord.Name, hostRecord.IP, createErr)
				errMsgs = append(errMsgs, fmt.Sprintf("%s(%s): %v", hostRecord.Name, hostRecord.IP, createErr))
				skipped++
				continue
			}
			adopted++
		} else if err == nil {
			updates := map[string]interface{}{
				"name": trimRunes(firstNonEmpty(r.Name, existing.Name), 120),
				"tags": tags,
			}
			if r.OSOrEngine != "" {
				updates["os"] = trimRunes(r.OSOrEngine, 60)
			}
			if cpu != "" {
				updates["cpu"] = trimRunes(cpu, 60)
			}
			if mem != "" {
				updates["memory"] = trimRunes(mem, 60)
			}
			if desc != "" && strings.TrimSpace(existing.Description) == "" {
				updates["description"] = desc
			}
			if targetGroupID != "" && (validGroupID != "" || strings.TrimSpace(existing.GroupID) == "") {
				updates["group_id"] = targetGroupID
			}
			if validCredID != "" {
				updates["credential_id"] = validCredID
			}
			if hasSSHRes && effectivePort > 0 {
				updates["port"] = effectivePort
				updates["status"] = hostStatus
				updates["status_reason"] = statusReason
				if sshRes.SSHReady {
					updates["last_check_at"] = &now
					updates["last_online_at"] = &now
				}
			} else if req.SSHPort > 0 && existing.Port == 0 {
				updates["port"] = req.SSHPort
			}
			if updErr := h.db.Model(&existing).Updates(updates).Error; updErr != nil {
				log.Printf("[CMDB] adopt host update failed (%s/%s): %v", existing.Name, existing.IP, updErr)
				errMsgs = append(errMsgs, fmt.Sprintf("%s(%s): %v", existing.Name, existing.IP, updErr))
				skipped++
				continue
			}
			_ = h.db.First(&hostRecord, "id = ?", existing.ID)
			updated++
		} else {
			errMsgs = append(errMsgs, fmt.Sprintf("%s: %v", r.Name, err))
			skipped++
			continue
		}

		resultHosts = append(resultHosts, hostRecord)
		if hasSSHRes {
			sshRes.HostID = hostRecord.ID
			sshResults = append(sshResults, sshRes)
		}

		// 同步写入/更新堡垒机资产表（包含最新端口与免密凭据）
		if hasJumpTable && hostRecord.ID != "" {
			var count int64
			h.db.Table("jump_assets").
				Where("deleted_at IS NULL AND ((source = ? AND source_ref = ?) OR (asset_type = ? AND address = ?))",
					"cmdb_host", hostRecord.ID, "host", hostRecord.IP).
				Count(&count)
			if count == 0 {
				row := map[string]interface{}{
					"id":            uuid.New().String(),
					"created_at":    now,
					"updated_at":    now,
					"name":          hostRecord.Name,
					"asset_type":    "host",
					"protocol":      "ssh",
					"address":       hostRecord.IP,
					"port":          hostRecord.Port,
					"credential_id": hostRecord.CredentialID,
					"source":        "cmdb_host",
					"source_ref":    hostRecord.ID,
					"tags":          hostRecord.Tags,
					"description":   hostRecord.Description,
					"enabled":       true,
				}
				if err := h.db.Table("jump_assets").Create(row).Error; err == nil {
					jumpSynced++
				} else {
					log.Printf("[CMDB] adopt jump_assets create failed (%s): %v", hostRecord.IP, err)
				}
			} else {
				_ = h.db.Table("jump_assets").
					Where("deleted_at IS NULL AND ((source = ? AND source_ref = ?) OR (asset_type = ? AND address = ?))",
						"cmdb_host", hostRecord.ID, "host", hostRecord.IP).
					Updates(map[string]interface{}{
						"name":          hostRecord.Name,
						"port":          hostRecord.Port,
						"credential_id": hostRecord.CredentialID,
						"tags":          hostRecord.Tags,
						"description":   hostRecord.Description,
						"updated_at":    now,
					}).Error
				jumpSynced++
			}
		}
	}

	if adopted == 0 && updated == 0 && len(errMsgs) > 0 {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "纳管写入主机表失败: " + errMsgs[0],
			"data": gin.H{
				"adopted":     0,
				"updated":     0,
				"skipped":     skipped,
				"errors":      errMsgs,
				"ssh_results": sshResults,
			},
		})
		return
	}

	msg := fmt.Sprintf("纳管完成：新增主机 %d 台，更新 %d 台", adopted, updated)
	if jumpSynced > 0 {
		msg += fmt.Sprintf("，已同步堡垒机 %d 台", jumpSynced)
	}
	if req.AutoSetupSSH {
		if sshReadyCount > 0 {
			msg += fmt.Sprintf("，免密直连就绪 %d 台", sshReadyCount)
		} else if sshInjectedCount > 0 {
			msg += fmt.Sprintf("，公钥已写入 %d 台（网络待放行）", sshInjectedCount)
		}
	}
	if skipped > 0 {
		msg += fmt.Sprintf("（跳过 %d 项）", skipped)
	}

	respData := gin.H{
		"adopted":            adopted,
		"updated":            updated,
		"skipped":            skipped,
		"jump_synced":        jumpSynced,
		"ssh_ready_count":    sshReadyCount,
		"ssh_injected_count": sshInjectedCount,
		"errors":             errMsgs,
		"hosts":              resultHosts,
		"ssh_results":        sshResults,
	}
	if keyBundle != nil {
		respData["credential"] = gin.H{
			"id":          keyBundle.CredentialID,
			"name":        keyBundle.CredentialName,
			"username":    keyBundle.Username,
			"created_new": keyBundle.CreatedNew,
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data":    respData,
	})
}
