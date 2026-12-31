// Package devices defines the clock controller registry and observation policy.
package devices

import (
	"errors"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Akadza/LuchClock/server/internal/journal"
	"github.com/Akadza/LuchClock/server/internal/ntp"
	"github.com/Akadza/LuchClock/server/internal/deviceproto"
)

const (
	SimulatorFreshness = 10 * time.Second
	DefaultEventLimit  = journal.DefaultLimit
	MaxEventLimit      = journal.MaxLimit
	ServerJournal      = "server"
	maxPending         = 64
)

var deviceIDs = [4]string{"clock-1", "clock-2", "clock-3", "clock-4"}

func Defaults(deviceLimit int) map[string]int {
	limits := map[string]int{ServerJournal: DefaultEventLimit}
	for _, id := range deviceIDs {
		limits[id] = deviceLimit
	}
	return limits
}

// ServerRecord is for events observed by the Go process itself.
func ServerRecord(code, message string) journal.Record {
	return journal.Record{
		Event:   journal.Event{At: time.Now(), Source: ServerJournal, Code: code, Level: "info", Message: message},
		Targets: []string{ServerJournal},
	}
}

// The authenticated device identity must come from the transport, never a payload.
// Promoting an event is a server policy decision, independent of SQLite.
func deviceRecord(id string, event journal.Event, promote bool) journal.Record {
	event.Source = id
	targets := []string{id}
	if promote {
		targets = append(targets, ServerJournal)
	}
	return journal.Record{Event: event, Targets: targets}
}

func promoteControllerEvent(level string) bool { return level == "error" || level == "critical" }

// RecordControllerEvent is the integration point for a future authenticated
// transport. Only the server supplies the verified identity and receipt time.
// A transport may acknowledge persistence only on nil. Sequenced local
// simulation uses the same event routing policy with durable receipt cursors.
func (r *Registry) RecordControllerEvent(id, code, level, message string) error {
	if !r.HasDevice(id) || strings.TrimSpace(code) == "" || len(code) > 96 ||
		!utf8.ValidString(code) || !utf8.ValidString(message) || len(message) > 1024 {
		return errors.New("invalid controller event")
	}
	switch level {
	case "info", "warning", "error", "critical":
	default:
		return errors.New("invalid event level")
	}
	return r.store.Append(deviceRecord(id, journal.Event{
		At: time.Now(), Code: code, Level: level, Message: message,
	}, promoteControllerEvent(level)))
}

type Telemetry struct {
	RawAngle   uint16    `json:"raw_angle"`
	Source     string    `json:"source"`
	Firmware string `json:"firmware_version,omitempty"`
	BootID string `json:"boot_id,omitempty"`
	Sequence uint64 `json:"sample_sequence,omitempty"`
	UptimeMS uint64 `json:"uptime_ms,omitempty"`
	MotorActive bool `json:"motor_active"`
	ReceivedAt time.Time `json:"received_at"`
}

// ControllerStatus survives loss of a raw sensor reading. The last received
// sample remains distinct from link freshness (Device.Online).
type ControllerStatus struct {
	ReceivedAt time.Time `json:"received_at"`
	Source string `json:"source"`
	Firmware string `json:"firmware_version"`
	BootID string `json:"boot_id"`
	Sequence uint64 `json:"sample_sequence"`
	UptimeMS uint64 `json:"uptime_ms"`
	SensorOK bool `json:"sensor_ok"`
	MotorActive bool `json:"motor_active"`
	Detail *deviceproto.Diagnostics `json:"detail,omitempty"`
}

type Device struct {
	ID            string     `json:"id"`
	Online        bool       `json:"online"`
	SensorFault bool `json:"sensor_fault,omitempty"`
	Telemetry     *Telemetry `json:"telemetry,omitempty"`
	Diagnostics *ControllerStatus `json:"diagnostics,omitempty"`
	EventRevision uint64     `json:"event_revision"`
}

type entry struct {
	id     string
	last   Telemetry
	online bool
	sensorFault bool
	diagnostics *deviceproto.Diagnostics
}

type Registry struct {
	mu      sync.RWMutex
	entries [4]entry
	sessions [4]protocolSession
	store   *journal.Store
	serverNTP ntp.Cache
	// Ordered, bounded retry buffer. No disk I/O under the telemetry lock.
	pending  []journal.Record
	flushing sync.Mutex
	degraded bool
	dropped  uint64
}

func NewRegistryWithStore(store *journal.Store) *Registry {
	r := &Registry{store: store}
	for i, id := range deviceIDs {
		r.entries[i].id = id
	}
	return r
}

// In-memory variants for the isolated simulator and HTTP fixtures.
func NewRegistry() *Registry { return NewRegistryWithEventLimit(DefaultEventLimit) }

func NewRegistryWithEventLimit(limit int) *Registry {
	store, err := journal.Open(":memory:", Defaults(limit))
	if err != nil {
		panic(err)
	}
	return NewRegistryWithStore(store)
}

func (r *Registry) Journals() *journal.Store { return r.store }

// Server clock observations are separate from ESP telemetry and authority.
func (r *Registry) SetServerNTP(s ntp.Status, observed time.Time) { r.serverNTP.Set(s, observed) }

func (r *Registry) ServerNTP(now time.Time) ntp.Status { return r.serverNTP.Snapshot(now) }

