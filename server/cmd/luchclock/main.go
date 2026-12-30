package main

import (
	"context"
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
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, "127.0.0.1:8080", *path, *limit); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, addr, path string, limit int) error {
	// Bind first: a second invocation must not record a false startup.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	store, err := journal.Open(path, devices.Defaults(limit))
	if err != nil {
		return err
	}
	defer store.Close()
	registry := devices.NewRegistryWithStore(store)
	srv := serverFor(addr, httpapi.HandlerForRegistry(registry))
	requests, stopRequests := context.WithCancel(context.Background())
	defer stopRequests()
	srv.BaseContext = func(net.Listener) context.Context { return requests }
	if err := store.Append(devices.ServerRecord("server_started", "Сервер запущен")); err != nil {
		return fmt.Errorf("record startup: %w", err)
	}
	log.Printf("LuchClock: listening on %s, journals %s", ln.Addr(), path)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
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
			if err := srv.Shutdown(shutdown); err != nil {
				_ = srv.Close()
				return err
			}
			if err := <-done; !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			registry.Tick()
			if bad, lost := registry.JournalStatus(); bad || lost != 0 {
				return fmt.Errorf("journal incomplete at shutdown: pending failure=%t dropped=%d", bad, lost)
			}
			return store.Append(devices.ServerRecord("server_stopped", "Сервер штатно остановлен"))
		}
	}
}
