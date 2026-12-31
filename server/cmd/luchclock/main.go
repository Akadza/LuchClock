package main

import (
	"context"
 "crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/devices"
 "github.com/Akadza/LuchClock/server/internal/deviceauth"
	"github.com/Akadza/LuchClock/server/internal/httpapi"
	"github.com/Akadza/LuchClock/server/internal/journal"
	"github.com/Akadza/LuchClock/server/internal/ntp"
 "github.com/Akadza/LuchClock/server/internal/ota"
)

func newServer(addr string) *http.Server {
	return serverFor(addr, httpapi.NewHandler())
}

func serverFor(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
}

func main() {
	limit := flag.Int("event-limit", journal.DefaultLimit, "initial per-device limit for new journals (1–1000)")
	path := flag.String("db", "", "local journal database (default ~/.local/share/luchclock/journals.sqlite3)")
	lanAddr := flag.String("lan", "", "optional private IPv4 dashboard address, e.g. 192.168.1.10:80")
	lanCIDR := flag.String("lan-cidr", "", "allowed private IPv4 client CIDRs, comma separated")
	adminFile := flag.String("admin-file", os.Getenv("LUCHCLOCK_ADMINS"), "private administrator file")
	deviceAddr:=flag.String("device-listen",os.Getenv("LUCHCLOCK_DEVICE_LISTEN"),"optional private HTTPS device listener")
 deviceCIDR:=flag.String("device-cidr",os.Getenv("LUCHCLOCK_DEVICE_CIDR"),"allowed device IPv4 client CIDRs")
 deviceDir:=flag.String("device-dir",os.Getenv("LUCHCLOCK_DEVICE_DIR"),"private device runtime directory")
 otaDir:=flag.String("ota-dir",os.Getenv("LUCHCLOCK_OTA_DIR"),"optional private OTA store (requires HTTPS device listener)")
 flag.Parse()
	if *limit < 1 || *limit > journal.MaxLimit || flag.NArg() != 0 || *path == ":memory:" {
		log.Fatal("expected a file database and an initial event limit of 1–1000")
	}
	if *path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal(err)
		}
		*path = filepath.Join(home, ".local", "share", "luchclock", "journals.sqlite3")
	}
	var lan *httpapi.LANAccess
	if *lanAddr != "" || *lanCIDR != "" {
		access, err := httpapi.ParseLANAccess(*lanAddr, *lanCIDR)
		if err != nil {
			log.Fatal(err)
		}
		lan = &access
	}
	// Do not silently interpret an old HTTPS deployment as cleartext HTTP.
	for _, name := range []string{"LUCHCLOCK_TLS_CERT", "LUCHCLOCK_TLS_KEY", "LUCHCLOCK_LAN_HTTP"} {
		if os.Getenv(name) != "" {
			log.Fatalf("obsolete %s: migrate the LAN configuration to HTTP (see AUTH.md)", name)
		}
	}
	manager, err := loadLANAdmin(lan, *adminFile)
	if err != nil {
		log.Fatal(err)
	}
	ingress,err:=loadDeviceIngress(*deviceAddr,*deviceCIDR,*deviceDir)
 if err!=nil{log.Fatal(err)}
 if *otaDir!=""{
  if ingress==nil{log.Fatal("OTA requires the authenticated HTTPS device listener")}
  updates,e:=ota.Open(*otaDir);if e!=nil{log.Fatal(e)};defer updates.Close();ingress.updates=updates
 }
 ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := runWithIngress(ctx, "127.0.0.1:8080", *path, *limit, lan, manager,ingress); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, addr, path string, limit int) error {
	return runWithLAN(ctx, addr, path, limit, nil, nil)
}

func loadLANAdmin(lan *httpapi.LANAccess, adminFile string) (*adminauth.Manager, error) {
	if lan == nil && adminFile == "" {
		return nil, nil
	}
	if lan == nil || adminFile == "" {
		return nil, errors.New("LAN HTTP requires a private LAN address, client CIDRs and administrator file together")
	}
	if _, port, err := net.SplitHostPort(lan.Address()); err != nil || port == "443" {
		return nil, errors.New("LAN HTTP requires a non-HTTPS port (normally 80)")
	}
	credentials, err := adminauth.Load(adminFile)
	if err != nil {
		return nil, fmt.Errorf("administrator file: %w", err)
	}
	return adminauth.New(credentials), nil
}

type deviceIngress struct {
 access httpapi.LANAccess
 credentials *deviceauth.Credentials
 tlsConfig *tls.Config
 updates *ota.Store
}

func loadDeviceIngress(address,cidr,dir string)(*deviceIngress,error){
 if address==""&&cidr==""&&dir==""{return nil,nil}
 if address==""||cidr==""||dir==""{return nil,errors.New("device listener requires address, CIDRs and runtime directory")}
 if _,err:=deviceauth.PrivateAddress(address);err!=nil{return nil,err}
 access,err:=httpapi.ParseLANAccess(address,cidr);if err!=nil{return nil,err}
 credentials,err:=deviceauth.Load(filepath.Join(dir,"devices.json"));if err!=nil{return nil,err}
 config,err:=deviceauth.TLSConfig(dir,address);if err!=nil{return nil,err}
 return &deviceIngress{access:access,credentials:credentials,tlsConfig:config},nil
}

