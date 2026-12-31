package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"unicode/utf8"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

var settingsProperty = regexp.MustCompile("^[a-z_]+$")

// encoding/json normally accepts duplicate keys and decodes null to a zero
// uint32. Neither is appropriate for writes where zero is itself a valid value.
func settingsValue(d *json.Decoder, depth int) bool {
	t, err := d.Token()
	if err != nil || t == nil || depth > 3 {
		return false
	}
	delim, composite := t.(json.Delim)
	if !composite {
		return depth != 0
	}
	if depth == 0 && delim != '{' {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		if delim == '{' {
			token, err := d.Token()
			key, ok := token.(string)
			if err != nil || !ok || seen[key] || depth == 0 && !settingsProperty.MatchString(key) {
				return false
			}
			seen[key] = true
		}
		if !settingsValue(d, depth+1) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

func readSettingsBody(w http.ResponseWriter, req *http.Request, dst any) bool {
	media, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		protocolError(w, 415, "expected_json")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 4096))
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		protocolError(w, 413, "body_too_large")
		return false
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err != nil || !utf8.Valid(body) || !settingsValue(json.NewDecoder(bytes.NewReader(body)), 0) ||
		d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		protocolError(w, 400, "invalid_json")
		return false
	}
	return true
}

func registerControllerSettings(mux *http.ServeMux, registry *devices.Registry, authorized func(http.ResponseWriter, *http.Request) bool) {
	mux.HandleFunc("POST /api/v1/controllers/{id}/settings/poll", func(w http.ResponseWriter, req *http.Request) {
		var poll struct {
			SessionID string `json:"session_id"`
		}
		if !authorized(w, req) || !readSettingsBody(w, req, &poll) {
			return
		}
		job, err := registry.PollSettings(req.PathValue("id"), poll.SessionID)
		if job.ID == "" {
			protocolReply(w, struct{}{}, err)
			return
		}
		protocolReply(w, job, err)
	})
	mux.HandleFunc("POST /api/v1/controllers/{id}/settings/result", func(w http.ResponseWriter, req *http.Request) {
		var result devices.SettingsResult
		if !authorized(w, req) || !readSettingsBody(w, req, &result) {
			return
		}
		err := registry.ConfirmSettings(req.PathValue("id"), result)
		if errors.Is(err, devices.ErrSettingsInvalid) {
			protocolError(w, 400, err.Error())
			return
		}
		protocolReply(w, map[string]string{"ack": result.ID}, err)
	})
}

func registerLiveSettings(mux *http.ServeMux, registry *devices.Registry) {
	handle := func(w http.ResponseWriter, req *http.Request) {
		if adminUser(req) == "" {
			protocolError(w, 401, "administrator_required")
			return
		}
		if req.Method == http.MethodHead {
			w.Header().Set("Allow", "GET, PUT")
			protocolError(w, 405, "method_not_allowed")
			return
		}
		var write *devices.SettingsWrite
		if req.Method == http.MethodPut {
			if !sameOriginDashboard(req) {
				protocolError(w, 403, "same_origin_required")
				return
			}
			write = new(devices.SettingsWrite)
			if !readSettingsBody(w, req, write) {
				return
			}
		}
		id := req.PathValue("id")
		result, err := registry.RequestSettings(req.Context(), id, adminUser(req), write)
		switch err {
		case nil:
			protocolReply(w, settingsDocument(id, result), nil)
		case devices.ErrDeviceOffline:
			protocolError(w, 503, "settings_unavailable")
		case devices.ErrSettingsTimeout:
			protocolError(w, 504, err.Error())
		case devices.ErrSettingsFailed:
			protocolError(w, 502, err.Error())
		case devices.ErrSettingsInvalid:
			protocolError(w, 400, err.Error())
		case devices.ErrSettingsBusy, devices.ErrSettingsStale, devices.ErrSettingsBlocked:
			protocolError(w, 409, err.Error())
		default:
			protocolReply(w, nil, err)
		}
	}
	mux.HandleFunc("GET /api/v1/devices/{id}/settings", handle)
	mux.HandleFunc("PUT /api/v1/devices/{id}/settings", handle)
}
