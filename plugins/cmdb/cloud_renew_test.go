package cmdb

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestRenewCloudResourceGuardrailRejectsWrongConfirmName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&CloudAccount{}, &CloudResource{}, &CloudRenewalRecord{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	acc := CloudAccount{Name: "test-aliyun", Provider: "aliyun", AccessKey: "ak", SecretKey: "sk", Status: 1}
	db.Create(&acc)
	exp := time.Now().AddDate(0, 0, 5)
	res := CloudResource{
		AccountID:  acc.ID,
		Provider:   "aliyun",
		ResourceID: "i-test123",
		Name:       "prod-ecs-01",
		Type:       "ecs",
		Category:   "ecs",
		Region:     "cn-hangzhou",
		ExpiredAt:  &exp,
	}
	db.Create(&res)

	h := NewHostHandler(db, "test-secret")
	r := gin.New()
	r.POST("/cloud/resources/:id/renew", h.RenewCloudResource)

	// Wrong confirm_name must be rejected with 400 BEFORE touching any cloud API
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cloud/resources/"+res.ID+"/renew", bytes.NewBufferString(`{"period":1,"period_unit":"Month","confirm_name":"wrong-name"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for mismatched confirm_name, got %d: %s", w.Code, w.Body.String())
	}
}

func TestComputeProjectedExpiry(t *testing.T) {
	future := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	gotMonth := computeProjectedExpiry(&future, 3, "Month")
	if gotMonth.Format("2006-01-02") != "2027-04-10" {
		t.Fatalf("expected 2027-04-10, got %s", gotMonth.Format("2006-01-02"))
	}
	gotYear := computeProjectedExpiry(&future, 1, "Year")
	if gotYear.Format("2006-01-02") != "2028-01-10" {
		t.Fatalf("expected 2028-01-10, got %s", gotYear.Format("2006-01-02"))
	}
}