func runWithLAN(ctx context.Context, addr, path string, limit int, lan *httpapi.LANAccess, manager *adminauth.Manager) error {
 return runWithIngress(ctx,addr,path,limit,lan,manager,nil)
}
func runWithIngress(ctx context.Context, addr, path string, limit int, lan *httpapi.LANAccess, manager *adminauth.Manager, ingress *deviceIngress) error {
	if (lan == nil) != (manager == nil) {
		return errors.New("LAN access and administrator credentials must be configured together")
	}
	// Bind first: a second invocation must not record a false startup.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	var lanListener net.Listener
	if lan != nil {
		lanListener, err = net.Listen("tcp4", lan.Address())
		if err != nil {
			return fmt.Errorf("LAN listener: %w", err)
		}
		defer lanListener.Close()
	}
	var deviceListener net.Listener
 if ingress!=nil{
  deviceListener,err=net.Listen("tcp4",ingress.access.Address())
  if err!=nil{return fmt.Errorf("device listener: %w",err)}
  defer deviceListener.Close()
 }
 store, err := journal.Open(path, devices.Defaults(limit))
	if err != nil {
		return err
	}
	defer store.Close()
	registry := devices.NewRegistryWithStore(store)
	localHandler := httpapi.HandlerForRegistry(registry)
	if lan != nil {
		localHandler = httpapi.ReadOnlyLocalHandler(registry)
	}
	if ingress!=nil {localHandler=httpapi.DeviceReadOnlyLocalHandler(registry)}
 srv := serverFor(addr, localHandler)
	servers := []*http.Server{srv}
 var updates *ota.Store
 if ingress!=nil{updates=ingress.updates}
	if lan != nil {
		servers = append(servers, serverFor(lan.Address(), lan.AdminHandler(registry, manager,updates)))
	}
	var deviceServer *http.Server
 if ingress!=nil {
  deviceServer=serverFor(ingress.access.Address(),ingress.access.ControllerHandler(registry,ingress.credentials,ingress.updates))
  deviceServer.TLSConfig=ingress.tlsConfig
  // ESP-IDF uses HTTP/1.1; do not negotiate HTTP/2 on this dedicated endpoint.
  deviceServer.TLSNextProto=map[string]func(*http.Server,*tls.Conn,http.Handler){}
  deviceServer.WriteTimeout=5*time.Second
  servers=append(servers,deviceServer)
 }
 requests, stopRequests := context.WithCancel(context.Background())
	defer stopRequests()
	for _, server := range servers {
		server.BaseContext = func(net.Listener) context.Context { return requests }
		defer server.Close()
	}
	if err := store.Append(devices.ServerRecord("server_started", "Сервер запущен")); err != nil {
		return fmt.Errorf("record startup: %w", err)
	}
	log.Printf("LuchClock: listening on %s, journals %s", ln.Addr(), path)
	done := make(chan error, len(servers))
	go func() { done <- srv.Serve(ln) }()
	if lan != nil {
		log.Printf("LuchClock: HTTP dashboard on %s (administrator sign-in for writes; passwords and sessions are not encrypted in transit)", lanListener.Addr())
		go func() { done <- servers[1].Serve(lanListener) }()
	}
	if ingress!=nil {
  log.Printf("LuchClock: HTTPS device ingress on %s; local simulator writes disabled",deviceListener.Addr())
  go func(){done<-deviceServer.ServeTLS(deviceListener,"","")}()
 }
 ntpCtx, cancelNTP := context.WithCancel(ctx)
 ntpDone := make(chan struct{})
 go func() {
  defer close(ntpDone)
  ntp.Run(ntpCtx, registry.SetServerNTP, registry.RecordNTPTransition)
 }()
 stopNTP := func() { cancelNTP(); <-ntpDone }
 defer stopNTP()
 ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			registry.Tick()
		case <-ctx.Done():
			stopNTP()
			stopRequests() // release SSE readers before draining the HTTP server
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var shutdownErr error
			for _, server := range servers {
				shutdownErr = errors.Join(shutdownErr, server.Shutdown(shutdown))
			}
			for range servers {
				if err := <-done; !errors.Is(err, http.ErrServerClosed) {
					shutdownErr = errors.Join(shutdownErr, err)
				}
			}
			if shutdownErr != nil {
				return shutdownErr
			}
			registry.Tick()
			if bad, lost := registry.JournalStatus(); bad || lost != 0 {
				return fmt.Errorf("journal incomplete at shutdown: pending failure=%t dropped=%d", bad, lost)
			}
			return store.Append(devices.ServerRecord("server_stopped", "Сервер штатно остановлен"))
		}
	}
}
