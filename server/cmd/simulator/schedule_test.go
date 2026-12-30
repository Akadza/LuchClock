package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/httpapi"
)

func TestAdaptiveDecision(t *testing.T) {
	start := time.Now()
	idle := sensorState{rawAngle: 123, sensorOK: true}
	moving := idle
	moving.motorActive = true
	changed := idle
	changed.rawAngle++
	fault := idle
	fault.sensorOK = false
	for _, tc := range []struct {
		name string
		mode string
		elapsed time.Duration
		state sensorState
		confirmedAt time.Time
		pending bool
		want bool
	}{
		{"first", modeAdaptive, 0, idle, time.Time{}, false, true},
		{"fixed even unchanged", modeFixed, 200*time.Millisecond, idle, start, false, true},
		{"unchanged", modeAdaptive, 200*time.Millisecond, idle, start, false, false},
		{"last moment idle", modeAdaptive, 999*time.Millisecond, idle, start, false, false},
		{"heartbeat", modeAdaptive, time.Second, idle, start, false, true},
		{"moving", modeAdaptive, 200*time.Millisecond, moving, start, false, true},
		{"angle changed", modeAdaptive, 200*time.Millisecond, changed, start, false, true},
		{"sensor failed", modeAdaptive, 200*time.Millisecond, fault, start, false, true},
		{"events or retry", modeAdaptive, 200*time.Millisecond, idle, start, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldExchange(tc.mode, start.Add(tc.elapsed), tc.confirmedAt, tc.state, idle, tc.pending); got != tc.want {
				t.Fatalf("exchange=%t want %t", got, tc.want)
			}
		})
	}
	if got := shouldExchange(modeAdaptive, start.Add(200*time.Millisecond), start, idle, moving, false); !got {
		t.Fatal("motor stopped: new state was suppressed")
	}
	if got := shouldExchange(modeAdaptive, start.Add(200*time.Millisecond), start, idle, fault, false); !got {
		t.Fatal("sensor recovered: new state was suppressed")
	}
	if got := nextPoll(modeAdaptive, start.Add(999*time.Millisecond), start, 333*time.Millisecond); got != time.Millisecond {
		t.Fatalf("heartbeat poll=%s", got)
	}
}

func TestAdaptiveMotionScenarioAndExchangeCounts(t *testing.T) {
	// Exact 20-second cycle; excludes handshake/diagnostic events and errors.
	var confirmed sensorState
	var confirmedAt time.Time
	start := time.Unix(100, 0)
	fixed, adaptive := 0, 0
	for elapsed := time.Duration(0); elapsed < stepCycle; elapsed += 200*time.Millisecond {
		current := simulatedState(elapsed, 0, scenarioStep)
		now := start.Add(elapsed)
		if shouldExchange(modeFixed, now, confirmedAt, current, confirmed, false) {
			fixed++
		}
		if shouldExchange(modeAdaptive, now, confirmedAt, current, confirmed, false) {
			adaptive++
			confirmed, confirmedAt = current, now
		}
	}
	if fixed != 100 || adaptive != 36 {
		t.Fatalf("fixed=%d adaptive=%d, want 100 / 36", fixed, adaptive)
	}
	if s := simulatedState(4*time.Second, 0, scenarioStep); s.motorActive || s.rawAngle != 64 {
		t.Fatalf("stop state: %+v", s)
	}
	if s := simulatedState(19*time.Second, 0, scenarioStep); s.motorActive || s.rawAngle != 64 {
		t.Fatalf("idle state: %+v", s)
	}
	if s := simulatedState(20*time.Second, 0, scenarioStep); !s.motorActive || s.rawAngle != 64 {
		t.Fatalf("restart state: %+v", s)
	}
}

func TestAdaptiveIdleStillExchangesWithServer(t *testing.T) {
	reg := devices.NewRegistry()
	defer reg.Journals().Close()
	srv := httptest.NewServer(httpapi.HandlerForRegistry(reg))
	defer srv.Close()
	c, err := newController(0)
	if err != nil {
		t.Fatal(err)
	}
	// Start in the deterministic idle phase instead of waiting four seconds.
	c.start = time.Now().Add(-10*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	c.run(ctx, srv.URL, scheduleOptions{mode:modeAdaptive, scenario:scenarioStep, interval:200*time.Millisecond}, func(message string) {
		t.Error(message)
	})
	// Initial boot + ping result, then a heartbeat. Allow one extra exchange
	// at the time bound, without relying on an exact scheduler timing.
	if c.acknowledged < 2 || c.acknowledged > 4 || c.skipped < 2 || c.failures != 0 || c.result != nil {
		t.Fatalf("unexpected idle activity: ack=%d skipped=%d failures=%d result=%v", c.acknowledged, c.skipped, c.failures, c.result)
	}
	d := reg.Snapshot()[0]
	if !d.Online || d.Telemetry == nil || d.Telemetry.RawAngle != 64 || d.Telemetry.MotorActive {
		t.Fatalf("idle snapshot: %+v", d)
	}
}
