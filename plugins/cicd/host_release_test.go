package cicd

import (
	"strings"
	"testing"

	"github.com/lazyautoops/lazy-auto-ops/plugins/cmdb"
)

func TestSplitHostBatches(t *testing.T) {
	hosts := []cmdb.Host{
		{Name: "h1"}, {Name: "h2"}, {Name: "h3"}, {Name: "h4"}, {Name: "h5"},
	}

	rolling := splitHostBatches(hosts, "rolling", 2)
	if len(rolling) != 3 || len(rolling[0]) != 2 || len(rolling[2]) != 1 {
		t.Fatalf("unexpected rolling batches: %d", len(rolling))
	}

	canary := splitHostBatches(hosts, "canary", 2)
	if len(canary) != 3 || len(canary[0]) != 1 || len(canary[1]) != 2 || len(canary[2]) != 2 {
		t.Fatalf("unexpected canary batches: %+v", canary)
	}

	parallel := splitHostBatches(hosts, "parallel", 1)
	if len(parallel) != 1 || len(parallel[0]) != 5 {
		t.Fatalf("unexpected parallel batches: %d", len(parallel))
	}
}

func TestRenderReleaseScriptAndSafety(t *testing.T) {
	script := renderReleaseScript("echo {{APP_NAME}} {{VERSION}} {{DEPLOY_DIR}}", map[string]string{
		"APP_NAME":   "wechatSrv",
		"VERSION":    "v2.1.0",
		"DEPLOY_DIR": "/opt/app",
	})
	if !strings.Contains(script, "echo wechatSrv v2.1.0 /opt/app") || !strings.Contains(script, "export LAZYOPS_VERSION='v2.1.0'") {
		t.Fatalf("unexpected rendered script:\n%s", script)
	}

	if err := checkReleaseScriptSafety("rm -rf /"); err == nil {
		t.Fatalf("expected dangerous rm -rf / to be blocked")
	}
	if err := checkReleaseScriptSafety("systemctl restart wechatSrv"); err != nil {
		t.Fatalf("expected safe script to pass, got %v", err)
	}
}
