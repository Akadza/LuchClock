package httpapi

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

// SettingsDocument describes the schema and confirmed values supplied by one
// controller. The server adds presentation metadata only.
type SettingsDocument struct {
	SchemaVersion   int             `json:"schema_version"`
	DeviceID        string          `json:"device_id"`
	FirmwareVersion string          `json:"firmware_version"`
	Revision        uint64          `json:"revision"`
	SnapshotID      string          `json:"snapshot_id,omitempty"`
	Editable        bool            `json:"editable"`
	Saved           bool            `json:"saved"`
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
	Min   *uint32         `json:"min,omitempty"`
	Max   *uint32         `json:"max,omitempty"`
	Unit  string          `json:"unit,omitempty"`
}

// SettingsProvider must return only the current, verified settings of the
// requested device. Used by isolated, read-only development fixtures.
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

// Presentation hints, never a source of default values or writable keys.
var settingsLabels = []struct {
	title  string
	fields [][3]string
}{
	{"Автоматика", [][3]string{
		{"correctionPolicy", "Стратегия коррекции", ""},
		{"driveMsPerMinute", "Время хода на минуту циферблата", "мс"},
		{"autoStepMin", "Шаг коррекции", "мин"},
		{"autoLimitSec", "Предел работы двигателя", "с"},
		{"groupEnabled", "Сверка часа с группой (стенд)", ""},
	}},
	{"Ручной режим и калибровка", [][3]string{
		{"manualLimitSec", "Предел работы двигателя", "с"},
		{"manualPauseSec", "Пауза", "с"},
		{"calibrationGuardSec", "Защитный интервал калибровки", "с"},
		{"noMotionWarnSec", "Остановка без движения", "с"},
	}},
	{"Энкодер", [][3]string{
		{"encoderPollMs", "Интервал измерений", "мс"},
		{"encoderProbeMs", "Повторная проверка связи", "мс"},
		{"encoderStableSamples", "Число стабильных измерений", ""},
	}},
	{"Сеть и время", [][3]string{
		{"wifiReconnectMs", "Повторное подключение Wi-Fi", "мс"},
		{"wifiDiagnosticMs", "Диагностика Wi-Fi", "мс"},
		{"ntpRequestSec", "Интервал синхронизации NTP", "с"},
		{"ntpStaleSec", "Срок актуальности времени NTP", "с"},
	}},
}

func settingsDocument(id string, result devices.VerifiedSettings) SettingsDocument {
	doc := SettingsDocument{
		SchemaVersion: 1, DeviceID: id, FirmwareVersion: result.Firmware, Revision: uint64(*result.Revision),
		SnapshotID: result.ID, Editable: *result.Editable, Saved: *result.Saved,
	}
	seen := map[string]bool{}
	add := func(group *SettingsGroup, key, label, unit string) {
		if b, ok := result.Fields[key]; ok {
			seen[key] = true
			group.Fields = append(group.Fields, SettingsField{
				Key: key, Label: label, Unit: unit, Type: "integer", Min: &b[1], Max: &b[2],
				Value: json.RawMessage(strconv.FormatUint(uint64(b[0]), 10)),
			})
		}
	}
	for _, spec := range settingsLabels {
		group := SettingsGroup{Title: spec.title}
		for _, field := range spec.fields {
			add(&group, field[0], field[1], field[2])
		}
		if len(group.Fields) != 0 {
			doc.Groups = append(doc.Groups, group)
		}
	}
	var extra []string
	for key := range result.Fields {
		if !seen[key] {
			extra = append(extra, key)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		group := SettingsGroup{Title: "Другие параметры прошивки"}
		for _, key := range extra {
			add(&group, key, key, "")
		}
		doc.Groups = append(doc.Groups, group)
	}
	return doc
}
