package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeviceSnapshotContainsServerTime(t *testing.T) {
	before := time.Now()
	res := httptest.NewRecorder()
	NewHandler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	var got struct {
		ServerTime time.Time `json:"server_time"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ServerTime.Before(before) || got.ServerTime.After(time.Now()) {
		t.Fatalf("server_time = %v, want current server time", got.ServerTime)
	}
}
