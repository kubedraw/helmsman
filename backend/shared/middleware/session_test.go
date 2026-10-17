package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
)

func TestRevokedAndUnavailableSessionsNeverReachHandlers(t *testing.T) {
	raw, err := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "user@example.test", "admin", time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{401, 503, 200} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				if status == 200 {
					_, _ = w.Write([]byte(`{"proof":"forged"}`))
				}
			}))
			defer server.Close()
			t.Setenv("AUTH_INTERNAL_URL", server.URL)
			endpoint := AuthMiddleware(testSecret, "auth", "helmsman")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid session reached handler") }))
			r := httptest.NewRequest("GET", "/api/v1/catalog", nil)
			r.Header.Set("Authorization", "Bearer "+raw)
			w := httptest.NewRecorder()
			endpoint.ServeHTTP(w, r)
			want := 503
			if status == 401 {
				want = 401
			}
			if w.Code != want {
				t.Fatalf("got %d want %d", w.Code, want)
			}
		})
	}
}
