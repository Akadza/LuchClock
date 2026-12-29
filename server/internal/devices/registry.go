// Package devices defines the clock controller registry.
package devices

import (
	"sync"
	"time"
)

// SimulatorFreshness is a provisional development timeout, not a motor policy.
const SimulatorFreshness = 10 * time.Second

// DefaultEventLimit is a provisional, configurable per-device RAM journal size.
const DefaultEventLimit = 100
const MaxEventLimit = 1000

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
	EventRevision uint64 `json:"event_revision"`
}

type Event struct {
	Code string `json:"code"`
	At time.Time `json:"at"`
}

type Journal struct {
	Revision uint64 `json:"revision"`
	Limit int `json:"limit"`
	Events []Event `json:"events"`
}

type entry struct {
	id string
	last Telemetry
	online bool
	revision uint64
	events []Event
}

// Registry holds the four expected clock controllers and their latest samples.
type Registry struct {
	mu      sync.RWMutex
	entries [4]entry
	eventLimit int
}

// NewRegistry starts without any observed connections.
func NewRegistry() *Registry {
	return NewRegistryWithEventLimit(DefaultEventLimit)
}

// NewRegistryWithEventLimit bounds memory independently for each device.
func NewRegistryWithEventLimit(limit int) *Registry {
	if limit < 1 || limit > MaxEventLimit { panic("invalid event limit") }
	return &Registry{eventLimit: limit, entries: [4]entry{
		{id: "clock-1"},
		{id: "clock-2"},
		{id: "clock-3"},
		{id: "clock-4"},
	}}
}

// HasDevice checks the fixed set of controller IDs without mutating state.
func (r *Registry) HasDevice(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for i := range r.entries {
		if r.entries[i].id == id {
			return true
		}
	}
	return false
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
			e := &r.entries[i]
			now := time.Now()
			r.expire(e, now)
			if !e.online {
				r.appendEvent(e, Event{Code: "link_online", At: now})
				e.online = true
			}
			e.last = Telemetry{
				RawAngle:   rawAngle,
				Source:     "simulator",
				ReceivedAt: now,
			}
			return true
		}
	}
	return false
}

// Snapshot returns independent copies. A stale sample remains visible as offline.
func (r *Registry) Snapshot() [4]Device {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	var result [4]Device
	for i := range r.entries {
		e := &r.entries[i]
		r.expire(e, now)
		result[i].ID = e.id
		result[i].EventRevision = e.revision
		if !e.last.ReceivedAt.IsZero() {
			sample := e.last
			result[i].Telemetry = &sample
			result[i].Online = e.online
		}
	}
	return result
}

// Events returns a copy in newest-first order; only observed transitions are logged.
func (r *Registry) Events(id string) (Journal, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.entries {
		e := &r.entries[i]
		if e.id != id { continue }
		r.expire(e, time.Now())
		events := make([]Event, len(e.events))
		for j := range e.events { events[j] = e.events[len(e.events)-1-j] }
		return Journal{Revision: e.revision, Limit: r.eventLimit, Events: events}, true
	}
	return Journal{}, false
}

func (r *Registry) expire(e *entry, now time.Time) {
	if e.online && now.Sub(e.last.ReceivedAt) >= SimulatorFreshness {
		e.online = false
		r.appendEvent(e, Event{Code: "link_offline", At: e.last.ReceivedAt.Add(SimulatorFreshness)})
	}
}

func (r *Registry) appendEvent(e *entry, event Event) {
	e.revision++
	if len(e.events) == r.eventLimit {
		copy(e.events, e.events[1:])
		e.events[len(e.events)-1] = event
		return
	}
	e.events = append(e.events, event)
}

