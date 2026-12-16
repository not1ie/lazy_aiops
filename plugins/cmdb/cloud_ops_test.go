package cmdb

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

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

func TestAdoptCloudResourcesToHosts_WithForeignKeysEnabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// 开启外键约束模拟 MySQL 8.0 InnoDB 的严格 FK 校验
	if err := db.Exec("PRAGMA foreign_keys = ON").Error; err != nil {
		t.Fatalf("enable fk: %v", err)
	}
	if err := db.AutoMigrate(&HostGroup{}, &Credential{}, &Host{}, &CloudAccount{}, &CloudResource{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	acc := CloudAccount{Name: "test-aliyun", Provider: "aliyun", Region: "cn-hangzhou", Status: 1}
	if err := db.Create(&acc).Error; err != nil {
		t.Fatalf("create acc: %v", err)
	}
	res := CloudResource{
		AccountID:  acc.ID,
		Provider:   "aliyun",
		ResourceID: "i-test001",
		Name:       "Web_3_kafka_prod",
		Type:       "ecs",
		Category:   "ecs",
		Region:     "cn-hangzhou",
		PublicIP:   "120.26.218.135",
		PrivateIP:  "10.117.108.79",
		Spec:       "ecs.n2.small (1核4G)",
		OSOrEngine: "CentOS  6.5 64位",
		Project:    "微信商城",
		Remark:     "微信商城 Kafka 节点",
	}
	if err := db.Create(&res).Error; err != nil {
		t.Fatalf("create cloud resource: %v", err)
	}

	h := NewHostHandler(db, "test-secret")
	r := gin.New()
	r.POST("/adopt", h.AdoptCloudResourcesToHosts)

	// 不传 group_id 和 credential_id（最常见用户场景！）
	body, _ := json.Marshal(map[string]interface{}{
		"resource_ids":  []string{res.ID},
		"credential_id": "",
		"group_id":      "",
		"ssh_port":      22,
		"ip_prefer":     "public",
		"sync_jump":     false,
	})
	req := httptest.NewRequest(http.MethodPost, "/adopt", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var hostCount int64
	db.Model(&Host{}).Count(&hostCount)
	if hostCount != 1 {
		t.Fatalf("expected 1 host in DB, got %d (resp=%s)", hostCount, w.Body.String())
	}

	var host Host
	db.Preload("Group").First(&host)
	if host.IP != "120.26.218.135" || host.CPU != "1核" || host.Memory != "4G" {
		t.Fatalf("unexpected adopted host: %+v", host)
	}
	if host.Group == nil || host.Group.Name != "微信商城" {
		t.Fatalf("expected auto group '微信商城', got %+v", host.Group)
	}
}
