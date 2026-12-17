package core

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// BuildCompatSSHClientConfig 构造同时兼容现代 Linux 与 CentOS 6.5 (OpenSSH 5.3) 老旧算法的 SSH 客户端配置
func BuildCompatSSHClientConfig(username, password, privateKey, passphrase string, timeout time.Duration) (*ssh.ClientConfig, error) {
	if strings.TrimSpace(username) == "" {
		username = "root"
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	var authMethods []ssh.AuthMethod
	if key := strings.TrimSpace(privateKey); key != "" {
		var (
			signer ssh.Signer
			err    error
		)
		if pass := strings.TrimSpace(passphrase); pass != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(pass))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(key))
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if pw := strings.TrimSpace(password); pw != "" {
		authMethods = append(authMethods, ssh.Password(pw))
		authMethods = append(authMethods, ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range questions {
				answers[i] = pw
			}
			return answers, nil
		}))
	}

	cfg := ssh.Config{
		KeyExchanges: []string{
			"curve25519-sha256",
			"curve25519-sha256@libssh.org",
			"ecdh-sha2-nistp256",
			"ecdh-sha2-nistp384",
			"ecdh-sha2-nistp521",
			"diffie-hellman-group14-sha256",
			"diffie-hellman-group-exchange-sha256",
			"diffie-hellman-group14-sha1",
			"diffie-hellman-group-exchange-sha1",
			"diffie-hellman-group1-sha1",
		},
		Ciphers: []string{
			"aes128-gcm@openssh.com",
			"aes256-gcm@openssh.com",
			"chacha20-poly1305@openssh.com",
			"aes128-ctr",
			"aes192-ctr",
			"aes256-ctr",
			"aes128-cbc",
			"3des-cbc",
		},
		MACs: []string{
			"hmac-sha2-256-etm@openssh.com",
			"hmac-sha2-512-etm@openssh.com",
			"hmac-sha2-256",
			"hmac-sha2-512",
			"hmac-sha1",
			"hmac-sha1-96",
		},
	}

	return &ssh.ClientConfig{
		Config:  cfg,
		User:    strings.TrimSpace(username),
		Auth:    authMethods,
		HostKeyAlgorithms: []string{
			ssh.KeyAlgoED25519,
			ssh.KeyAlgoECDSA256,
			ssh.KeyAlgoECDSA384,
			ssh.KeyAlgoECDSA521,
			ssh.KeyAlgoRSASHA512,
			ssh.KeyAlgoRSASHA256,
			ssh.KeyAlgoRSA,
			ssh.KeyAlgoDSA,
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         timeout,
	}, nil
}

// SSHClient SSH 客户端配置
type SSHClient struct {
	Host     string
	Port     int
	Username string
	Password string
	Key      string
	Timeout  time.Duration
}

// pooledConn wraps an ssh.Client with a last-used timestamp
type pooledConn struct {
	client   *ssh.Client
	lastUsed time.Time
}

var (
	poolMu    sync.RWMutex
	clientMap = make(map[string]*pooledConn)
)

func init() {
	go func() {
		// Clean up idle connections every minute
		for {
			time.Sleep(1 * time.Minute)
			now := time.Now()
			poolMu.Lock()
			for addr, pConn := range clientMap {
				if now.Sub(pConn.lastUsed) > 5*time.Minute {
					pConn.client.Close()
					delete(clientMap, addr)
				}
			}
			poolMu.Unlock()
		}
	}()
}

func (s *SSHClient) getPooledClient() (*ssh.Client, error) {
	addr := fmt.Sprintf("%s:%d", s.Host, s.Port)
	poolKey := fmt.Sprintf("%s@%s", s.Username, addr)

	poolMu.RLock()
	if pConn, ok := clientMap[poolKey]; ok {
		// Quick check if connection is still alive
		_, _, err := pConn.client.SendRequest("keepalive@openssh.com", true, nil)
		if err == nil {
			log.Printf("[SSH Pool] Reusing connection to %s", poolKey)
			pConn.lastUsed = time.Now()
			poolMu.RUnlock()
			return pConn.client, nil
		}
		// Connection dead, close and delete
		pConn.client.Close()
		poolMu.RUnlock()

		poolMu.Lock()
		delete(clientMap, poolKey)
		poolMu.Unlock()
	} else {
		poolMu.RUnlock()
	}

	config, err := BuildCompatSSHClientConfig(s.Username, s.Password, s.Key, "", s.Timeout)
	if err != nil {
		return nil, err
	}

	conn, err := net.DialTimeout("tcp", addr, config.Timeout)
	if err != nil {
		return nil, err
	}
	if config.Timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(config.Timeout))
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(sshConn, chans, reqs)

	poolMu.Lock()
	clientMap[poolKey] = &pooledConn{
		client:   client,
		lastUsed: time.Now(),
	}
	poolMu.Unlock()

	return client, nil
}

// ExecuteWithPool 使用连接池执行远程命令
func (s *SSHClient) ExecuteWithPool(command string) (string, string, error) {
	client, err := s.getPooledClient()
	if err != nil {
		return "", "", err
	}

	session, err := client.NewSession()
	if err != nil {
		// If session creation fails, maybe the connection dropped. Force reconnect next time.
		poolKey := fmt.Sprintf("%s@%s:%d", s.Username, s.Host, s.Port)
		poolMu.Lock()
		delete(clientMap, poolKey)
		poolMu.Unlock()
		client.Close()
		return "", "", err
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	err = session.Run(command)
	return stdout.String(), stderr.String(), err
}

// Execute 执行远程命令
func (s *SSHClient) Execute(command string) (string, string, error) {
	config, err := BuildCompatSSHClientConfig(s.Username, s.Password, s.Key, "", s.Timeout)
	if err != nil {
		return "", "", err
	}

	addr := fmt.Sprintf("%s:%d", s.Host, s.Port)
	conn, err := net.DialTimeout("tcp", addr, config.Timeout)
	if err != nil {
		return "", "", err
	}
	defer conn.Close()

	if config.Timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(config.Timeout))
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		return "", "", err
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(sshConn, chans, reqs)
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return "", "", err
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	err = session.Run(command)
	return stdout.String(), stderr.String(), err
}

// ExecuteStream 执行远程命令并将输出实时写入传入的 Writer
func (s *SSHClient) ExecuteStream(command string, stdoutWriter, stderrWriter io.Writer) error {
	config, err := BuildCompatSSHClientConfig(s.Username, s.Password, s.Key, "", s.Timeout)
	if err != nil {
		return err
	}

	addr := fmt.Sprintf("%s:%d", s.Host, s.Port)
	conn, err := net.DialTimeout("tcp", addr, config.Timeout)
	if err != nil {
		return err
	}
	defer conn.Close()

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		return err
	}
	client := ssh.NewClient(sshConn, chans, reqs)
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()

	session.Stdout = stdoutWriter
	session.Stderr = stderrWriter

	return session.Run(command)
}
