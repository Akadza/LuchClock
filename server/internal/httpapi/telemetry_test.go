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

func TestSimulatorRejectsInvalidSamples(t *testing.T) {
	cases := []struct {
		name, id, body, media string
		want                 int
	}{
		{"missing", "clock-1", `{}`, "application/json", 400},
		{"null", "clock-1", `{"raw_angle":null}`, "application/json", 400},
		{"negative", "clock-1", `{"raw_angle":-1}`, "application/json", 400},
		{"too high", "clock-1", `{"raw_angle":4096}`, "application/json", 400},
		{"fractional", "clock-1", `{"raw_angle":1.5}`, "application/json", 400},
		{"unknown field", "clock-1", `{"raw_angle":0,"motor":true}`, "application/json", 400},
		{"trailing data", "clock-1", `{"raw_angle":0}{}`, "application/json", 400},
		{"oversized", "clock-1", `{"raw_angle":0}` + strings.Repeat(" ", 1024), "application/json", 413},
		{"unknown device", "clock-5", `{"raw_angle":0}`, "application/json", 404},
		{"wrong media", "clock-1", `{"raw_angle":0}`, "text/plain", 415},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/simulator/"+tc.id+"/telemetry", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.media)
			res := httptest.NewRecorder()
			h.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status = %d, want %d", res.Code, tc.want)
			}
			res = httptest.NewRecorder()
			h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil))
			var got struct {
				Devices []struct {
					Online    bool            `json:"online"`
					Telemetry json.RawMessage `json:"telemetry"`
				} `json:"devices"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if len(got.Devices) != 4 {
				t.Fatalf("got %d devices", len(got.Devices))
			}
			for _, d := range got.Devices {
				if d.Online || d.Telemetry != nil {
					t.Fatalf("invalid sample mutated state: %+v", d)
				}
			}
		})
	}
}
