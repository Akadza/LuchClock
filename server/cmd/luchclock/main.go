package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/Akadza/LuchClock/server/internal/httpapi"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func newServer(addr string) *http.Server {
	return newServerWithEventLimit(addr, devices.DefaultEventLimit)
}

func newServerWithEventLimit(addr string, limit int) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           httpapi.NewHandlerWithEventLimit(limit),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
}

func main() {
	// Development only: no LAN listener before authentication and TLS.
	limit := flag.Int("event-limit", devices.DefaultEventLimit, "maximum events per controller (RAM)")
	flag.Parse()
	if *limit < 1 || *limit > devices.MaxEventLimit || flag.NArg() != 0 {
		log.Fatal("invalid -event-limit (expected 1–1000) or positional arguments")
	}
	srv := newServerWithEventLimit("127.0.0.1:8080", *limit)
	log.Printf("LuchClock: listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
