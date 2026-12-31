package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Akadza/LuchClock/server/internal/devices"
 "github.com/Akadza/LuchClock/server/internal/ota"
)

const maxSampleBytes = 1024

// NewHandler assembles the HTTP routes for the loopback development server.
func NewHandler() http.Handler {
	return NewHandlerWithEventLimit(devices.DefaultEventLimit)
}

func NewHandlerWithEventLimit(limit int) http.Handler {
	return HandlerForRegistry(devices.NewRegistryWithEventLimit(limit))
}

func HandlerForRegistry(registry *devices.Registry) http.Handler {
	return handlerForRegistry(registry, true, localDashboard, "")
}

// Keep the simulator and health checks local while making administrative
// writes impossible through the loopback dashboard when LAN administration is enabled.
func DeviceReadOnlyLocalHandler(registry *devices.Registry, updates ...*ota.Store) http.Handler {
 return handlerForRegistry(registry,false,func(*http.Request)bool{return false},"readonly",updates...)
}
func ReadOnlyLocalHandler(registry *devices.Registry) http.Handler {
	h := handlerForRegistry(registry, false, func(*http.Request) bool { return false }, "readonly")
	simulator := http.NewServeMux()
	registerSimulator(simulator, registry)
	return http.HandlerFunc(func(w http.ResponseWriter,req *http.Request){
		if req.Method==http.MethodGet || req.Method==http.MethodHead { h.ServeHTTP(w,req);return }
		if req.Method==http.MethodPost { simulator.ServeHTTP(w,req);return }
		http.Error(w,"administration requires LAN sign-in",http.StatusForbidden)
	})
}

func handlerForRegistry(registry *devices.Registry, simulator bool, allowedDashboard func(*http.Request) bool, mode string, updates ...*ota.Store) http.Handler {
	mux := http.NewServeMux()
	registerDashboardWithBrandMode(mux, "brand", mode)
 var updateStore *ota.Store
 if len(updates)>0{updateStore=updates[0]}
 registerOTAStatus(mux,updateStore)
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
	registerJournals(mux, registry, allowedDashboard)
	if simulator { registerSimulator(mux,registry) }
 if mode=="admin" {registerCommands(mux,registry)}
	return mux
}

func registerSimulator(mux *http.ServeMux, registry *devices.Registry) {
	registerProtocol(mux, registry)
	mux.HandleFunc("POST /api/v1/simulator/{id}/telemetry", func(w http.ResponseWriter, req *http.Request) {
		receiveSimulatedSample(w, req, registry)
	})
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

