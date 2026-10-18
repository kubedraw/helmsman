package httpx

import (
	"context"
	"database/sql"
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	"net/http"
	"sync/atomic"
	"time"
)

type Lifecycle struct {
	Tracing  *telemetry.Tracing
	DB       *sql.DB
	Check    func(context.Context) error
	draining atomic.Bool
	metrics  *metrics
}

func NewLifecycle(db *sql.DB) *Lifecycle { return &Lifecycle{DB: db, metrics: newMetrics()} }
func (l *Lifecycle) Drain()              { l.draining.Store(true) }
func (l *Lifecycle) Handler(next http.Handler) http.Handler {
	next = l.Tracing.Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" && r.Method == "GET" {
			l.metrics.serve(w, r, l.DB)
			return
		}
		if r.URL.Path == "/ready" && r.Method == "GET" {
			if l.draining.Load() {
				WriteError(w, 503, "service is shutting down")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if l.DB != nil {
				if e := l.DB.PingContext(ctx); e != nil {
					WriteError(w, 503, "database unavailable")
					return
				}
				if e := migrations.Ready(ctx, l.DB); e != nil {
					WriteError(w, 503, "database schema unavailable")
					return
				}
			}
			if l.Check != nil {
				if e := l.Check(ctx); e != nil {
					WriteError(w, 503, "service dependency unavailable")
					return
				}
			}
			WriteJSON(w, 200, map[string]string{"status": "ready"})
			return
		}
		if l.draining.Load() && r.URL.Path != "/health" {
			WriteError(w, 503, "service is shutting down")
			return
		}
		l.metrics.observe(next, w, r)
	})
}
func Serve(ctx context.Context, server *http.Server, lifecycle *Lifecycle) error {
	done := make(chan struct{})
	shutdownDone := make(chan struct{})
	defer close(done)
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			lifecycle.Drain()
			end, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if e := server.Shutdown(end); e != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	e := server.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		if ctx.Err() != nil {
			<-shutdownDone
		}
		return nil
	}
	return e
}
func ConfigureDatabase(db *sql.DB) {
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(10 * time.Minute)
	db.SetConnMaxIdleTime(time.Minute)
}
