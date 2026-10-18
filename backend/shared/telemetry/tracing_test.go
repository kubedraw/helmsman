package telemetry_test

import (
	"context"
	"encoding/json"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	"go.opentelemetry.io/otel/trace"
	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

func TestTraceSettingsUseCleanenvAndDoNotExposeEndpointCredentials(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("x", 40))
	for _, test := range []struct{ key, value string }{
		{"OTEL_EXPORTER_OTLP_ENDPOINT", "https://operator:private-value@collector.test"},
		{"OTEL_EXPORTER_OTLP_ENDPOINT", "https://collector.test?token=private-value"},
		{"OTEL_EXPORTER_OTLP_ENDPOINT", "file:///private-value"},
		{"OTEL_TRACES_SAMPLE_RATIO", "NaN"}, {"OTEL_TRACES_SAMPLE_RATIO", "2"},
		{"OTEL_EXPORT_TIMEOUT", "private-value"}, {"OTEL_EXPORT_TIMEOUT", "90s"},
	} {
		t.Run(test.key, func(t *testing.T) {
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://collector.test")
			t.Setenv(test.key, test.value)
			_, err := config.Load()
			if err == nil || strings.Contains(err.Error(), "private-value") {
				t.Fatal("invalid or secret-bearing trace settings were accepted or exposed")
			}
		})
	}
	if err := (telemetry.Settings{Endpoint: "http://collector.test", SampleRatio: 1, Timeout: time.Second}).Validate("production"); err == nil {
		t.Fatal("production plaintext collector accepted")
	}
}

func TestHTTPTracesJoinAcrossServicesAndExcludeSecretsAndIdentifiers(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "authorization=must-not-export")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS", "authorization=must-not-export")
	var mu sync.Mutex
	var exported []*collector.ExportTraceServiceRequest
	collectorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/traces" || r.Header.Get("Authorization") != "" {
			t.Error("collector URL or ambient credential isolation failed")
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var data collector.ExportTraceServiceRequest
		if err := proto.Unmarshal(body, &data); err != nil {
			t.Error(err)
		}
		mu.Lock()
		exported = append(exported, &data)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write([]byte{})
	}))
	defer collectorServer.Close()
	settings := telemetry.Settings{Endpoint: collectorServer.URL, SampleRatio: 1, Timeout: time.Second}
	upstreamTrace, err := telemetry.New(context.Background(), settings, "development", "storage", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer upstreamTrace.Shutdown()
	gatewayTrace, err := telemetry.New(context.Background(), settings, "development", "gateway", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer gatewayTrace.Shutdown()
	upstreamRouter := httpx.NewRouter()
	propagationResult := make(chan trace.SpanContext, 1)
	upstreamRouter.HandleFunc("GET /api/v1/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		propagationResult <- trace.SpanContextFromContext(r.Context())
		if r.Header.Get("Baggage") != "" || r.Header.Get("Tracestate") != "" {
			t.Error("opaque propagation data forwarded")
		}
		w.WriteHeader(204)
	})
	upstream := httptest.NewServer(upstreamTrace.Handler(upstreamRouter))
	defer upstream.Close()
	gatewayRouter := httpx.NewRouter()
	gatewayRouter.HandleFunc("GET /api/v1/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		request, _ := http.NewRequestWithContext(r.Context(), "GET", upstream.URL+"/api/v1/projects/private-project-id?token=must-not-export", nil)
		request.Header.Set("Baggage", "password=must-not-export")
		request.Header.Set("Tracestate", "vendor=must-not-export")
		response, e := (&http.Client{Transport: telemetry.Transport{}}).Do(request)
		if e != nil {
			t.Fatal(e)
		}
		_ = response.Body.Close()
		w.WriteHeader(response.StatusCode)
	})
	request := httptest.NewRequest("GET", "http://gateway.test/api/v1/projects/private-project-id?code=must-not-export", strings.NewReader("must-not-export"))
	request.Header.Set("Authorization", "Bearer must-not-export")
	request.Header.Set("Cookie", "session=must-not-export")
	request.Header.Set("Traceparent", "00-11223344556677889900112233445566-1122334455667788-01")
	request.Header.Set("Tracestate", "vendor=must-not-export")
	recorder := httptest.NewRecorder()
	gatewayTrace.Handler(gatewayRouter).ServeHTTP(recorder, request)
	propagated := <-propagationResult
	if recorder.Code != 204 || !propagated.IsValid() || propagated.TraceID().String() != "11223344556677889900112233445566" {
		t.Fatal("trace did not propagate across HTTP")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = gatewayTrace.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err = upstreamTrace.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	count := 0
	for _, batch := range exported {
		jsonBytes, _ := json.Marshal(batch)
		if strings.Contains(string(jsonBytes), "must-not-export") || strings.Contains(string(jsonBytes), "private-project-id") {
			t.Fatal("request data leaked into exported traces")
		}
		for _, resource := range batch.ResourceSpans {
			for _, scope := range resource.ScopeSpans {
				for _, span := range scope.Spans {
					count++
					if span.Name != "GET /api/v1/projects/{id}" {
						t.Fatalf("unexpected span name %s", span.Name)
					}
					if len(span.Attributes) != 3 || span.TraceState != "" {
						t.Fatal("unexpected trace attributes or opaque state")
					}
				}
			}
		}
	}
	if count != 2 {
		t.Fatalf("expected two service spans, got %d", count)
	}
}

