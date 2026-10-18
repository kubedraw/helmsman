// Package telemetry exports bounded HTTP traces without request content or credentials.
package telemetry

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap"
)

type Settings struct {
	Endpoint    string        `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
	SampleRatio float64       `env:"OTEL_TRACES_SAMPLE_RATIO" env-default:"0.1"`
	Timeout     time.Duration `env:"OTEL_EXPORT_TIMEOUT" env-default:"5s"`
}

func (s Settings) Validate(environment string) error {
	if s.Endpoint == "" {
		return nil
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("invalid OTEL_EXPORTER_OTLP_ENDPOINT")
	}
	if environment == "production" && u.Scheme != "https" {
		return errors.New("production trace export requires HTTPS")
	}
	if math.IsNaN(s.SampleRatio) || math.IsInf(s.SampleRatio, 0) || s.SampleRatio < 0 || s.SampleRatio > 1 {
		return errors.New("OTEL_TRACES_SAMPLE_RATIO must be between 0 and 1")
	}
	if s.Timeout < time.Second || s.Timeout > 30*time.Second {
		return errors.New("OTEL_EXPORT_TIMEOUT must be between 1s and 30s")
	}
	return nil
}

type Tracing struct {
	tracer   trace.Tracer
	provider *sdktrace.TracerProvider
}

func New(ctx context.Context, s Settings, environment, service, version string) (*Tracing, error) {
	if err := s.Validate(environment); err != nil {
		return nil, err
	}
	if s.Endpoint == "" {
		return &Tracing{tracer: noop.NewTracerProvider().Tracer("helmsman/http")}, nil
	}
	endpoint, _ := url.Parse(s.Endpoint)
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/v1/traces"
	// Override exporter options explicitly. Authentication material from ambient
	// OTEL header variables must not be collected or included in error messages.
	exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint.String()), otlptracehttp.WithHeaders(map[string]string{}),
		otlptracehttp.WithTimeout(s.Timeout), otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}), otlptracehttp.WithCompression(otlptracehttp.NoCompression))
	if err != nil {
		return nil, errors.New("cannot configure trace exporter")
	}
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) { zap.L().Warn("Trace export failed") }))
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithResource(resource.NewWithAttributes("", attribute.String("service.name", service), attribute.String("service.version", version), attribute.String("deployment.environment.name", environment))),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(s.SampleRatio))),
		sdktrace.WithBatcher(exporter, sdktrace.WithMaxQueueSize(512), sdktrace.WithMaxExportBatchSize(128), sdktrace.WithBatchTimeout(2*time.Second), sdktrace.WithExportTimeout(s.Timeout)),
	)
	return &Tracing{tracer: provider.Tracer("helmsman/http"), provider: provider}, nil
}
func (t *Tracing) Shutdown() {
	if t == nil || t.provider == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := t.provider.Shutdown(ctx); err != nil {
		zap.L().Warn("Trace shutdown did not flush all spans")
	}
}
func (t *Tracing) Flush(ctx context.Context) error {
	if t == nil || t.provider == nil {
		return nil
	}
	return t.provider.ForceFlush(ctx)
}

type routeKey struct{}

func RecordRoute(ctx context.Context, pattern string) {
	if route, ok := ctx.Value(routeKey{}).(*string); ok && pattern != "" {
		if _, value, found := strings.Cut(pattern, " "); found {
			pattern = value
		}
		*route = pattern
	}
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (w *responseWriter) WriteHeader(status int) {
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}
func (w *responseWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(body)
}
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *responseWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
func (t *Tracing) Handler(next http.Handler) http.Handler {
	if t == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/ready" || r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.MapCarrier{"traceparent": r.Header.Get("traceparent")})
		method := r.Method
		switch method {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		default:
			method = "OTHER"
		}
		ctx, span := t.tracer.Start(ctx, "HTTP "+method, trace.WithSpanKind(trace.SpanKindServer))
		route := "unmatched"
		ctx = context.WithValue(ctx, routeKey{}, &route)
		writer := &responseWriter{ResponseWriter: w}
		defer func() {
			panicValue := recover()
			status := writer.status
			if status == 0 {
				status = 200
			}
			if panicValue != nil {
				status = 500
			}
			span.SetName(method + " " + route)
			span.SetAttributes(attribute.String("http.request.method", method), attribute.String("http.route", route), attribute.Int("http.response.status_code", status))
			if status >= 500 {
				span.SetStatus(codes.Error, "HTTP server error")
			}
			span.End()
			if panicValue != nil {
				panic(panicValue)
			}
		}()
		next.ServeHTTP(writer, r.WithContext(ctx))
	})
}

// Inject propagates only W3C trace context. Baggage and caller-supplied trace
// headers without a valid request context are never forwarded.
func Inject(r *http.Request) {
	if r.Header == nil {
		r.Header = make(http.Header)
	}
	r.Header.Del("traceparent")
	r.Header.Del("tracestate")
	r.Header.Del("baggage")
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(r.Context(), carrier)
	if parent := carrier["traceparent"]; parent != "" {
		r.Header.Set("traceparent", parent)
	}
}

type Transport struct{ Base http.RoundTripper }

func (t Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header = r.Header.Clone()
	Inject(copy)
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(copy)
}
func Fields(ctx context.Context) []zap.Field {
	span := trace.SpanContextFromContext(ctx)
	if !span.IsValid() {
		return nil
	}
	return []zap.Field{zap.String("trace_id", span.TraceID().String()), zap.String("span_id", span.SpanID().String())}
}
