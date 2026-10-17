package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadinessUsesConfiguredPortAndStatus(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" {
			t.Error("wrong readiness path")
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PORT", port)
	if code := check(nil); code != 0 {
		t.Fatal("ready service rejected")
	}
	status = http.StatusServiceUnavailable
	if code := check(nil); code != 1 {
		t.Fatal("unready service accepted")
	}
	t.Setenv("PORT", "private-invalid-value")
	if code := check(nil); code != 1 {
		t.Fatal("invalid port accepted")
	}
	status = http.StatusOK
	if code := check([]string{server.URL + "/ready"}); code != 0 {
		t.Fatal("explicit address ignored")
	}
}
