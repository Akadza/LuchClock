package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestParseLANAccess(t *testing.T) {
	for _, tc := range []struct {
		address, cidr string
		want          bool
	}{
		{"192.168.42.10:80", "192.168.42.0/24", true},
		{"10.1.2.3:8080", "10.1.2.3/32", true},
		{"172.31.5.7:80", "172.16.0.0/12", true},
		{"127.0.0.1:80", "127.0.0.0/8", false},
		{"0.0.0.0:80", "0.0.0.0/0", false},
		{"203.0.113.1:80", "203.0.113.0/24", false},
		{"192.168.42.10:0", "192.168.42.0/24", false},
		{"192.168.42.10", "192.168.42.0/24", false},
		{"192.168.42.10:80", "192.168.43.0/24", true},
		{"192.168.42.10:80", "192.168.43.15/32", true},
		{"192.168.42.10:80", "192.168.42.0/24,192.168.43.15/32, 10.1.2.0/24", true},
		{"192.168.42.10:80", "192.168.42.0/24,203.0.113.1/32", false},
		{"192.168.42.10:80", "192.168.42.0/24,0.0.0.0/0", false},
		{"192.168.42.10:80", "192.168.42.0/24,192.168.43.1/24", false},
		{"192.168.42.10:80", "192.168.42.0/24,", false},
		{"192.168.42.10:80", ",192.168.42.0/24", false},
		{"192.168.42.10:80", "192.168.42.0/24,fd00::/64", false},
		{"192.168.42.10:80", "192.168.42.1/24", false},
		{"192.168.42.10:80", "0.0.0.0/0", false},
		{"[fd00::1]:80", "fd00::/64", false},
		{"192.168.42.10:80", "", false},
		{"", "192.168.42.0/24", false},
	} {
		_, err := ParseLANAccess(tc.address, tc.cidr)
		if (err == nil) != tc.want {
			t.Errorf("%s %s: %v", tc.address, tc.cidr, err)
		}
	}
}

func TestLANAccessAndLimits(t *testing.T) {
	access, err := ParseLANAccess("192.168.42.10:80", "192.168.42.0/24,192.168.43.15/32")
	if err != nil {
		t.Fatal(err)
	}
	registry := devices.NewRegistry()
	defer registry.Journals().Close()
	h := access.Handler(registry)
	const valid = `{"version":1,"limits":{"clock-1":100,"clock-2":100,"clock-3":100,"clock-4":100,"server":120}}`
	request := func(method, path, host, peer, origin, site, header, body string) int {
		t.Helper()
		req := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-For", "192.168.42.9") // Must never override the real peer.
		req.Header.Set("X-Forwarded-Host", "192.168.42.10")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", site)
		req.Header.Set("X-LuchClock", header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	const host = "192.168.42.10"
	const peer = "192.168.42.11:12345"
	const origin = "http://" + host
	const path = "/api/v1/journals/limits"
	for _, tc := range []struct {
		method, path, host, peer, origin, site, header, body string
		status                                               int
	}{
		{"GET", "/", host, peer, "", "", "", "", 200},
		{"GET", "/devices/clock-1", host + ":80", peer, "", "", "", "", 200},
		{"GET", "/assets/favicon.svg", host, peer, "", "", "", "", 200},
		{"GET", path, host, "192.168.43.2:40000", "", "", "", "", 403},
		{"GET", "/healthz", host, "192.168.43.15:40000", "", "", "", "", 200},
		{"GET", "/", host, "192.168.43.15:40000", "", "", "", "", 200},
		{"GET", "/", host, "192.168.43.16:40000", "", "", "", "", 403},
		{"GET", "/", host, "127.0.0.1:40000", "", "", "", "", 403},
		{"GET", "/", "other.example", peer, "", "", "", "", 421},
		{"GET", "/", host + ":8080", peer, "", "", "", "", 421},
		{"POST", "/api/v1/simulator/clock-1/telemetry", host, peer, origin, "same-origin", "", `{"raw_angle":123}`, 404},
		{"PUT", path, host, peer, "http://other.example", "cross-site", "dashboard", valid, 403},
		{"PUT", path, host, peer, origin, "same-origin", "", valid, 403},
		{"PUT", path, host, peer, origin, "cross-site", "dashboard", valid, 403},
		{"PUT", path, host, "192.168.43.16:40000", origin, "same-origin", "dashboard", valid, 403},
		{"PUT", path, host, "192.168.43.15:40000", origin, "same-origin", "dashboard", valid, 200},
	} {
		if got := request(tc.method, tc.path, tc.host, tc.peer, tc.origin, tc.site, tc.header, tc.body); got != tc.status {
			t.Fatalf("%s %s: got %d want %d", tc.method, tc.path, got, tc.status)
		}
	}
	if got := registry.Journals().Config().Limits["server"]; got != 120 {
		t.Fatal("LAN update did not reach shared journal", got)
	}
	// The separate loopback handler retains simulator ingestion.
	req := httptest.NewRequest("POST", "/api/v1/simulator/clock-1/telemetry", strings.NewReader(`{"raw_angle":123}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	HandlerForRegistry(registry).ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatal("loopback simulator", rec.Code)
	}
}
