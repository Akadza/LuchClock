// Package devices defines the clock controller registry.
package devices

import (
	"sync"
	"time"
)

// SimulatorFreshness is a provisional development timeout, not a motor policy.
const SimulatorFreshness = 10 * time.Second

// Telemetry is the last received sensor sample, not the mechanical clock time.
type Telemetry struct {
	RawAngle   uint16    `json:"raw_angle"`
	Source     string    `json:"source"`
	ReceivedAt time.Time `json:"received_at"`
}

// Device identifies a controller and its observed connection state.
type Device struct {
	ID        string     `json:"id"`
	Online    bool       `json:"online"`
	Telemetry *Telemetry `json:"telemetry,omitempty"`
}

type entry struct {
	id   string
	last Telemetry
}

// Registry holds the four expected clock controllers and their latest samples.
type Registry struct {
	mu      sync.RWMutex
	entries [4]entry
}

// NewRegistry starts without any observed connections.
func NewRegistry() *Registry {
	return &Registry{entries: [4]entry{
		{id: "clock-1"},
		{id: "clock-2"},
		{id: "clock-3"},
		{id: "clock-4"},
	}}
}

// RecordSimulated replaces a single simulated sample. Invalid input is rejected.
func (r *Registry) RecordSimulated(id string, rawAngle uint16) bool {
	if rawAngle > 4095 {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.entries {
		if r.entries[i].id == id {
			r.entries[i].last = Telemetry{
				RawAngle:   rawAngle,
				Source:     "simulator",
				ReceivedAt: time.Now(),
			}
			return true
		}
	}
	return false
}

// Snapshot returns independent copies. A stale sample remains visible as offline.
func (r *Registry) Snapshot() [4]Device {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := time.Now()
	var result [4]Device
	for i, e := range r.entries {
		result[i].ID = e.id
		if !e.last.ReceivedAt.IsZero() {
			sample := e.last
			result[i].Telemetry = &sample
			result[i].Online = now.Sub(sample.ReceivedAt) < SimulatorFreshness
		}
	}
	return result
}
