package cmdb

import "testing"

func TestEvaluateSGRuleRiskAndBillingHelpers(t *testing.T) {
	lvl, reason := evaluateSGRuleRisk("ingress", "Accept", "tcp", "22/22", "0.0.0.0/0")
	if lvl != "high" || reason == "" {
		t.Fatalf("expected high risk for 0.0.0.0/0 port 22, got %s (%s)", lvl, reason)
	}
	lvl, _ = evaluateSGRuleRisk("ingress", "Accept", "tcp", "443/443", "0.0.0.0/0")
	if lvl != "low" {
		t.Fatalf("expected low risk for 443/443, got %s", lvl)
	}
	lvl, _ = evaluateSGRuleRisk("ingress", "Accept", "tcp", "3306/3306", "10.0.0.0/8")
	if lvl != "low" {
		t.Fatalf("expected low risk for internal CIDR, got %s", lvl)
	}

	if normalizeCloudCategory("ssl") != "ssl" || normalizeCloudCategory("cas") != "ssl" {
		t.Fatalf("expected ssl category normalization")
	}
	if v := parseCNYNumber("1,234.56"); v != 1234.56 {
		t.Fatalf("expected 1234.56, got %v", v)
	}
}
