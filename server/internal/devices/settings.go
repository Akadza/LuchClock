package devices

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"time"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
)

const settingsTTL = 8 * time.Second

var (
	ErrSettingsBusy    = errors.New("settings_busy")
	ErrSettingsStale   = errors.New("settings_stale")
	ErrSettingsInvalid = errors.New("settings_invalid")
	ErrSettingsBlocked = errors.New("settings_blocked")
	ErrSettingsTimeout = errors.New("settings_timeout")
	ErrSettingsFailed  = errors.New("settings_failed")
	settingKey         = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,31}$")
)

// A write always names a complete snapshot returned by this device in this boot.
type SettingsWrite struct {
	Op         string            `json:"op"`
	SnapshotID string            `json:"snapshot_id"`
	Revision   *uint32           `json:"revision"`
	Values     map[string]uint32 `json:"values"`
}

type SettingsJob struct {
	ID       string            `json:"id"`
	Op       string            `json:"op"`
	Revision uint32            `json:"revision"`
	TTLMS    int64             `json:"ttl_ms"`
	Values   map[string]uint32 `json:"values"`
}

// Each tuple is [current,min,max]. Slices preserve length for validation.
type SettingsResult struct {
	SessionID string              `json:"session_id"`
	ID        string              `json:"id"`
	Status    string              `json:"status"`
	Revision  *uint32             `json:"revision,omitempty"`
	Saved     *bool               `json:"saved,omitempty"`
	Editable  *bool               `json:"editable,omitempty"`
	Fields    map[string][]uint32 `json:"fields,omitempty"`
}

type VerifiedSettings struct {
	Firmware string
	SettingsResult
}

type settingsRequest struct {
	job       SettingsJob
	deadline  time.Time
	delivered bool
	done      chan struct{}
	result    VerifiedSettings
	err       error
}

// All access under protocolSession.mu. No goroutine waits while holding it.
type settingsState struct {
	pending *settingsRequest
	last    SettingsResult
	fresh   bool
}

func (s *settingsState) finish(result VerifiedSettings, err error) {
	p := s.pending
	s.pending = nil
	p.result, p.err = result, err
	close(p.done)
}

func (s *settingsState) reset() {
	if s.pending != nil {
		s.finish(VerifiedSettings{}, ErrSettingsStale)
	}
	*s = settingsState{}
}

func (s *settingsState) checkWrite(w SettingsWrite) error {
	if w.Revision == nil || w.Op != "apply" && w.Op != "save" {
		return ErrSettingsInvalid
	}
	if !s.fresh || s.last.ID != w.SnapshotID || *s.last.Revision != *w.Revision {
		return ErrSettingsStale
	}
	if !*s.last.Editable {
		return ErrSettingsBlocked
	}
	if len(w.Values) != len(s.last.Fields) {
		return ErrSettingsInvalid
	}
	for key, bounds := range s.last.Fields {
		v, ok := w.Values[key]
		if !ok || v < bounds[1] || v > bounds[2] {
			return ErrSettingsInvalid
		}
	}
	return nil
}

func (r *Registry) startSettings(id, actor string, write *SettingsWrite) (*settingsRequest, error) {
	i := r.deviceIndex(id)
	if i < 0 {
		return nil, ErrUnknownDevice
	}
	session := &r.sessions[i]
	session.mu.Lock()
	defer session.mu.Unlock()
	r.mu.RLock()
	e := r.entries[i]
	r.mu.RUnlock()
	if session.source != "controller" || !e.online || time.Since(e.last.ReceivedAt) >= SimulatorFreshness {
		return nil, ErrDeviceOffline
	}
	s := &session.settings
	if s.pending != nil {
		return nil, ErrSettingsBusy
	}
	token, err := deviceproto.NewID()
	if err != nil {
		return nil, err
	}
	job := SettingsJob{ID: token, Op: "read", Values: map[string]uint32{}}
	if write != nil {
		if err := s.checkWrite(*write); err != nil {
			return nil, err
		}
		job.Op, job.Revision, job.Values = write.Op, *write.Revision, write.Values
		action := "Запрошено временное применение настроек"
		if job.Op == "save" {
			action = "Запрошено сохранение настроек"
		}
		if err := r.store.Append(ServerRecord("settings_requested", action+" · "+id+" · "+actor)); err != nil {
			return nil, ErrJournalUnavailable
		}
		// Once submitted, a write may already have reached the device even if
		// the browser disconnects before the ACK. Require a fresh read on doubt.
		s.fresh = false
	}
	s.pending = &settingsRequest{job: job, deadline: time.Now().Add(settingsTTL), done: make(chan struct{})}
	return s.pending, nil
}

