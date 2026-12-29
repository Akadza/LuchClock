package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSettingsUnavailableWithoutFirmware(t *testing.T) {
	h := NewHandler()
	for _, tc := range []struct {
		method, path string
		want int
	}{
		{"GET", "/api/v1/devices/clock-1/settings", 503},
		{"GET", "/api/v1/devices/clock-5/settings", 404},
		{"POST", "/api/v1/devices/clock-1/settings", 405},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want { t.Errorf("%s %s: %d != %d", tc.method, tc.path, w.Code, tc.want) }
	}
}

func TestSettingsProviderDynamicFields(t *testing.T) {
	mux := http.NewServeMux()
	doc := SettingsDocument{SchemaVersion: 1, DeviceID: "clock-2", FirmwareVersion: "test-v2", Revision: 8,
		Groups: []SettingsGroup{{Title:"New firmware group", Fields: []SettingsField{
			{Key:"unknown_field", Label:"New parameter", Type:"integer", Value:json.RawMessage("42"), Unit:"s"},
		}}},
	}
	registerSettings(mux, func(id string) bool { return id == "clock-2" || id == "clock-3" }, func(id string) (SettingsDocument,bool) { return doc,true })
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET","/api/v1/devices/clock-2/settings",nil))
	var got SettingsDocument
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Groups) != 1 || len(got.Groups[0].Fields) != 1 || got.Groups[0].Fields[0].Key != "unknown_field" || string(got.Groups[0].Fields[0].Value) != "42" {
		t.Fatalf("unexpected schema: %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET","/api/v1/devices/clock-3/settings",nil))
	if w.Code != 503 { t.Fatal("cross-device settings response accepted") }
}
