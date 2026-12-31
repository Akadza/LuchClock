package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/ntp"
)

func TestDeviceStreamDeliversInitialAndUpdatedSnapshot(t *testing.T) {
	registry := devices.NewRegistry()
	defer registry.Journals().Close()
	srv := httptest.NewServer(HandlerForRegistry(registry))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/devices/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d, want 200", res.StatusCode)
	}
	if got := res.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	type snapshot struct {
		ServerNTP ntp.Status `json:"server_ntp"`
		Devices []struct {
			ID        string `json:"id"`
			Online    bool   `json:"online"`
			Telemetry *struct {
				RawAngle int `json:"raw_angle"`
			} `json:"telemetry"`
		} `json:"devices"`
	}
	scanner := bufio.NewScanner(res.Body)
	next := func() snapshot {
		t.Helper()
		var data snapshot
		var event bool
		for scanner.Scan() {
			line := scanner.Text()
			if line == "event: devices" {
				event = true
			}
			if strings.HasPrefix(line, "data: ") {
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &data); err != nil {
					t.Fatal(err)
				}
			}
			if line == "" && event {
				return data
			}
		}
		t.Fatalf("stream ended: %v", scanner.Err())
		return data
	}
	initial := next()
	if len(initial.Devices) != 4 || initial.Devices[0].Online || initial.ServerNTP.State != ntp.Unknown {
		t.Fatalf("unexpected initial snapshot: %+v", initial)
	}

	registry.SetServerNTP(ntp.Status{State:ntp.Unsynced},time.Now())
	post, err := srv.Client().Post(srv.URL+"/api/v1/simulator/clock-1/telemetry", "application/json", strings.NewReader(`{"raw_angle":123}`))
	if err != nil {
		t.Fatal(err)
	}
	post.Body.Close()
	if post.StatusCode != http.StatusNoContent {
		t.Fatalf("POST status = %d", post.StatusCode)
	}
	for {
		current := next()
		if len(current.Devices) != 4 {
			t.Fatalf("unexpected snapshot: %+v", current)
		}
		d := current.Devices[0]
		if d.Online {
			if current.ServerNTP.State!=ntp.Unsynced {t.Fatal("SSE missing changed server NTP")}
			if d.ID != "clock-1" || d.Telemetry == nil || d.Telemetry.RawAngle != 123 {
				t.Fatalf("incorrect live sample: %+v", d)
			}
			break
		}
	}
}
