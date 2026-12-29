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

func TestRunRecoversAfterRejectedSample(t *testing.T) {
	var posts atomic.Int32
	api := httpapi.NewHandler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && posts.Add(1) == 1 {
			http.Error(w, "temporary unavailable", http.StatusServiceUnavailable)
			return
		}
		api.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ticks := make(chan time.Time, 1)
	ticks <- time.Time{}
	close(ticks)
	var reported []error
	run(ctx, srv.Client(), srv.URL, ticks, func(err error) {
		reported = append(reported, err)
	})
	if len(reported) != 1 || posts.Load() != 8 {
		t.Fatalf("reports=%v, POST count=%d, want one report and eight attempts", reported, posts.Load())
	}
	res, err := srv.Client().Get(srv.URL + "/api/v1/devices")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct {
		Devices []struct {
			Online bool `json:"online"`
		} `json:"devices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Devices) != 4 {
		t.Fatalf("got %d devices", len(got.Devices))
	}
	for i, d := range got.Devices {
		if !d.Online {
			t.Fatalf("device %d did not recover", i)
		}
	}
}

func TestPublishRoundWrapsAngles(t *testing.T) {
	srv := httptest.NewServer(httpapi.NewHandler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := publishRound(ctx, srv.Client(), srv.URL, 4095); err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Get(srv.URL + "/api/v1/devices")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct {
		Devices []struct {
			Telemetry struct {
				RawAngle int `json:"raw_angle"`
			} `json:"telemetry"`
		} `json:"devices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := []int{4095, 1023, 2047, 3071}
	if len(got.Devices) != len(want) {
		t.Fatalf("got %d devices", len(got.Devices))
	}
	for i, d := range got.Devices {
		if d.Telemetry.RawAngle != want[i] {
			t.Fatalf("angle %d = %d, want %d", i, d.Telemetry.RawAngle, want[i])
		}
	}
}

func TestRunDoesNotPublishAfterCancellation(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run(ctx, srv.Client(), srv.URL, make(chan time.Time), func(err error) {
		t.Errorf("unexpected error: %v", err)
	})
	if got := posts.Load(); got != 0 {
		t.Fatalf("POST count = %d, want 0", got)
	}
}
