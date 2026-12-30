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

func TestJournalBoundedAndIsolated(t *testing.T) {
	r := NewRegistryWithEventLimit(2)
	r.RecordSimulated("clock-1", 1)
	r.RecordSimulated("clock-1", 2)
	first, _ := r.Events("clock-1")
	if first.Revision != 1 || len(first.Events) != 1 { t.Fatalf("duplicate event: %+v", first) }
	r.mu.Lock()
	r.entries[0].last.ReceivedAt = time.Now().Add(-time.Hour)
	r.mu.Unlock()
	if d := r.Snapshot()[0]; d.Online || d.EventRevision != 2 { t.Fatalf("offline snapshot: %+v", d) }
	r.Snapshot()
	r.RecordSimulated("clock-1", 3)
	j, _ := r.Events("clock-1")
	if j.Revision != 3 || len(j.Events) != 2 || j.Events[0].Code != "link_online" || j.Events[1].Code != "link_offline" { t.Fatalf("bounded journal: %+v", j) }
	j.Events[0].Code = "changed"
	again, _ := r.Events("clock-1")
	if again.Events[0].Code != "link_online" { t.Fatal("journal mutation leaked") }
	other, _ := r.Events("clock-2")
	if other.Revision != 0 || len(other.Events) != 0 { t.Fatalf("other journal: %+v", other) }
	if _, ok := r.Events("unknown"); ok { t.Fatal("unknown journal accepted") }
}

func TestJournalDetectsGapWithoutSnapshot(t *testing.T) {
	r := NewRegistry()
	r.RecordSimulated("clock-4", 1)
	r.mu.Lock()
	r.entries[3].last.ReceivedAt = time.Now().Add(-time.Hour)
	r.mu.Unlock()
	r.RecordSimulated("clock-4", 2)
	j, _ := r.Events("clock-4")
	if j.Revision != 3 || len(j.Events) != 3 || j.Events[1].Code != "link_offline" { t.Fatalf("missed gap: %+v", j) }
}

func TestOverviewPromotesOnlyMeasuredLossAndRecovery(t *testing.T) {
	r := NewRegistry()
	defer r.Journals().Close()
	r.RecordSimulated("clock-3", 1)
	r.RecordSimulated("clock-3", 2)
	if r.Journals().Revision(ServerJournal) != 0 {
		t.Fatal("first observation or routine sample leaked into overview")
	}
	r.mu.Lock()
	r.entries[2].last.ReceivedAt = time.Now().Add(-time.Hour)
	r.mu.Unlock()
	r.Tick()
	r.Tick()
	r.RecordSimulated("clock-3", 3)
	p, err := r.Journals().Read(ServerJournal)
	if err != nil || len(p.Events) != 2 || p.Events[0].Source != "clock-3" ||
		p.Events[0].Code != "link_online" || p.Events[0].Message != "Связь восстановлена" ||
		p.Events[1].Code != "link_offline" || p.Events[1].Level != "warning" {
		t.Fatalf("overview: %+v, %v", p, err)
	}
}

func TestControllerDefinesContentButNotJournalDestinations(t *testing.T) {
	r := NewRegistry()
	defer r.Journals().Close()
	for _, level := range []string{"info", "warning", "error", "critical"} {
		if err := r.RecordControllerEvent("clock-4", "future.event", level, "Поле из прошивки"); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range [][3]string{
		{"server", "new", "error"}, {"clock-5", "new", "error"},
		{"clock-1", " ", "error"}, {"clock-1", "new", "invalid"},
	} {
		if r.RecordControllerEvent(tc[0], tc[1], tc[2], "test") == nil {
			t.Fatal("invalid controller event accepted", tc)
		}
	}
	fourth, ok := r.Events("clock-4")
	main, err := r.Journals().Read(ServerJournal)
	if !ok || err != nil || len(fourth.Events) != 4 || len(main.Events) != 2 ||
		main.Events[0].Source != "clock-4" || main.Events[0].Level != "critical" ||
		main.Events[1].Message != "Поле из прошивки" || main.Events[1].Level != "error" {
		t.Fatalf("device=%+v overview=%+v err=%v", fourth, main, err)
	}
}

func TestJournalFailureKeepsTelemetryAndBoundsBacklog(t *testing.T) {
	r := NewRegistry()
	if err := r.Journals().Close(); err != nil {
		t.Fatal(err)
	}
	if !r.RecordSimulated("clock-1", 42) || !r.Snapshot()[0].Online {
		t.Fatal("journal failure should not hide a live sample")
	}
	if bad, lost := r.JournalStatus(); !bad || lost != 0 {
		t.Fatal("expected degraded state with pending event")
	}
	r.mu.Lock()
	for range maxPending {
		r.enqueue(ServerRecord("test", "retry"))
	}
	r.mu.Unlock()
	if bad, lost := r.JournalStatus(); !bad || lost != 1 || len(r.pending) != maxPending {
		t.Fatalf("queue: failed=%v lost=%d buffered=%d", bad, lost, len(r.pending))
	}
}
