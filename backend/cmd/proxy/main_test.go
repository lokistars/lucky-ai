package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func TestServeDrainsInFlightRequest(t *testing.T) {
	ln := listen(t)
	started := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, "done")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	served := make(chan error, 1)
	go func() { served <- serve(ctx, ln, handler, 5*time.Second, testLogger()) }()

	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			body <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()

	<-started
	cancel()

	if got := <-body; got != "done" {
		t.Fatalf("in-flight request body = %q, want %q", got, "done")
	}
	if err := <-served; err != nil {
		t.Fatalf("serve = %v, want nil after a graceful shutdown", err)
	}
}

func TestServeStopsListening(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()

	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, ln, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), time.Second, testLogger())
	}()

	cancel()
	if err := <-served; err != nil {
		t.Fatalf("serve = %v, want nil", err)
	}

	if resp, err := http.Get("http://" + addr + "/"); err == nil {
		resp.Body.Close()
		t.Fatal("listener still accepting connections after shutdown")
	}
}

func TestServeCallsShutdownHooks(t *testing.T) {
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())

	var called bool
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, ln, http.NotFoundHandler(), 5*time.Second, testLogger(), func() { called = true })
	}()

	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serve = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("serve did not return promptly after cancel")
	}
	if !called {
		t.Fatal("shutdown hook was not called")
	}
}

func TestServeReportsListenerFailure(t *testing.T) {
	ln := listen(t)
	ln.Close()

	if err := serve(context.Background(), ln, http.NotFoundHandler(), time.Second, testLogger()); err == nil {
		t.Fatal("serve returned nil for a closed listener")
	}
}
