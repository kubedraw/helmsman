package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStoredPackageHTTPContractAccessAndScopes(t *testing.T) {
	db := testutil.Database(t)
	owner, foreign, project := uuid.NewString(), uuid.NewString(), uuid.NewString()
	secret := "test-only-secret-012345678901234567890123456789"
	authtest.SessionResolver(t, secret, "auth", "helmsman")
	for i, user := range []string{owner, foreign} {
		if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,'hash','editor')", user, []string{"owner@http.bundle", "other@http.bundle"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	graph, err := os.ReadFile("../shared/topology/testdata/single.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO projects(id,user_id,name,topology) VALUES($1,$2,'HTTP',$3)", project, owner, graph); err != nil {
		t.Fatal(err)
	}
	endpoint := newRouter(&config.Config{JWTSecret: secret, JWTIssuer: "auth", JWTAudience: "helmsman"}, &jobs.Store{DB: db})
	token, err := auth.IssueToken(secret, "auth", "helmsman", owner, "owner@http.bundle", "editor", time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body, credential string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if credential != "" {
			r.Header.Set("Authorization", "Bearer "+credential)
		}
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		return w
	}
	base := "/api/v1/projects/" + project + "/bundles"
	for _, body := range []string{"{}", "{\"revision\":0}", "{\"revision\":null}", "{\"revision\":1,\"topology\":{}}"} {
		if w := call("POST", base, body, token); w.Code != 400 {
			t.Fatal("invalid creation accepted", w.Code, w.Body.String())
		}
	}
	if w := call("POST", base, "{\"revision\":1}", ""); w.Code != 401 {
		t.Fatal("unauthenticated create accepted")
	}
	w := call("POST", base, "{\"revision\":1}", token)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if err = api.ValidateJSON("ProjectBundle", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	var meta api.ProjectBundle
	if err = json.Unmarshal(w.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/project-bundles/" + meta.ID
	w = call("GET", path+"/download", "", token)
	if w.Code != 200 || w.Header().Get("X-Artifact-SHA256") != meta.Sha256 || w.Header().Get("X-Project-ID") != project || w.Header().Get("X-Project-Revision") != "1" || w.Header().Get("Cache-Control") != "private, no-store" || fmt.Sprintf("%x", sha256.Sum256(w.Body.Bytes())) != meta.Sha256 {
		t.Fatal("download contract lost", w.Code)
	}
	other, _ := auth.IssueToken(secret, "auth", "helmsman", foreign, "other@http.bundle", "admin", time.Hour, 1)
	for _, p := range []string{base, path, path + "/download"} {
		if w := call("GET", p, "", other); w.Code != 404 {
			t.Fatal("foreign read accepted", w.Code)
		}
	}
	// Exercise the real opaque-token middleware, not just the path-to-scope mapping.
	var scopes atomic.Value
	scopes.Store([]string{"projects:write"})
	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		proof, err := auth.IssueAPIProof(auth.Claims{UserID: owner, Email: "owner@http.bundle", Role: "editor", APITokenID: uuid.NewString(), Scopes: scopes.Load().([]string), RegisteredClaims: jwt.RegisteredClaims{Issuer: "auth", Subject: owner, Audience: jwt.ClaimStrings{"helmsman"}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}}, secret)
		if err != nil {
			t.Error(err)
		}
		if err = json.NewEncoder(w).Encode(map[string]string{"proof": proof}); err != nil {
			t.Error(err)
		}
	}))
	defer resolver.Close()
	t.Setenv("AUTH_INTERNAL_URL", resolver.URL)
	opaque := "hm_" + uuid.NewString() + "_" + strings.Repeat("a", 43)
	if w := call("POST", base, "{\"revision\":1}", opaque); w.Code != 403 {
		t.Fatal("missing generation scope allowed", w.Code, w.Body.String())
	}
	scopes.Store([]string{"generation:write"})
	if w := call("POST", base, "{\"revision\":1}", opaque); w.Code != 403 {
		t.Fatal("missing project write scope allowed", w.Code)
	}
	scopes.Store([]string{"projects:write", "generation:write"})
	if w := call("POST", base, "{\"revision\":1}", opaque); w.Code != 201 {
		t.Fatal("complete CLI scopes rejected", w.Code, w.Body.String())
	}
	scopes.Store([]string{"projects:read"})
	if w := call("GET", path+"/download", "", opaque); w.Code != 403 {
		t.Fatal("missing artifact scope allowed", w.Code)
	}
	scopes.Store([]string{"artifacts:read"})
	if w := call("GET", path+"/download", "", opaque); w.Code != 200 {
		t.Fatal("artifact scope rejected", w.Code)
	}
	scopes.Store([]string{"projects:write"})
	if w := call("DELETE", path, "", opaque); w.Code != 204 {
		t.Fatal("delete rejected", w.Code)
	}
}
