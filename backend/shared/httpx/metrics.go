package httpx

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type routeKey struct{}

func observeRoute(r *http.Request, pattern string) {
	telemetry.RecordRoute(r.Context(), pattern)
	if target, ok := r.Context().Value(routeKey{}).(*string); ok && pattern != "" {
		*target = pattern
	}
}

type metricKey struct{ method, route, status string }
type measurement struct {
	count    int64
	duration float64
	buckets  [10]int64
}

var bounds = [10]float64{.005, .01, .025, .05, .1, .5, 1, 5, 30, 60}

type metrics struct {
	mu     sync.Mutex
	values map[metricKey]measurement
	active atomic.Int64
}

func newMetrics() *metrics { return &metrics{values: map[metricKey]measurement{}} }

type metricsWriter struct {
	http.ResponseWriter
	status int
}

func (w *metricsWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *metricsWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(b)
}
func (w *metricsWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *metricsWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
func (m *metrics) observe(next http.Handler, w http.ResponseWriter, r *http.Request) {
	route := "unmatched"
	r = r.WithContext(context.WithValue(r.Context(), routeKey{}, &route))
	writer := &metricsWriter{ResponseWriter: w}
	method := r.Method
	switch method {
	case "GET", "HEAD", "POST", "PUT", "DELETE", "PATCH", "OPTIONS":
	default:
		method = "OTHER"
	}
	start := time.Now()
	m.active.Add(1)
	defer m.active.Add(-1)
	next.ServeHTTP(writer, r)
	if writer.status == 0 {
		writer.status = 200
	}
	duration := time.Since(start).Seconds()
	key := metricKey{method, route, strconv.Itoa(writer.status)}
	m.mu.Lock()
	v := m.values[key]
	v.count++
	v.duration += duration
	for i, b := range bounds {
		if duration <= b {
			v.buckets[i]++
		}
	}
	m.values[key] = v
	m.mu.Unlock()
}
func labels(k metricKey) string {
	return fmt.Sprintf("method=%q,route=%q,status=%q", k.method, k.route, k.status)
}
func (m *metrics) serve(w http.ResponseWriter, r *http.Request, db *sql.DB) {
	var out strings.Builder
	out.WriteString("# TYPE helmsman_http_requests_total counter\n# TYPE helmsman_http_request_duration_seconds histogram\n")
	m.mu.Lock()
	keys := []metricKey{}
	for k := range m.values {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return labels(keys[i]) < labels(keys[j]) })
	for _, k := range keys {
		v := m.values[k]
		l := labels(k)
		fmt.Fprintf(&out, "helmsman_http_requests_total{%s} %d\n", l, v.count)
		for i, b := range bounds {
			fmt.Fprintf(&out, "helmsman_http_request_duration_seconds_bucket{%s,le=%q} %d\n", l, strconv.FormatFloat(b, 'g', -1, 64), v.buckets[i])
		}
		fmt.Fprintf(&out, "helmsman_http_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\nhelmsman_http_request_duration_seconds_sum{%s} %g\nhelmsman_http_request_duration_seconds_count{%s} %d\n", l, v.count, l, v.duration, l, v.count)
	}
	m.mu.Unlock()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	fmt.Fprintf(&out, "# TYPE helmsman_http_inflight gauge\nhelmsman_http_inflight %d\n# TYPE helmsman_go_goroutines gauge\nhelmsman_go_goroutines %d\n# TYPE helmsman_go_heap_bytes gauge\nhelmsman_go_heap_bytes %d\n", m.active.Load(), runtime.NumGoroutine(), mem.HeapAlloc)
	if db != nil {
		stats := db.Stats()
		fmt.Fprintf(&out, "# TYPE helmsman_db_connections gauge\nhelmsman_db_connections{state=\"open\"} %d\nhelmsman_db_connections{state=\"in_use\"} %d\nhelmsman_db_connections{state=\"idle\"} %d\n", stats.OpenConnections, stats.InUse, stats.Idle)
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		rows, e := db.QueryContext(ctx, "SELECT mode,status,count(*) FROM jobs GROUP BY mode,status")
		if e == nil {
			defer cleanup.Close(rows)
			out.WriteString("# TYPE helmsman_jobs gauge\n")
			for rows.Next() {
				var mode, status string
				var count int64
				if rows.Scan(&mode, &status, &count) == nil {
					switch status {
					case "queued", "running", "succeeded", "failed", "cancelled", "interrupted":
					default:
						continue
					}
					if mode == "simulation" || mode == "execution" {
						fmt.Fprintf(&out, "helmsman_jobs{mode=%q,status=%q} %d\n", mode, status, count)
					}
				}
			}
		}
		var locks int
		if db.QueryRowContext(ctx, "SELECT count(*) FROM execution_host_locks").Scan(&locks) == nil {
			fmt.Fprintf(&out, "# TYPE helmsman_reserved_hosts gauge\nhelmsman_reserved_hosts %d\n", locks)
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(out.String()))
}