// State transitions use the existing bounded journal queue, not a new disk
// writer. The NTP observer never blocks device communication on SQLite.
func (r *Registry) RecordNTPTransition(state ntp.State) {
	var message string
	level := "warning"
	switch state {
	case ntp.Synced:
		message, level = "Синхронизация NTP сервера восстановлена", "info"
	case ntp.Holdover:
		message = "NTP сервера: давно не было успешной синхронизации"
	case ntp.Unsynced:
		message = "NTP сервера: системные часы не синхронизированы"
	case ntp.Disabled:
		message = "NTP сервера отключён"
	case ntp.Unknown:
		message = "NTP сервера: состояние синхронизации неизвестно"
	default:
		return
	}
	record := ServerRecord("ntp_"+string(state), message)
	record.Event.Level = level
	r.mu.Lock()
	r.enqueue(record)
	r.mu.Unlock()
}


func (r *Registry) HasDevice(id string) bool {
	for _, known := range deviceIDs {
		if known == id {
			return true
		}
	}
	return false
}

// Only the first observation in this process stays local to the device.
// A recovery after a measured gap is also visible in the overview.
func (r *Registry) RecordSimulated(id string, rawAngle uint16) bool {
	if rawAngle > 4095 {
		return false
	}
	i := r.deviceIndex(id)
	if i < 0 { return false }
	s := &r.sessions[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != "" { return false } // legacy input cannot replace a v1 session
	r.recordSample(i, Telemetry{RawAngle: rawAngle, Source: "simulator"}, false, nil)
	return true
}

func (r *Registry) recordSample(i int, sample Telemetry, fault bool, diagnostics *deviceproto.Diagnostics) {
	r.mu.Lock()
	e := &r.entries[i]
	now := time.Now()
	r.expire(e, now)
	changed := !e.online
	if changed {
		recovered := !e.last.ReceivedAt.IsZero()
		message := "Связь установлена"
		if recovered {
			message = "Связь восстановлена"
		}
		r.enqueue(deviceRecord(e.id, journal.Event{
			At: now, Code: "link_online", Level: "info", Message: message,
		}, recovered))
		e.online = true
	}
	sample.ReceivedAt = now
	e.last = sample
	e.sensorFault = fault
	e.diagnostics = diagnostics.Clone()
	r.mu.Unlock()
	if changed {
		r.Flush()
	}
}

func (r *Registry) expire(e *entry, now time.Time) bool {
	if !e.online || now.Sub(e.last.ReceivedAt) < SimulatorFreshness {
		return false
	}
	e.online = false
	r.enqueue(deviceRecord(e.id, journal.Event{
		At: e.last.ReceivedAt.Add(SimulatorFreshness), Code: "link_offline",
		Level: "warning", Message: "Нет телеметрии более 10 с",
	}, true))
	return true
}

// Tick also runs with no dashboard connected. Retries are paced by the server.
func (r *Registry) Tick() {
	r.mu.Lock()
	now := time.Now()
	for i := range r.entries {
		r.expire(&r.entries[i], now)
	}
	r.mu.Unlock()
	r.Flush()
}

func (r *Registry) Snapshot() [4]Device {
	r.mu.Lock()
	now := time.Now()
	var result [4]Device
	changed := false
	for i := range r.entries {
		e := &r.entries[i]
		if r.expire(e, now) {
			changed = true
		}
		result[i].ID = e.id
		result[i].Online = e.online
		result[i].SensorFault = e.sensorFault
		if e.last.BootID != "" && !e.last.ReceivedAt.IsZero() {
			result[i].Diagnostics = &ControllerStatus{
				ReceivedAt:e.last.ReceivedAt, Source:e.last.Source, Firmware:e.last.Firmware,
				BootID:e.last.BootID, Sequence:e.last.Sequence, UptimeMS:e.last.UptimeMS,
				SensorOK:!e.sensorFault, MotorActive:e.last.MotorActive, Detail:e.diagnostics.Clone(),
			}
		}
		if !e.sensorFault && !e.last.ReceivedAt.IsZero() {
			sample := e.last
			result[i].Telemetry = &sample
		}
	}
	r.mu.Unlock()
	if changed {
		r.Flush()
	}
	for i := range result {
		result[i].EventRevision = r.store.Revision(result[i].ID)
	}
	return result
}

func (r *Registry) Events(id string) (journal.Page, bool) {
	if !r.HasDevice(id) {
		return journal.Page{}, false
	}
	r.Tick()
	p, err := r.store.Read(id)
	return p, err == nil
}

func (r *Registry) enqueue(record journal.Record) {
	if len(r.pending) >= maxPending {
		r.dropped++
		if r.dropped == 1 {
			log.Print("journal retry queue full, dropping new events")
		}
		return
	}
	r.pending = append(r.pending, record)
}

func (r *Registry) JournalStatus() (bool, uint64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.degraded, r.dropped
}

// Keep the in-flight prefix until COMMIT. Other goroutines can enqueue or
// read live telemetry while SQLite is busy. The next Tick drains any tail.
func (r *Registry) Flush() {
	if !r.flushing.TryLock() {
		return
	}
	defer r.flushing.Unlock()
	r.mu.RLock()
	batch := r.pending
	r.mu.RUnlock()
	if len(batch) == 0 {
		return
	}
	err := r.store.Append(batch...)
	r.mu.Lock()
	wasDegraded := r.degraded
	r.degraded = err != nil
	if err == nil {
		r.pending = r.pending[len(batch):]
	}
	r.mu.Unlock()
	if err != nil && !wasDegraded {
		log.Printf("journal unavailable, retaining events for retry: %v", err)
	} else if err == nil && wasDegraded {
		log.Print("journal writes restored")
	}
}
