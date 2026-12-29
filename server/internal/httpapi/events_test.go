package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeviceEventsFirstSample(t *testing.T) {
	h := NewHandler()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/simulator/clock-2/telemetry", strings.NewReader(`{"raw_angle":123}`))
	req.Header.Set("Content-Type", "application/json")
	post := httptest.NewRecorder()
	h.ServeHTTP(post, req)
	if post.Code != 204 { t.Fatalf("POST = %d", post.Code) }

	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/devices/clock-2/events", nil))
	if res.Code != 200 { t.Fatalf("GET events = %d, want 200", res.Code) }
	var data struct {
		Revision uint64 `json:"revision"`
		Events []struct { Code string `json:"code"` } `json:"events"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &data); err != nil { t.Fatal(err) }
	if data.Revision != 1 || len(data.Events) != 1 || data.Events[0].Code != "link_online" { t.Fatalf("unexpected events: %+v", data) }
}
