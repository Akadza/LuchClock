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
	"github.com/Akadza/LuchClock/server/internal/httpapi"
	"github.com/Akadza/LuchClock/server/internal/journal"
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
	cert := flag.String("tls-cert", os.Getenv("LUCHCLOCK_TLS_CERT"), "LAN HTTPS certificate")
	key := flag.String("tls-key", os.Getenv("LUCHCLOCK_TLS_KEY"), "LAN HTTPS private key")
	adminFile := flag.String("admin-file", os.Getenv("LUCHCLOCK_ADMINS"), "private administrator file")
	viewerAddr := flag.String("lan-http", os.Getenv("LUCHCLOCK_LAN_HTTP"), "optional read-only LAN HTTP address")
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
	secure, err := loadSecureLAN(lan, *lanCIDR, *cert, *key, *adminFile, *viewerAddr)
	if err != nil { log.Fatal(err) }
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := runWithOptions(ctx, "127.0.0.1:8080", *path, *limit, lan, secure); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, addr, path string, limit int) error {
	return runWithLAN(ctx, addr, path, limit, nil)
}

func runWithLAN(ctx context.Context, addr, path string, limit int, lan *httpapi.LANAccess) error {
	return runWithOptions(ctx,addr,path,limit,lan,nil)
}

type secureLAN struct {
	tls *tls.Config
	admin *adminauth.Manager
	viewer *httpapi.LANAccess
	crlPath string
}

func loadSecureLAN(lan *httpapi.LANAccess, cidrs, certPath, keyPath, adminFile, viewerAddr string) (*secureLAN,error) {
	if certPath=="" && keyPath=="" && adminFile=="" && viewerAddr=="" { return nil,nil }
	if lan==nil || certPath=="" || keyPath=="" || adminFile=="" {
		return nil,errors.New("HTTPS mode requires LAN address, certificate, key and admin file together")
	}
	cert,err:=tls.LoadX509KeyPair(certPath,keyPath)
	if err!=nil { return nil,err }
	now:=time.Now()
	if cert.Leaf==nil || now.Before(cert.Leaf.NotBefore) || !now.Before(cert.Leaf.NotAfter) {
		return nil,errors.New("LAN TLS certificate is not currently valid")
	}
	if err:=cert.Leaf.VerifyHostname(lan.IP().String());err!=nil { return nil,fmt.Errorf("TLS certificate: %w",err) }
	credentials,err:=adminauth.Load(adminFile)
	if err!=nil { return nil,err }
	secure:=&secureLAN{tls:&tls.Config{MinVersion:tls.VersionTLS12,Certificates:[]tls.Certificate{cert}},admin:adminauth.New(credentials)}
	if viewerAddr!="" {
		viewer,err:=httpapi.ParseLANAccess(viewerAddr,cidrs)
		if err!=nil { return nil,err }
		if viewer.IP()!=lan.IP() || viewer.Address()==lan.Address() {
			return nil,errors.New("HTTP viewer must listen on the same LAN IP and another port")
		}
		secure.viewer=&viewer
		secure.crlPath=filepath.Join(filepath.Dir(certPath),"ca.crl")
	}
	return secure,nil
}

func runWithOptions(ctx context.Context, addr, path string, limit int, lan *httpapi.LANAccess, secure *secureLAN) error {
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
	var viewerListener net.Listener
	if secure != nil && secure.viewer != nil {
		viewerListener, err = net.Listen("tcp4", secure.viewer.Address())
		if err != nil { return fmt.Errorf("HTTP viewer listener: %w",err) }
		defer viewerListener.Close()
	}
	store, err := journal.Open(path, devices.Defaults(limit))
	if err != nil {
		return err
	}
	defer store.Close()
	registry := devices.NewRegistryWithStore(store)
	localHandler := httpapi.HandlerForRegistry(registry)
	if secure != nil { localHandler = httpapi.ReadOnlyLocalHandler(registry) }
	srv := serverFor(addr, localHandler)
	servers := []*http.Server{srv}
	if lan != nil {
		if secure != nil {
			tlsServer:=serverFor(lan.Address(),lan.SecureHandler(registry,secure.admin))
			tlsServer.TLSConfig=secure.tls
			servers=append(servers,tlsServer)
			if secure.viewer!=nil { servers=append(servers,serverFor(secure.viewer.Address(),secure.viewer.ViewerHandler(registry, secure.crlPath))) }
		} else {
			servers=append(servers,serverFor(lan.Address(),lan.Handler(registry)))
		}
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
		if secure != nil {
			log.Printf("LuchClock: HTTPS dashboard on %s (administrator sign-in for writes)",lanListener.Addr())
			go func(){ done <- servers[1].ServeTLS(lanListener,"","") }()
			if viewerListener!=nil {
				log.Printf("LuchClock: read-only HTTP dashboard and CRL on %s",viewerListener.Addr())
				go func(){ done <- servers[2].Serve(viewerListener) }()
			}
		} else {
			log.Printf("LuchClock: LAN dashboard listening on %s (client CIDRs restricted, no user authentication)", lanListener.Addr())
			go func(){ done <- servers[1].Serve(lanListener) }()
		}
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			registry.Tick()
		case <-ctx.Done():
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
