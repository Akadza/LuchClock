package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSimulatorTelemetryUpdatesOnlyTarget(t *testing.T) {
	h := NewHandler()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/simulator/clock-2/telemetry", strings.NewReader(`{"raw_angle":0}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("POST telemetry status = %d, want %d", res.Code, http.StatusNoContent)
	}

	res = httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil))
	var got struct {
		Devices []struct {
			ID        string `json:"id"`
			Online    bool   `json:"online"`
			Telemetry *struct {
				RawAngle *int   `json:"raw_angle"`
				Source   string `json:"source"`
			} `json:"telemetry"`
		} `json:"devices"`
	}
	if res.Code != http.StatusOK {
		t.Fatalf("GET devices status = %d", res.Code)
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Devices) != 4 {
		t.Fatalf("got %d devices", len(got.Devices))
	}
	for i, d := range got.Devices {
		if i == 1 {
			if d.ID != "clock-2" || !d.Online || d.Telemetry == nil || d.Telemetry.RawAngle == nil ||
				*d.Telemetry.RawAngle != 0 || d.Telemetry.Source != "simulator" {
				t.Fatalf("target state = %+v", d)
			}
		} else if d.Online || d.Telemetry != nil {
			t.Fatalf("unrelated device changed: %+v", d)
		}
	}
}
