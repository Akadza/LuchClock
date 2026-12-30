// Package deviceproto defines the transport-neutral v1 controller exchange.
package deviceproto

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	Version = 1
	MaxBody = 16 * 1024
	MaxEvents = 8
	MaxSequence = uint64(1<<63-1)
)

type Hello struct {
	Version int `json:"protocol_version"`
	BootID string `json:"boot_id"`
	Firmware string `json:"firmware_version"`
}

type HelloReply struct {
	Version int `json:"protocol_version"`
	SessionID string `json:"session_id"`
}

type Sample struct {
	RawAngle *int `json:"raw_angle"`
	SensorOK *bool `json:"sensor_ok"`
	MotorActive *bool `json:"motor_active"`
	Diagnostics *Diagnostics `json:"diagnostics,omitempty"`
}

type Event struct {
	Sequence uint64 `json:"sequence"`
	Code string `json:"code"`
	Level string `json:"level"`
	Message string `json:"message"`
}

type Command struct {
	ID string `json:"id"`
	Kind string `json:"kind"`
}

type Result struct {
	CommandID string `json:"command_id"`
	Status string `json:"status"`
}

type Exchange struct {
	Version int `json:"protocol_version"`
	SessionID string `json:"session_id"`
	Sequence uint64 `json:"sequence"`
	UptimeMS *uint64 `json:"uptime_ms"`
	Telemetry *Sample `json:"telemetry"`
	Events []Event `json:"events,omitempty"`
	Result *Result `json:"result,omitempty"`
}

type Reply struct {
	Version int `json:"protocol_version"`
	AckSequence uint64 `json:"ack_sequence"`
	EventAck uint64 `json:"event_ack"`
	ResultAck string `json:"result_ack,omitempty"`
	Commands []Command `json:"commands"`
}

func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil { return "", err }
	return hex.EncodeToString(b[:]), nil
}

func ValidID(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 16 && s == strings.ToLower(s)
}

func (h Hello) Valid() bool {
	return h.Version == Version && ValidID(h.BootID) &&
		strings.TrimSpace(h.Firmware) != "" && len(h.Firmware) <= 64 && utf8.ValidString(h.Firmware)
}

func (x Exchange) Validate() error {
	if x.Version != Version || !ValidID(x.SessionID) || x.Sequence == 0 || x.Sequence > MaxSequence ||
		x.UptimeMS == nil || *x.UptimeMS > MaxSequence || x.Telemetry == nil ||
		x.Telemetry.SensorOK == nil || x.Telemetry.MotorActive == nil {
		return errors.New("invalid exchange envelope")
	}
	t := x.Telemetry
	if *t.SensorOK {
		if t.RawAngle == nil || *t.RawAngle < 0 || *t.RawAngle > 4095 { return errors.New("invalid raw angle") }
	} else if t.RawAngle != nil {
		return errors.New("sensor failure requires a null raw angle")
	}
	if err := t.Diagnostics.Validate(*t.SensorOK); err != nil { return err }
	if len(x.Events) > MaxEvents { return errors.New("too many events") }
	var previous uint64
	for _, e := range x.Events {
		if e.Sequence == 0 || e.Sequence > MaxSequence || (previous != 0 && e.Sequence != previous+1) ||
			strings.TrimSpace(e.Code) == "" || len(e.Code) > 96 || len(e.Message) > 1024 ||
			!utf8.ValidString(e.Code) || !utf8.ValidString(e.Message) {
			return errors.New("invalid event")
		}
		switch e.Level {
		case "info", "warning", "error", "critical":
		default: return errors.New("invalid event level")
		}
		previous = e.Sequence
	}
	if x.Result != nil && (!ValidID(x.Result.CommandID) || (x.Result.Status != "ok" && x.Result.Status != "unsupported")) {
		return errors.New("invalid command result")
	}
	return nil
}