func TestDisabledTracingAndStreamingRetainHTTPBehavior(t *testing.T) {
	tracer, err := telemetry.New(context.Background(), telemetry.Settings{}, "development", "test", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer tracer.Shutdown()
	handler := tracer.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: first\n\n")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		<-r.Context().Done()
	}))
	server := httptest.NewServer(handler)
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, "GET", server.URL, nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Close(response.Body)
	expected := []byte("data: first\n\n")
	actual := make([]byte, len(expected))
	if _, err = io.ReadFull(response.Body, actual); err != nil || string(actual) != string(expected) {
		t.Fatal("SSE was buffered or corrupted", err)
	}
	cancel()
}

func TestPropagationDropsSpoofedHeadersWithoutAValidContext(t *testing.T) {
	request, _ := http.NewRequest("GET", "http://service.test", nil)
	request.Header.Set("Traceparent", "caller-value")
	request.Header.Set("Tracestate", "private-value")
	request.Header.Set("Baggage", "private-value")
	telemetry.Inject(request)
	if request.Header.Get("Traceparent") != "" || request.Header.Get("Tracestate") != "" || request.Header.Get("Baggage") != "" {
		t.Fatal("spoofed propagation data retained")
	}
	request.Header = nil
	telemetry.Inject(request)
}

func TestPanicAndUnknownRoutesAreRecordedWithoutRawValues(t *testing.T) {
	batches := make(chan *collector.ExportTraceServiceRequest, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var batch collector.ExportTraceServiceRequest
		if err := proto.Unmarshal(raw, &batch); err != nil {
			t.Error(err)
		}
		batches <- &batch
		w.WriteHeader(200)
	}))
	defer server.Close()
	tracer, err := telemetry.New(context.Background(), telemetry.Settings{Endpoint: server.URL, SampleRatio: 1, Timeout: time.Second}, "development", "panic-test", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer tracer.Shutdown()
	router := httpx.NewRouter()
	router.HandleFunc("POST /api/v1/private/{id}", func(http.ResponseWriter, *http.Request) { panic("never-include-panic-value") })
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic was swallowed")
			}
		}()
		tracer.Handler(router).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "http://test/api/v1/private/raw-identifier", nil))
	}()
	tracer.Handler(router).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://test/missing/raw-identifier?token=never-include-panic-value", nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = tracer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	count := 0
	for count < 2 {
		select {
		case batch := <-batches:
			raw, _ := json.Marshal(&batch)
			if strings.Contains(string(raw), "never-include") || strings.Contains(string(raw), "raw-identifier") {
				t.Fatal("raw request/panic data exported")
			}
			for _, resource := range batch.ResourceSpans {
				for _, scope := range resource.ScopeSpans {
					for _, span := range scope.Spans {
						count++
						if span.Name == "POST /api/v1/private/{id}" && span.Status.GetCode() != 2 {
							t.Error("panic not marked as server error")
						}
					}
				}
			}
		case <-ctx.Done():
			t.Fatal("expected spans were not exported")
		}
	}
}

func TestUnavailableCollectorDoesNotFailHTTPOrExposeExporterErrors(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	restore := zap.ReplaceGlobals(zap.New(core))
	defer restore()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private-collector-response", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	tracer, err := telemetry.New(context.Background(), telemetry.Settings{Endpoint: server.URL, SampleRatio: 1, Timeout: time.Second}, "development", "failure-test", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer tracer.Shutdown()
	recorder := httptest.NewRecorder()
	tracer.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(recorder, httptest.NewRequest("GET", "http://test/", nil))
	if recorder.Code != 204 {
		t.Fatal("collector failure changed the API response")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if tracer.Flush(ctx) == nil {
		t.Fatal("collector rejection was silently accepted")
	}
	for _, entry := range logs.All() {
		raw, _ := json.Marshal(entry.ContextMap())
		if strings.Contains(entry.Message+string(raw), "private-collector-response") || strings.Contains(entry.Message+string(raw), server.URL) {
			t.Fatal("exporter details leaked into logs")
		}
	}
}
