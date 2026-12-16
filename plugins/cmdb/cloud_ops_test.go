package cmdb

import "testing"

func TestInferProjectFromText(t *testing.T) {
	cases := []struct {
		remark string
		want   string
	}{
		{"微信商城 | 核心交易节点", "微信商城"},
		{"项目：爱诗家官网（生产）", "爱诗家官网"},
		{"关林物流 - Kafka 集群", "关林物流"},
		{"JIRA项目管理平台", "JIRA项目管理平台"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := inferProjectFromText(tc.remark, ""); got != tc.want {
			t.Fatalf("inferProjectFromText(%q) = %q, want %q", tc.remark, got, tc.want)
		}
	}
}

func TestParseSpecCPUMem(t *testing.T) {
	cpu, mem := parseSpecCPUMem("ecs.t5-lc1m4.large (2核8G)")
	if cpu != "2核" || mem != "8G" {
		t.Fatalf("got cpu=%q mem=%q, want 2核 8G", cpu, mem)
	}
}
