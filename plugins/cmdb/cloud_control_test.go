package cmdb

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestControlCloudResourcePowerGuardrailRequiresConfirmName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&CloudAccount{}, &CloudResource{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	acc := CloudAccount{Name: "test-aliyun", Provider: "aliyun", AccessKey: "ak", SecretKey: "sk", Status: 1}
	db.Create(&acc)
	res := CloudResource{
		AccountID:  acc.ID,
		Provider:   "aliyun",
		ResourceID: "i-ecs-001",
		Name:       "prod-web-01",
		Type:       "ecs",
		Category:   "ecs",
		Region:     "cn-hangzhou",
		Status:     "Running",
	}
	db.Create(&res)

	h := NewHostHandler(db, "test-secret")
	r := gin.New()
	r.POST("/cloud/resources/:id/power", h.ControlCloudResourcePower)

	// Stop without confirm_name must be blocked with 400
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cloud/resources/"+res.ID+"/power", bytes.NewBufferString(`{"action":"stop","confirm_name":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for stop guardrail, got %d: %s", w.Code, w.Body.String())
	}
}
