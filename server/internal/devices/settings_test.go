package devices

import (
	"context"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
)

func TestSettingsLifecycle(t *testing.T) {
	r := NewRegistry()
	defer r.Journals().Close()
	const id = "clock-1"
	h := deviceproto.Hello{Version: 1, BootID: "0123456789abcdef0123456789abcdef", Firmware: "test/1"}
	session, err := r.HelloController(id, h)
	if err != nil {
		t.Fatal(err)
	}
	sid := session.SessionID
	r.recordSample(0, Telemetry{Source: "controller", BootID: h.BootID}, false, nil)
	begin := func() *settingsRequest {
		t.Helper()
		p, err := r.startSettings(id, "operator", nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.RequestSettings(canceled, id, "operator", nil); err != ErrSettingsTimeout || r.SettingsPending(id, sid) {
		t.Fatal("canceled request was enqueued")
	}
	p := begin()
	result := SettingsResult{ID: p.job.ID, SessionID: sid, Status: "blocked"}
	if err := r.ConfirmSettings(id, result); err != ErrResultUnknown {
		t.Fatal("result accepted without poll")
	}
	if _, err := r.PollSettings(id, sid); err != nil {
		t.Fatal(err)
	}
	if err := r.ConfirmSettings(id, result); err != nil || p.err != ErrSettingsBlocked {
		t.Fatal("blocked response not propagated")
	}
	p = begin()
	job, err := r.PollSettings(id, sid)
	if err != nil {
		t.Fatal(err)
	}
	p.deadline = time.Now().Add(-time.Second)
	result.ID = job.ID
	if err := r.ConfirmSettings(id, result); err != ErrResultUnknown || r.SettingsPending(id, sid) {
		t.Fatal("expired job confirmed")
	}
	h.BootID = "abcdef0123456789abcdef0123456789"
	if _, err := r.HelloController(id, h); err != nil || p.err != ErrSettingsStale {
		t.Fatal("new boot did not cancel old request")
	}
	if _, err := r.PollSettings(id, sid); err != ErrSessionRequired {
		t.Fatal("old session can still poll")
	}
	if err := r.ConfirmSettings(id, result); err != ErrSessionRequired {
		t.Fatal("old session can still submit a result")
	}
}
