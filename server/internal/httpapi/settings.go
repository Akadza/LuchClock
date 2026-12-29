package httpapi

import (
	"encoding/json"
	"net/http"
)

// SettingsDocument describes the schema and confirmed values supplied by one
// controller. The server does not define firmware-specific keys or groups.
type SettingsDocument struct {
	SchemaVersion   int             `json:"schema_version"`
	DeviceID        string          `json:"device_id"`
	FirmwareVersion string          `json:"firmware_version"`
	Revision        uint64          `json:"revision"`
	Groups          []SettingsGroup `json:"groups"`
}

type SettingsGroup struct {
	Title  string          `json:"title"`
	Fields []SettingsField `json:"fields"`
}

type SettingsField struct {
	Key   string          `json:"key"`
	Label string          `json:"label"`
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
	Unit  string          `json:"unit,omitempty"`
}

// SettingsProvider must return only the current, verified settings of the
// requested device. Until firmware transport exists, no provider is installed.
type SettingsProvider func(deviceID string) (SettingsDocument, bool)

func registerSettings(mux *http.ServeMux, known func(string) bool, provider SettingsProvider) {
	mux.HandleFunc("GET /api/v1/devices/{id}/settings", func(w http.ResponseWriter, req *http.Request) {
		id := req.PathValue("id")
		if !known(id) {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if provider != nil {
			if doc, ok := provider(id); ok && doc.DeviceID == id && doc.SchemaVersion == 1 {
				data, err := json.Marshal(doc)
				if err == nil && len(data) <= 128*1024 {
					_, _ = w.Write(data)
					return
				}
			}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"code":"settings_unavailable"}`))
	})
}
