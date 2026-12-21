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

func setupScheduleTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&CloudAccount{}, &CloudResource{}, &CloudInspectionSchedule{}, &CloudDNSSnapshot{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestCloudInspectionScheduleCRUDAndDryRun(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupScheduleTestDB(t)
	h := NewHostHandler(db, "test-secret")

	r := gin.New()
	r.GET("/schedule", h.GetCloudInspectionSchedule)
	r.PUT("/schedule", h.UpdateCloudInspectionSchedule)
	r.POST("/schedule/run", h.RunCloudInspectionScheduleNow)

	// 1. GET initializes default schedule
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/schedule", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// 2. PUT updates daily_time and thresholds
	payload := `{"enabled":true,"daily_time":"08:30","expiry_warn_days":15,"runway_warn_months":3,"low_balance_amount":2000,"include_billing":false}`
	w2 := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/schedule", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w2, req)
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 on PUT, got %d: %s", w2.Code, w2.Body.String())
	}

	var updated CloudInspectionSchedule
	if err := db.First(&updated).Error; err != nil {
		t.Fatalf("query schedule: %v", err)
	}
	if updated.DailyTime != "08:30" || updated.ExpiryWarnDays != 15 || updated.RunwayWarnMonths != 3 {
		t.Fatalf("unexpected schedule values: %+v", updated)
	}

	// 3. POST dry_run returns clean markdown preview
	w3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/schedule/run", bytes.NewBufferString(`{"dry_run":true}`))
	req3.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 on run, got %d: %s", w3.Code, w3.Body.String())
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			PreviewMarkdown string `json:"preview_markdown"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w3.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Code != 0 || resp.Data.PreviewMarkdown == "" {
		t.Fatalf("expected non-empty preview markdown, got %+v", resp)
	}
}

func TestCloudDNSSnapshotRecordAndList(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupScheduleTestDB(t)
	h := NewHostHandler(db, "test-secret")

	h.recordCloudDNSSnapshot("acc1", "res1", "example.com", "rec-1", "www", "A", "1.2.3.4", 600, "before_update", "admin")

	r := gin.New()
	r.GET("/dns/snapshots", h.ListCloudDNSSnapshots)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/dns/snapshots?domain=example.com", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp struct {
		Code int                `json:"code"`
		Data []CloudDNSSnapshot `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(resp.Data) != 1 || resp.Data[0].Value != "1.2.3.4" || resp.Data[0].RR != "www" {
		t.Fatalf("unexpected snapshots: %+v", resp.Data)
	}
}
