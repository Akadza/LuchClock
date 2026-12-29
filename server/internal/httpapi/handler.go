package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

const maxSampleBytes = 1024

// NewHandler assembles the HTTP routes for the loopback development server.
func NewHandler() http.Handler {
	return NewHandlerWithEventLimit(devices.DefaultEventLimit)
}

func NewHandlerWithEventLimit(limit int) http.Handler {
	registry := devices.NewRegistryWithEventLimit(limit)
	mux := http.NewServeMux()
	registerDashboard(mux)
	registerSettings(mux, registry.HasDevice, nil)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/v1/devices", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(currentSnapshot(registry))
	})
	mux.Handle("GET /api/v1/devices/stream", newDeviceStream(registry))
	mux.HandleFunc("GET /api/v1/devices/{id}/events", func(w http.ResponseWriter, req *http.Request) {
		journal, ok := registry.Events(req.PathValue("id"))
		if !ok {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(journal)
	})
	mux.HandleFunc("POST /api/v1/simulator/{id}/telemetry", func(w http.ResponseWriter, req *http.Request) {
		receiveSimulatedSample(w, req, registry)
	})
	return mux
}

// receiveSimulatedSample is development-only; never expose it as a device API.
func receiveSimulatedSample(w http.ResponseWriter, req *http.Request, registry *devices.Registry) {
	mediaType, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxSampleBytes)
	decoder := json.NewDecoder(req.Body)
	decoder.DisallowUnknownFields()
	var sample struct {
		RawAngle *int `json:"raw_angle"`
	}
	if err := decoder.Decode(&sample); err != nil {
		sampleDecodeError(w, err)
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		sampleDecodeError(w, err)
		return
	}
	if sample.RawAngle == nil || *sample.RawAngle < 0 || *sample.RawAngle > 4095 {
		http.Error(w, "raw_angle must be an integer from 0 to 4095", http.StatusBadRequest)
		return
	}
	if !registry.RecordSimulated(req.PathValue("id"), uint16(*sample.RawAngle)) {
		http.Error(w, "unknown device", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func sampleDecodeError(w http.ResponseWriter, err error) {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		http.Error(w, "sample too large", http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, "invalid telemetry JSON", http.StatusBadRequest)
}

