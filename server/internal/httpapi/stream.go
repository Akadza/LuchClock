package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/ntp"
)

const (
	streamInterval     = time.Second
	streamWriteTimeout = 3 * time.Second
	maxStreams         = 8
)

type deviceSnapshot struct {
	Devices         [4]devices.Device `json:"devices"`
	ServerTime      time.Time         `json:"server_time"`
	ServerNTP ntp.Status `json:"server_ntp"`
	ServerRevision  uint64            `json:"server_event_revision"`
	JournalDegraded bool              `json:"journal_degraded"`
	JournalDropped  uint64            `json:"journal_dropped"`
}

func currentSnapshot(registry *devices.Registry) deviceSnapshot {
	snapshot := deviceSnapshot{Devices: registry.Snapshot(), ServerTime: time.Now()}
	snapshot.ServerNTP = registry.ServerNTP(snapshot.ServerTime)
	snapshot.ServerRevision = registry.Journals().Revision(devices.ServerJournal)
	snapshot.JournalDegraded, snapshot.JournalDropped = registry.JournalStatus()
	return snapshot
}

// Each subscriber receives the latest complete state, never a backlog.
func newDeviceStream(registry *devices.Registry) http.Handler {
	slots := make(chan struct{}, maxStreams)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "too many subscribers", http.StatusServiceUnavailable)
			return
		}

		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Now().Add(streamWriteTimeout)); err != nil {
			http.Error(w, "streaming unavailable", http.StatusInternalServerError)
			return
		}
		defer controller.SetWriteDeadline(time.Time{})
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		ticker := time.NewTicker(streamInterval)
		defer ticker.Stop()

		for {
			if req.Context().Err() != nil {
				return
			}
			if err := controller.SetWriteDeadline(time.Now().Add(streamWriteTimeout)); err != nil {
				return
			}
			payload, err := json.Marshal(currentSnapshot(registry))
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "retry: 1500\nevent: devices\ndata: %s\n\n", payload); err != nil {
				return
			}
			if err := controller.Flush(); err != nil {
				return
			}
			select {
			case <-req.Context().Done():
				return
			case <-ticker.C:
			}
		}
	})
}
