package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/journal"
)

func respondJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func registerJournals(mux *http.ServeMux, registry *devices.Registry, allowedDashboard func(*http.Request) bool) {
	store := registry.Journals()
	read := func(w http.ResponseWriter, name string) {
		page, err := store.Read(name)
		if err != nil {
			http.Error(w, "journal unavailable", http.StatusServiceUnavailable)
			return
		}
		respondJSON(w, page)
	}
	mux.HandleFunc("GET /api/v1/server/events", func(w http.ResponseWriter, _ *http.Request) {
		read(w, devices.ServerJournal)
	})
	mux.HandleFunc("GET /api/v1/devices/{id}/events", func(w http.ResponseWriter, req *http.Request) {
		id := req.PathValue("id")
		if !registry.HasDevice(id) {
			http.NotFound(w, req)
			return
		}
		read(w, id)
	})
	mux.HandleFunc("GET /api/v1/journals/limits", func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, store.Config())
	})
	mux.HandleFunc("PUT /api/v1/journals/limits", func(w http.ResponseWriter, req *http.Request) {
		saveLimits(w, req, store, allowedDashboard)
	})
}

// Loopback through SSH remains available, independently of the LAN listener.
func localDashboard(req *http.Request) bool {
	if !sameOriginDashboard(req) {
		return false
	}
	origin, _ := url.Parse(req.Header.Get("Origin"))
	host := origin.Hostname()
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// Reject cross-origin writes. This is not authentication. The LAN listener also
// validates the configured Host and actual TCP peer before reaching this check.
func sameOriginDashboard(req *http.Request) bool {
	scheme := "http"
	if req.TLS != nil { scheme = "https" }
	origin, err := url.Parse(req.Header.Get("Origin"))
	if err != nil || origin.Scheme != scheme || origin.Host != req.Host || origin.User != nil ||
		origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	site := req.Header.Get("Sec-Fetch-Site")
	return (site == "" || site == "same-origin") && req.Header.Get("X-LuchClock") == "dashboard"
}

func saveLimits(w http.ResponseWriter, req *http.Request, store *journal.Store, allowedDashboard func(*http.Request) bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !allowedDashboard(req) {
		http.Error(w, "same-origin dashboard required", http.StatusForbidden)
		return
	}
	media, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
		return
	}
	var body struct {
		journal.Config
		Confirm bool `json:"confirm_prune"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 2048))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF || body.Version == 0 {
		http.Error(w, "invalid limits request", http.StatusBadRequest)
		return
	}
	message := "Изменены лимиты журналов"
	if user := adminUser(req); user != "" { message += " · " + user }
	err = store.SetLimits(body.Config, body.Confirm, devices.ServerRecord("limits_changed", message))
	switch {
	case err == nil:
		respondJSON(w, store.Config())
	case errors.Is(err, journal.ErrStale):
		http.Error(w, "stale configuration", http.StatusConflict)
	case errors.Is(err, journal.ErrConfirm):
		http.Error(w, "confirm reduction", http.StatusPreconditionRequired)
	case errors.Is(err, journal.ErrInvalid):
		http.Error(w, "invalid limits", http.StatusBadRequest)
	default:
		http.Error(w, "journal unavailable", http.StatusServiceUnavailable)
	}
}
