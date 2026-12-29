package devices

import (
	"testing"
	"time"
)

func TestSnapshotMarksOldSampleOffline(t *testing.T) {
	r := NewRegistry()
	if !r.RecordSimulated("clock-3", 4095) {
		t.Fatal("valid sample rejected")
	}
	r.mu.Lock()
	r.entries[2].last.ReceivedAt = time.Now().Add(-time.Hour)
	r.mu.Unlock()

	got := r.Snapshot()[2]
	if got.Online || got.Telemetry == nil || got.Telemetry.RawAngle != 4095 {
		t.Fatalf("stale snapshot = %+v", got)
	}
}

func TestSnapshotDoesNotShareMutableTelemetry(t *testing.T) {
	r := NewRegistry()
	if !r.RecordSimulated("clock-1", 1) || !r.RecordSimulated("clock-1", 2) {
		t.Fatal("valid sample rejected")
	}
	snapshot := r.Snapshot()
	if snapshot[0].Telemetry == nil || snapshot[0].Telemetry.RawAngle != 2 {
		t.Fatal("latest sample missing")
	}
	snapshot[0].Telemetry.RawAngle = 7
	if got := r.Snapshot()[0].Telemetry.RawAngle; got != 2 {
		t.Fatalf("mutation leaked into registry: %d", got)
	}
}
