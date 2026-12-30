package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/journal"
)

func TestLifecycleAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite3")
	for range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := run(ctx, "127.0.0.1:0", path, 12); err != nil {
			t.Fatal(err)
		}
	}
	s, err := journal.Open(path, devices.Defaults(500))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.Read(devices.ServerJournal)
	if err != nil || len(page.Events) != 4 || s.Config().Limits["clock-2"] != 12 {
		t.Fatalf("restart: %+v %v", page, err)
	}
	for i, code := range []string{"server_stopped", "server_started", "server_stopped", "server_started"} {
		if page.Events[i].Code != code {
			t.Fatalf("lifecycle %d: %s", i, page.Events[i].Code)
		}
	}
}
