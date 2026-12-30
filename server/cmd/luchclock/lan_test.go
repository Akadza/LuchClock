package main

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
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
	dir := t.TempDir()
	path := filepath.Join(dir, "dual.sqlite3")
	adminFile := filepath.Join(dir, "admins.json")
	if err := adminauth.SetPassword(adminFile, "admin1", "test-lan-password"); err != nil {
		t.Fatal(err)
	}
	manager, err := loadLANAdmin(&access, adminFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadLANAdmin(&access, ""); err == nil {
		t.Fatal("LAN without admin file accepted")
	}
	if _, err := loadLANAdmin(&access, filepath.Join(dir,"missing.json")); err == nil {
		t.Fatal("LAN with missing admin file accepted")
	}
	if _, err := loadLANAdmin(nil, adminFile); err == nil {
		t.Fatal("admin file without LAN accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runWithLAN(ctx, localAddr, path, 100, &access, manager) }()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 2*time.Second, Transport: &http.Transport{}, Jar:jar}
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
	stream, err := client.Get("http://"+lanAddr+"/api/v1/devices/stream")
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	stream.Body.Close()
	if err != nil || stream.StatusCode != 200 || !strings.HasPrefix(line, "retry: ") {
		t.Fatal("HTTP SSE", line, err)
	}
	const payload = `{"raw_angle":345}`
	const limits = `{"version":1,"limits":{"server":120,"clock-1":100,"clock-2":100,"clock-3":100,"clock-4":100}}`
	for _, tc := range []struct {
		method, addr, route, body string
		status                    int
	}{
		{"POST", localAddr, "/api/v1/simulator/clock-1/telemetry", payload, 204},
		{"GET", lanAddr, "/", "", 200},
		{"PUT", lanAddr, "/api/v1/journals/limits", limits, 401},
		{"POST", lanAddr, "/api/v1/auth/login", `{"username":"admin1","password":"test-lan-password"}`, 200},
		{"POST", lanAddr, "/api/v1/simulator/clock-1/telemetry", payload, 404},
		{"PUT", localAddr, "/api/v1/journals/limits", limits, 403},
		{"PUT", lanAddr, "/api/v1/journals/limits", `{"version":1,"limits":{"server":120,"clock-1":100,"clock-2":100,"clock-3":100,"clock-4":100}}`, 200},
		{"GET", localAddr, "/api/v1/journals/limits", "", 200},
		{"POST", lanAddr, "/api/v1/auth/logout", "{}", 200},
		{"PUT", lanAddr, "/api/v1/journals/limits", limits, 401},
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
