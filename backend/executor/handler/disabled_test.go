package handler

import (
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLegacyApplyIsDisabledByDefault(t *testing.T) {
	cfg := &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman"}
	h := NewExecutorHandler(nil)
	token, e := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "operator@example.test", "admin", time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	req := httptest.NewRequest("POST", "/api/v1/apply", strings.NewReader(validApply))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.Routes(cfg).ServeHTTP(w, req)
	if w.Code != 410 {
		t.Fatal("raw-command apply is enabled", w.Code, w.Body.String())
	}
}
