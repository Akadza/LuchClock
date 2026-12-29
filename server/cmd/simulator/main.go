package main

import (
	"context"
	"net/http"
	"time"
)

func run(_ context.Context, _ *http.Client, _ string, _ <-chan time.Time, _ func(error)) {
	// RED: the simulator has no publishing behavior yet.
}

func main() {}
