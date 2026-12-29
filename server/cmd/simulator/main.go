// Command simulator publishes synthetic AS5600 samples to the loopback development API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	serverURL = "http://127.0.0.1:8080"
	angleStep = 16
)

func run(ctx context.Context, client *http.Client, baseURL string, ticks <-chan time.Time, report func(error)) {
	offset := 0
	for {
		if ctx.Err() != nil {
			return
		}
		if err := publishRound(ctx, client, baseURL, offset); err != nil && ctx.Err() == nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
			offset = (offset + angleStep) % 4096
		}
	}
}

// A failed device is reported without preventing the other devices from updating.
func publishRound(ctx context.Context, client *http.Client, baseURL string, offset int) error {
	var failures []error
	for i := 0; i < 4; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		id := fmt.Sprintf("clock-%d", i+1)
		angle := (offset + i*1024) % 4096
		if err := publishSample(ctx, client, baseURL, id, angle); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func publishSample(ctx context.Context, client *http.Client, baseURL, id string, angle int) error {
	body := strings.NewReader(fmt.Sprintf(`{"raw_angle":%d}`, angle))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/simulator/"+id+"/telemetry", body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1024))
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return nil
}

func main() {
	interval := flag.Duration("interval", time.Second, "sample interval (minimum 100ms)")
	flag.Parse()
	if *interval < 100*time.Millisecond || flag.NArg() != 0 {
		log.Fatal("expected -interval of at least 100ms and no positional arguments")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	log.Printf("simulator: four synthetic clocks, target %s, interval %s", serverURL, *interval)
	run(ctx, client, serverURL, ticker.C, func(err error) {
		log.Printf("simulator: %v", err)
	})
}
