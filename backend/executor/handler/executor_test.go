package handler

import (
	"context"
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
)

const testSecret = "test-only-secret-012345678901234567890123456789"
const validApply = `{"host":"127.0.0.1","port":22,"user":"operator","key":"private-key-placeholder","command":"true"}`

func TestDirectExecutorAccessAndValidation(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	calls := 0
	h := NewExecutorHandler(nil)
	h.execute = func(ctx context.Context, req ApplyRequest) (string, string, error) {
		calls++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 90*time.Second {
			t.Error("execution deadline missing")
		}
		return "ok", "", nil
	}
	cfg := &config.Config{AllowLegacyApply: true, JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman"}
	endpoint := h.Routes(cfg)
	for _, tc := range []struct {
		role, body string
		status     int
	}{
		{"", validApply, 401}, {"viewer", validApply, 403}, {"editor", validApply, 200}, {"admin", validApply, 200},
		{"editor", `{"host":"bad/host","user":"root","key":"x","command":"true"}`, 400},
		{"editor", `{"host":"host","port":-1,"user":"root","key":"x","command":"true"}`, 400},
		{"editor", `{"host":"host","port":65536,"user":"root","key":"x","command":"true"}`, 400},
		{"editor", `{"host":"host","user":"root","key":"x","command":"true","known_hosts":"attacker"}`, 400},
	} {
		t.Run(tc.role+tc.body, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/v1/apply", strings.NewReader(tc.body))
			if tc.role != "" {
				token, err := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "u@example.com", tc.role, time.Hour, 1)
				if err != nil {
					t.Fatal(err)
				}
				r.Header.Set("Authorization", "Bearer "+token)
			}
			before := calls
			w := httptest.NewRecorder()
			endpoint.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.status, w.Body.String())
			}
			if tc.status != 200 && calls != before {
				t.Fatal("rejected request executed")
			}
		})
	}
	for i := 0; i < cap(h.slots); i++ {
		h.slots <- struct{}{}
	}
	w := httptest.NewRecorder()
	h.Apply(w, httptest.NewRequest("POST", "/api/v1/apply", strings.NewReader(validApply)))
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal("execution concurrency not limited")
	}
	for len(h.slots) > 0 {
		<-h.slots
	}
	h.execute = func(context.Context, ApplyRequest) (string, string, error) {
		return "private stdout secret", "private stderr secret", errors.New("private key secret in raw error")
	}
	w = httptest.NewRecorder()
	h.Apply(w, httptest.NewRequest("POST", "/api/v1/apply", strings.NewReader(validApply)))
	if w.Code != 502 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("SSH details leaked")
	}
	if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}

func TestHostValidation(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1", "host.example", "host-name", "host.example."} {
		if !validHost(host) {
			t.Fatalf("valid host rejected: %s", host)
		}
	}
	for _, host := range []string{"", "-host", "host-", "host/path", "host:22", "user@host", "host name", "a..b", "[::1]", "a\nhost"} {
		if validHost(host) {
			t.Fatalf("invalid host accepted: %q", host)
		}
	}
}
