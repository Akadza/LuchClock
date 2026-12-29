package main

import (
	"log"
	"net/http"
	"time"

	"github.com/Akadza/LuchClock/server/internal/httpapi"
)

func newServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           httpapi.NewHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
}

func main() {
	// Development only: no LAN listener before authentication and TLS.
	srv := newServer("127.0.0.1:8080")
	log.Printf("LuchClock: listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
