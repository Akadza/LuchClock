package main

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/httpapi"
	"github.com/Akadza/LuchClock/server/internal/journal"
)

func TestDualListener(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var privateIP netip.Addr
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
			privateIP = p.Addr()
			break
		}
	}
	if !privateIP.IsValid() {
		t.Skip("no RFC1918 IPv4 interface")
	}
	available := func(ip string) string {
		t.Helper()
		l, err := net.Listen("tcp4", ip+":0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		l.Close()
		return addr
	}
	localAddr, lanAddr := available("127.0.0.1"), available(privateIP.String())
	access, err := httpapi.ParseLANAccess(lanAddr, privateIP.String()+"/32")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "dual.sqlite3")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runWithLAN(ctx, localAddr, path, 100, &access) }()
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	request := func(method, addr, path, body string) (int, error) {
		r, err := http.NewRequest(method, "http://"+addr+path, strings.NewReader(body))
		if err != nil {
			return 0, err
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://"+addr)
		r.Header.Set("X-LuchClock", "dashboard")
		res, err := client.Do(r)
		if err != nil {
			return 0, err
		}
		res.Body.Close()
		return res.StatusCode, nil
	}
	for i := 0; ; i++ {
		status, err := request("GET", lanAddr, "/healthz", "")
		if err == nil && status == 200 {
			break
		}
		if i >= 100 {
			t.Fatalf("LAN readiness: %v HTTP %d", err, status)
		}
		select {
		case err := <-done:
			t.Fatal(err)
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	const payload = `{"raw_angle":345}`
	for _, tc := range []struct {
		method, addr, route, body string
		status                    int
	}{
		{"POST", localAddr, "/api/v1/simulator/clock-1/telemetry", payload, 204},
		{"POST", lanAddr, "/api/v1/simulator/clock-1/telemetry", payload, 404},
		{"PUT", lanAddr, "/api/v1/journals/limits", `{"version":1,"limits":{"server":120,"clock-1":100,"clock-2":100,"clock-3":100,"clock-4":100}}`, 200},
		{"GET", localAddr, "/api/v1/journals/limits", "", 200},
	} {
		got, err := request(tc.method, tc.addr, tc.route, tc.body)
		if err != nil || got != tc.status {
			t.Fatalf("%s %s: HTTP %d, %v", tc.addr, tc.route, got, err)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("both HTTP listeners must shut down")
	}
	// Use a clean restart to verify that the LAN write and local telemetry
	// shared one persistent database.
	for _, addr := range []string{localAddr, lanAddr} {
		if _, err := request("GET", addr, "/healthz", ""); err == nil {
			t.Fatalf("listener still serving on %s", addr)
		}
	}
	store, err := journal.Open(path, devices.Defaults(100))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if store.Config().Limits["server"] != 120 {
		t.Fatal("LAN limit lost after shutdown")
	}
}
