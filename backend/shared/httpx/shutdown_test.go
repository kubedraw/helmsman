package httpx

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeWaitsForInflightRequestDuringShutdown(t *testing.T) {
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	lifecycle := NewLifecycle(nil)
	server := NewServer(address, lifecycle.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-release; w.WriteHeader(204) })))
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, server, lifecycle) }()
	client := &http.Client{Timeout: 5 * time.Second}
	received := make(chan error, 1)
	go func() {
		for i := 0; i < 100; i++ {
			response, e := client.Get("http://" + address + "/slow")
			if e == nil {
				_ = response.Body.Close()
				received <- nil
				return
			}
			select {
			case <-started:
				received <- e
				return
			default:
				time.Sleep(10 * time.Millisecond)
			}
		}
		received <- context.DeadlineExceeded
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("HTTP did not start")
	}
	cancel()
	select {
	case e := <-served:
		t.Fatalf("Serve returned while request active: %v", e)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if e := <-received; e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-served:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not finish")
	}
	if !lifecycle.draining.Load() {
		t.Fatal("readiness remained enabled")
	}
}
