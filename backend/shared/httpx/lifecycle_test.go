package httpx

import (
	"context"
	"errors"
	"fmt"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadinessUsesDependenciesAndDrainRejectsNewWork(t *testing.T) {
	life := NewLifecycle(nil)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(202) })
	h := life.Handler(next)
	life.Check = func(context.Context) error { return errors.New("worker lost") }
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/ready", nil))
	if w.Code != 503 || called {
		t.Fatal("failed dependency is ready")
	}
	life.Check = nil
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/ready", nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	life.Drain()
	for _, path := range []string{"/ready", "/api/v1/jobs"} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 503 {
			t.Fatal(path, w.Code)
		}
	}
}
func TestMetricsKeepRoutesBoundedAndPreserveSSEFlush(t *testing.T) {
	life := NewLifecycle(nil)
	router := NewRouter()
	router.HandleFunc("GET /api/v1/jobs/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprint(w, "data: event\n\n"); err != nil {
			t.Error(err)
		}
		if e := http.NewResponseController(w).Flush(); e != nil {
			t.Error(e)
		}
	})
	h := life.Handler(router)
	for i := 0; i < 100; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/api/v1/jobs/id-%d/events", i), nil))
		if !w.Flushed {
			t.Fatal("SSE lost flushing")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	raw := w.Body.String()
	if strings.Count(raw, "helmsman_http_requests_total{") != 1 || !strings.Contains(raw, `route="GET /api/v1/jobs/{id}/events"`) || strings.Contains(raw, "id-") {
		t.Fatal("unbounded route labels", raw)
	}
	if !strings.Contains(raw, `le="+Inf"} 100`) {
		t.Fatal("histogram missed requests", raw)
	}
}
func TestReadinessChecksActualDatabaseSchema(t *testing.T) {
	db := testutil.Database(t)
	life := NewLifecycle(db)
	h := life.Handler(http.NotFoundHandler())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/ready", nil))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, e := db.Exec("DELETE FROM helmsman_schema_migrations WHERE version=9"); e != nil {
		t.Fatal(e)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/ready", nil))
	if w.Code != 503 {
		t.Fatal("missing migration is ready", w.Code)
	}
}
