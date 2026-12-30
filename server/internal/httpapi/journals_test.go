package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/journal"
)

func TestJournalLimitsAPI(t *testing.T) {
	registry := devices.NewRegistry()
	defer registry.Journals().Close()
	h := HandlerForRegistry(registry)
	const path = "/api/v1/journals/limits"
	request := func(method, route, origin, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:18080"+route, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-LuchClock", "dashboard")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	const local = "http://127.0.0.1:18080"
	get := request("GET", path, "", "")
	var config journal.Config
	if get.Code != 200 || json.Unmarshal(get.Body.Bytes(), &config) != nil ||
		len(config.Limits) != 5 || config.Version != 1 || config.Limits["server"] != 100 {
		t.Fatal(get.Body.String())
	}
	const valid = `{"version":1,"limits":{"clock-1":1,"clock-2":99,"clock-3":105,"clock-4":1000,"server":50},"confirm_prune":true}`
	for _, tc := range []struct {
		origin string
		body   string
		want   int
	}{
		{"", valid, 403}, {"http://other.example", valid, 403},
		{local, `{"version":1,"limits":{"server":10}}`, 400},
		{local, valid + "{}", 400},
		{local, `{"version":1,"limits":{"clock-1":1,"clock-2":99,"clock-3":105,"clock-4":1000,"server":50}}`, 428},
		{local, valid, 200}, {local, valid, 409},
	} {
		w := request("PUT", path, tc.origin, tc.body)
		if w.Code != tc.want {
			t.Fatalf("got %d want %d: %s", w.Code, tc.want, w.Body.String())
		}
	}
	var page journal.Page
	res := request("GET", "/api/v1/server/events", "", "")
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &page) != nil || page.Limit != 50 ||
		len(page.Events) != 1 || page.Events[0].Code != "limits_changed" {
		t.Fatal(res.Body.String())
	}
	if res := request("GET", "/api/v1/devices/server/events", "", ""); res.Code != 404 {
		t.Fatal("server is not a device")
	}
	snap := currentSnapshot(registry)
	if snap.ServerRevision != page.Revision || snap.Devices[0].EventRevision != 1 {
		t.Fatal("limits not reflected by SSE", snap)
	}
}
