package main

import (
	"context"
	"encoding/json"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExecutionRequiresConfigurationCurrentProjectPermissionAndCLIScope(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	db := testutil.Database(t)
	owner, project := uuid.NewString(), uuid.NewString()
	secret := "test-only-secret-012345678901234567890123456789"
	if _, e := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'execution@example.test','hash','editor')", owner); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("INSERT INTO projects(id,name,user_id,topology) VALUES($1,'execute',$2,'{\"nodes\":[],\"edges\":[]}')", project, owner); e != nil {
		t.Fatal(e)
	}
	cfg := &config.Config{JWTSecret: secret, JWTIssuer: "auth", JWTAudience: "helmsman"}
	store := &jobs.Store{DB: db}
	call := func(endpoint http.Handler, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/jobs", strings.NewReader(`{"project_id":"`+project+`","graph_revision":1,"mode":"execution"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, req)
		return w
	}
	token, e := auth.IssueToken(secret, "auth", "helmsman", owner, "execution@example.test", "editor", time.Hour, 1)
	if e != nil {
		t.Fatal(e)
	}
	if w := call(newRouter(cfg, store), token); w.Code != 400 {
		t.Fatal("execution enabled by default", w.Code)
	}
	cfg.ExecutionEnabled = true
	foreign, _ := auth.IssueToken(secret, "auth", "helmsman", uuid.NewString(), "foreign@example.test", "admin", time.Hour, 1)
	if w := call(newRouter(cfg, store), foreign); w.Code != 404 {
		t.Fatal("foreign project accepted", w.Code)
	}
	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/sessions/verify" {
			authtest.SessionVerdict(t, w, r, secret, "auth", "helmsman")
			return
		}
		now := time.Now()
		claims := auth.Claims{UserID: owner, Email: "execution@example.test", Role: "editor", APITokenID: uuid.NewString(), Scopes: []string{"jobs:write"}, RegisteredClaims: jwt.RegisteredClaims{Issuer: "auth", Subject: owner, Audience: jwt.ClaimStrings{"helmsman"}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}}
		proof, e := auth.IssueAPIProof(claims, secret)
		if e != nil {
			t.Error(e)
		}
		if err := json.NewEncoder(w).Encode(map[string]string{"proof": proof}); err != nil {
			t.Error(err)
		}
	}))
	defer resolver.Close()
	t.Setenv("AUTH_INTERNAL_URL", resolver.URL)
	opaque := "hm_" + uuid.NewString() + "_" + strings.Repeat("a", 43)
	if w := call(newRouter(cfg, store), opaque); w.Code != 403 {
		t.Fatal("CLI without execution:run accepted", w.Code, w.Body.String())
	}
	if w := call(newRouter(cfg, store), token); w.Code != 202 {
		t.Fatal("owner execution rejected", w.Code, w.Body.String())
	}
	claims, e := store.Claim(context.Background(), "planning")
	if e != nil || claims == nil || claims.Job.Mode != "execution" {
		t.Fatal(claims, e)
	}
}
