package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/telemetry"
)

func TestActualProxyPropagatesTraceContextWithoutOpaqueCallerData(t *testing.T) {
	parent := "00-11223344556677889900112233445566-1122334455667788-01"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Traceparent") != parent {
			t.Error("trace context did not cross the gateway transport")
		}
		if r.Header.Get("Baggage") != "" || r.Header.Get("Tracestate") != "" {
			t.Error("opaque caller data was forwarded")
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("authentication header changed")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	tracer, err := telemetry.New(context.Background(), telemetry.Settings{}, "development", "gateway", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer tracer.Shutdown()
	request := httptest.NewRequest("GET", "http://gateway.test/api/v1/catalog", nil)
	request.Header.Set("Traceparent", parent)
	request.Header.Set("Tracestate", "vendor=private-fixture")
	request.Header.Set("Baggage", "password=private-fixture")
	request.Header.Set("Authorization", "Bearer fixture")
	recorder := httptest.NewRecorder()
	tracer.Handler(newProxy(upstream.URL)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatal("proxy request failed")
	}
	if request.Header.Get("Baggage") != "password=private-fixture" {
		t.Fatal("proxy mutated caller headers")
	}
}
