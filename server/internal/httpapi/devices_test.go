package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeviceListStartsOffline(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil)
	res := httptest.NewRecorder()
	NewHandler().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/devices status = %d, want %d", res.Code, http.StatusOK)
	}
	if got := res.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	var got struct {
		Devices []struct {
			ID     string `json:"id"`
			Online *bool  `json:"online"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"clock-1", "clock-2", "clock-3", "clock-4"}
	if len(got.Devices) != len(want) {
		t.Fatalf("got %d devices, want %d", len(got.Devices), len(want))
	}
	for i, id := range want {
		d := got.Devices[i]
		if d.ID != id || d.Online == nil || *d.Online {
			t.Fatalf("device %d = %+v, want %q explicitly offline", i, d, id)
		}
	}
}
