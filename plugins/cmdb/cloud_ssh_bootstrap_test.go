package cmdb

import (
	"strings"
	"testing"
	"time"

	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestGenerateCompatRSAKeyPairAndSSHConfig(t *testing.T) {
	privPEM, pubLine, err := generateCompatRSAKeyPair("lazyops-managed")
	if err != nil {
		t.Fatalf("generateCompatRSAKeyPair failed: %v", err)
	}
	if !strings.Contains(privPEM, "BEGIN RSA PRIVATE KEY") {
		t.Fatalf("expected PKCS#1 RSA PRIVATE KEY PEM for CentOS 6.5 compatibility")
	}
	if !strings.HasPrefix(pubLine, "ssh-rsa ") || !strings.HasSuffix(pubLine, " lazyops-managed") {
		t.Fatalf("unexpected public key format: %s", pubLine)
	}

	derived, err := derivePublicKeyFromPrivateKey(privPEM, "")
	if err != nil {
		t.Fatalf("derivePublicKeyFromPrivateKey failed: %v", err)
	}
	if derived != pubLine {
		t.Fatalf("derived public key mismatch:\ngot:  %s\nwant: %s", derived, pubLine)
	}

	cfg, err := core.BuildCompatSSHClientConfig("root", "", privPEM, "", 5*time.Second)
	if err != nil {
		t.Fatalf("BuildCompatSSHClientConfig failed: %v", err)
	}
	if len(cfg.Auth) == 0 {
		t.Fatalf("expected non-empty auth methods")
	}
	hasLegacyKex := false
	for _, kex := range cfg.KeyExchanges {
		if kex == "diffie-hellman-group14-sha1" {
			hasLegacyKex = true
			break
		}
	}
	if !hasLegacyKex {
		t.Fatalf("expected legacy diffie-hellman-group14-sha1 in KeyExchanges for CentOS 6.5")
	}
}

func TestEnsureManagedCloudSSHCredentialIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&Credential{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}

	h := NewHostHandler(db, "test-secret-key-for-unit-tests-32")

	b1, err := h.ensureManagedCloudSSHCredential("", "root")
	if err != nil {
		t.Fatalf("first ensureManagedCloudSSHCredential failed: %v", err)
	}
	if !b1.CreatedNew || b1.CredentialID == "" || b1.PublicKeyLine == "" {
		t.Fatalf("expected newly created managed credential, got %+v", b1)
	}

	b2, err := h.ensureManagedCloudSSHCredential("", "root")
	if err != nil {
		t.Fatalf("second ensureManagedCloudSSHCredential failed: %v", err)
	}
	if b2.CreatedNew {
		t.Fatalf("expected existing managed credential to be reused")
	}
	if b2.CredentialID != b1.CredentialID || b2.PublicKeyLine != b1.PublicKeyLine {
		t.Fatalf("managed credential mismatch on reuse: %s vs %s", b2.CredentialID, b1.CredentialID)
	}

	// Verify private key is stored encrypted (not raw PEM)
	var stored Credential
	if err := db.First(&stored, "id = ?", b1.CredentialID).Error; err != nil {
		t.Fatalf("read stored credential failed: %v", err)
	}
	if strings.Contains(stored.PrivateKey, "BEGIN RSA PRIVATE KEY") {
		t.Fatalf("expected stored private key to be encrypted, found plaintext PEM")
	}
}

func TestParseBootstrapScriptOutputAndValidateSingleIPv4(t *testing.T) {
	script := buildSSHKeyInjectScript("root", "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQ test")
	if !strings.Contains(script, "LAZYOPS_SSH_PORT=") || !strings.Contains(script, "LAZYOPS_KEY_OK=1") {
		t.Fatalf("bootstrap script missing expected markers")
	}

	ok, port, pubOff := parseBootstrapScriptOutput("some log\nLAZYOPS_SSH_PORT=22022\nLAZYOPS_KEY_OK=1\n")
	if !ok || port != 22022 || pubOff {
		t.Fatalf("unexpected parse result: ok=%v port=%d pubOff=%v", ok, port, pubOff)
	}

	if ip, err := validateSingleIPv4("114.80.10.25/32"); err != nil || ip != "114.80.10.25" {
		t.Fatalf("expected valid IPv4, got ip=%q err=%v", ip, err)
	}
	for _, bad := range []string{"0.0.0.0", "0.0.0.0/0", "10.0.0.0/8", "not-an-ip", ""} {
		if _, err := validateSingleIPv4(bad); err == nil {
			t.Fatalf("expected validateSingleIPv4(%q) to fail", bad)
		}
	}
}
