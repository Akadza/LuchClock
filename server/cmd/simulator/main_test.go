package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/httpapi"
)

func TestRunPublishesInitialAndNextSamples(t *testing.T) {
	var posts atomic.Int32
	api := httpapi.NewHandler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		api.ServeHTTP(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ticks := make(chan time.Time, 1)
	ticks <- time.Time{}
	close(ticks)
	run(ctx, srv.Client(), srv.URL, ticks, func(err error) {
		t.Errorf("publish: %v", err)
	})

	if got := posts.Load(); got != 8 {
		t.Fatalf("POST count = %d, want 8", got)
	}
	res, err := srv.Client().Get(srv.URL + "/api/v1/devices")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct {
		Devices []struct {
			ID        string `json:"id"`
			Online    bool   `json:"online"`
			Telemetry struct {
				RawAngle int    `json:"raw_angle"`
				Source   string `json:"source"`
			} `json:"telemetry"`
		} `json:"devices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := []int{16, 1040, 2064, 3088}
	ids := []string{"clock-1", "clock-2", "clock-3", "clock-4"}
	if len(got.Devices) != len(want) {
		t.Fatalf("got %d devices", len(got.Devices))
	}
	for i, d := range got.Devices {
		if d.ID != ids[i] || !d.Online || d.Telemetry.RawAngle != want[i] || d.Telemetry.Source != "simulator" {
			t.Fatalf("device %d = %+v, want online simulator angle %d", i, d, want[i])
		}
	}
}
