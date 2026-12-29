package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

// NewHandler assembles the HTTP routes.
func NewHandler() http.Handler {
	registry := devices.NewRegistry()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/v1/devices", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			Devices [4]devices.Device `json:"devices"`
		}{Devices: registry.Snapshot()})
	})
	return mux
}
