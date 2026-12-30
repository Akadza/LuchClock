package deviceproto

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Diagnostics is an optional complete snapshot. Missing fields mean unknown,
// never zero, OK or a retained value. The controller owns the interpretation
// of sensor readings and logical time; the server does not derive either.
type Diagnostics struct {
	Mode string `json:"mode,omitempty"`
	I2COK *bool `json:"i2c_ok,omitempty"`
	Magnet string `json:"magnet,omitempty"`
	Motion string `json:"motion,omitempty"`
	TimeSync string `json:"time_sync,omitempty"`
	PositionSeconds *int `json:"position_seconds,omitempty"`
	TargetSeconds *int `json:"target_seconds,omitempty"`
	ErrorSeconds *int `json:"error_seconds,omitempty"`
	RSSIDBm *int `json:"rssi_dbm,omitempty"`
	FreeInternalHeapBytes *uint32 `json:"free_internal_heap_bytes,omitempty"`
	FreePSRAMBytes *uint32 `json:"free_psram_bytes,omitempty"`
	// nil = unknown; non-nil empty = known clear.
	ActiveFaults []Fault `json:"active_faults"`
}

type Fault struct {
	Code string `json:"code"`
	Level string `json:"level"`
	Message string `json:"message"`
}

const (
	DialSeconds = 12 * 60 * 60
	MaxActiveFaults = 8
)

func oneOf(value string, choices ...string) bool {
	if value == "" {
		return true // not reported
	}
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}

func inRange(value *int, low, high int) bool {
	return value == nil || (*value >= low && *value <= high)
}

func modeCode(value string) bool {
	if len(value) > 32 {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func (d *Diagnostics) Validate(sensorOK bool) error {
	if d == nil {
		return nil
	}
	if !modeCode(d.Mode) ||
		!oneOf(d.Magnet, "unknown", "ok", "missing", "weak", "strong") ||
		!oneOf(d.Motion, "unknown", "idle", "moving", "stalled") ||
		!oneOf(d.TimeSync, "unknown", "synced", "holdover", "unsynced") ||
		!inRange(d.PositionSeconds, 0, DialSeconds-1) ||
		!inRange(d.TargetSeconds, 0, DialSeconds-1) ||
		!inRange(d.ErrorSeconds, -DialSeconds/2, DialSeconds/2) ||
		!inRange(d.RSSIDBm, -127, 0) ||
		(d.ErrorSeconds != nil && (d.PositionSeconds == nil || d.TargetSeconds == nil)) ||
		(!sensorOK && d.PositionSeconds != nil) ||
		(sensorOK && (d.Magnet == "missing" || (d.I2COK != nil && !*d.I2COK))) ||
		len(d.ActiveFaults) > MaxActiveFaults {
		return errors.New("invalid diagnostics")
	}
	codes := make(map[string]bool, len(d.ActiveFaults))
	for _, fault := range d.ActiveFaults {
		if strings.TrimSpace(fault.Code) == "" || len(fault.Code) > 96 ||
			len(fault.Message) > 512 || !utf8.ValidString(fault.Code) ||
			!utf8.ValidString(fault.Message) ||
			(fault.Level != "warning" && fault.Level != "error" && fault.Level != "critical") ||
			codes[fault.Code] {
			return errors.New("invalid active fault")
		}
		codes[fault.Code] = true
	}
	return nil
}

func cloneValue[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Clone avoids aliasing transport input or a caller's snapshot. Distinguish
// unknown faults (nil) from known clear (empty but non-nil).
func (d *Diagnostics) Clone() *Diagnostics {
	if d == nil {
		return nil
	}
	result := *d
	result.I2COK = cloneValue(d.I2COK)
	result.PositionSeconds = cloneValue(d.PositionSeconds)
	result.TargetSeconds = cloneValue(d.TargetSeconds)
	result.ErrorSeconds = cloneValue(d.ErrorSeconds)
	result.RSSIDBm = cloneValue(d.RSSIDBm)
	result.FreeInternalHeapBytes = cloneValue(d.FreeInternalHeapBytes)
	result.FreePSRAMBytes = cloneValue(d.FreePSRAMBytes)
	if d.ActiveFaults != nil {
		result.ActiveFaults = append(make([]Fault, 0, len(d.ActiveFaults)), d.ActiveFaults...)
	}
	return &result
}