func (r *Registry) RequestSettings(ctx context.Context, id, actor string, write *SettingsWrite) (VerifiedSettings, error) {
	if ctx.Err() != nil {
		return VerifiedSettings{}, ErrSettingsTimeout
	}
	p, err := r.startSettings(id, actor, write)
	if err != nil {
		return VerifiedSettings{}, err
	}
	timer := time.NewTimer(time.Until(p.deadline))
	defer timer.Stop()
	select {
	case <-p.done:
		return p.result, p.err
	case <-ctx.Done():
	case <-timer.C:
	}
	session := &r.sessions[r.deviceIndex(id)]
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.settings.pending == p {
		session.settings.finish(VerifiedSettings{}, ErrSettingsTimeout)
	}
	return p.result, p.err
}

func (r *Registry) SettingsPending(id, sessionID string) bool {
	i := r.deviceIndex(id)
	if i < 0 {
		return false
	}
	s := &r.sessions[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.settings.pending
	return s.source == "controller" && s.id == sessionID && p != nil && time.Now().Before(p.deadline)
}

func (r *Registry) PollSettings(id, sessionID string) (SettingsJob, error) {
	i := r.deviceIndex(id)
	if i < 0 {
		return SettingsJob{}, ErrUnknownDevice
	}
	s := &r.sessions[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.source != "controller" || s.id != sessionID {
		return SettingsJob{}, ErrSessionRequired
	}
	p := s.settings.pending
	if p == nil {
		return SettingsJob{}, nil
	}
	job := p.job
	job.TTLMS = time.Until(p.deadline).Milliseconds()
	if job.TTLMS < 1 {
		return SettingsJob{}, nil
	}
	p.delivered = true
	return job, nil
}

func (v SettingsResult) validFor(job SettingsJob) bool {
	if v.Revision == nil || v.Saved == nil || v.Editable == nil || len(v.Fields) == 0 || len(v.Fields) > 18 {
		return false
	}
	if job.Op != "read" && (*v.Revision != job.Revision+1 || len(job.Values) != len(v.Fields) || job.Op == "save" && !*v.Saved) {
		return false
	}
	for key, bounds := range v.Fields {
		if !settingKey.MatchString(key) || len(bounds) != 3 || bounds[0] < bounds[1] || bounds[0] > bounds[2] {
			return false
		}
		if job.Op != "read" {
			if desired, ok := job.Values[key]; !ok || desired != bounds[0] {
				return false
			}
		}
	}
	return true
}

// ACK only a delivered job of this session. A lost ACK can be retried verbatim.
func (r *Registry) ConfirmSettings(id string, result SettingsResult) error {
	i := r.deviceIndex(id)
	if i < 0 {
		return ErrUnknownDevice
	}
	session := &r.sessions[i]
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.source != "controller" || session.id != result.SessionID {
		return ErrSessionRequired
	}
	s := &session.settings
	if result.ID != "" && result.ID == s.last.ID && reflect.DeepEqual(s.last, result) {
		return nil
	}
	p := s.pending
	if p == nil || !p.delivered || result.ID != p.job.ID || !time.Now().Before(p.deadline) {
		return ErrResultUnknown
	}
	var err error
	switch result.Status {
	case "ok":
		if !result.validFor(p.job) {
			return ErrSettingsInvalid
		}
	case "blocked":
		err = ErrSettingsBlocked
	case "stale":
		err = ErrSettingsStale
	case "invalid":
		err = ErrSettingsInvalid
	case "failed":
		err = ErrSettingsFailed
	default:
		return ErrSettingsInvalid
	}
	s.last, s.fresh = result, err == nil
	s.finish(VerifiedSettings{session.firmware, result}, err)
	return nil
}
