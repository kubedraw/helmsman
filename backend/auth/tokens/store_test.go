package tokens_test

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/auth/tokens"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCredentialStorageScopesRevocationAndJobs(t *testing.T) {
	db := testutil.Database(t)
	s := &tokens.Store{DB: db}
	ctx := context.Background()
	user, foreign, project := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, u := range []string{user, foreign} {
		if _, e := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,'hash','editor')", u, u+"@example.test"); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := db.Exec("INSERT INTO projects(id,user_id,name,topology) VALUES($1,$2,'test','{}')", project, user); e != nil {
		t.Fatal(e)
	}
	m, raw, e := s.Create(ctx, user, "test", []string{"projects:read", "jobs:write", "jobs:read"}, time.Now().Add(time.Hour))
	if e != nil {
		t.Fatal(e)
	}
	var hash string
	if e = db.QueryRow("SELECT token_hash FROM api_tokens WHERE id=$1", m.ID).Scan(&hash); e != nil || strings.Contains(hash, raw) || hash != auth.TokenHash(raw) {
		t.Fatal("plaintext credential persisted", e)
	}
	if _, e = s.Resolve(ctx, raw+"x", "issuer", "aud"); e == nil {
		t.Fatal("invalid secret accepted")
	}
	secret := strings.Repeat("s", 40)

	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Token string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if auth.VerifyServiceProof(body.Token, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), secret) != nil {
			http.Error(w, "proof", http.StatusUnauthorized)
			return
		}
		c, e := s.Resolve(r.Context(), body.Token, "issuer", "aud")
		if e != nil {
			http.Error(w, "revoked", http.StatusUnauthorized)
			return
		}
		responseProof, _ := auth.IssueAPIProof(*c, secret)
		if err := json.NewEncoder(w).Encode(map[string]string{"proof": responseProof}); err != nil {
			t.Error(err)
		}
	}))
	defer resolver.Close()
	t.Setenv("AUTH_INTERNAL_URL", resolver.URL)
	claims, resolveErr := s.Resolve(ctx, raw, "issuer", "aud")
	if resolveErr != nil {
		t.Fatalf("store resolve: %v", resolveErr)
	}
	proof, proofErr := auth.IssueAPIProof(*claims, secret)
	if proofErr != nil {
		t.Fatalf("proof issue: %v", proofErr)
	}
	if _, proofErr = auth.ParseToken(proof, secret, "issuer", "aud"); proofErr != nil {
		t.Fatalf("proof parse: %v", proofErr)
	}
	if _, resolveErr = auth.ResolveAPI(ctx, raw, secret, "issuer", "aud"); resolveErr != nil {
		t.Fatalf("remote resolve: %v", resolveErr)
	}
	jstore := &jobs.Store{DB: db}
	var jobID string
	endpoint := middleware.AuthMiddleware(secret, "issuer", "aud")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			j, e := jstore.Create(r.Context(), user, project, 1, "simulation", 60)
			if e != nil {
				t.Error(e)
				w.WriteHeader(500)
				return
			}
			jobID = j.ID
		}
		w.WriteHeader(204)
	}))
	request := func(method, path, credential string) int {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+credential)
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		return w.Code
	}
	if code := request("GET", "/api/v1/projects", raw); code != 204 {
		t.Fatal(code)
	}
	if code := request("DELETE", "/api/v1/projects/"+project, raw); code != 403 {
		t.Fatal("scope bypass", code)
	}
	if code := request("GET", "/api/v1/auth/tokens", raw); code != 403 {
		t.Fatal("API token managed sessions", code)
	}
	if code := request("GET", "/api/v1/projects", proof); code != 401 {
		t.Fatal("internal proof reused as session", code)
	}
	if code := request("POST", "/api/v1/jobs", raw); code != 204 || jobID == "" {
		t.Fatal("job create", code)
	}
	var origin string
	if e = db.QueryRow("SELECT api_token_id FROM jobs WHERE id=$1", jobID).Scan(&origin); e != nil || origin != m.ID {
		t.Fatal("credential not captured", e)
	}
	if e = s.Revoke(ctx, foreign, m.ID); e != tokens.ErrNotFound {
		t.Fatal("foreign revoke", e)
	}
	if e = s.Revoke(ctx, user, m.ID); e != nil {
		t.Fatal(e)
	}
	if code := request("GET", "/api/v1/projects", raw); code != 401 {
		t.Fatal("revoked credential accepted", code)
	}
	j, e := jstore.Get(ctx, jobID, user)
	if e != nil || j.Status != "cancelled" || j.ResultCode != "credential_revoked" {
		t.Fatal("job not cancelled", j, e)
	}
	list, e := s.List(ctx, user)
	if e != nil || len(list) != 1 || list[0].RevokedAt == nil {
		t.Fatal(list, e)
	}
	if _, _, e = s.Create(ctx, user, "bad", []string{"admin"}, time.Now().Add(time.Hour)); e != tokens.ErrInvalid {
		t.Fatal(e)
	}
	if _, _, e = s.Create(ctx, user, "bad", []string{"projects:read"}, time.Now().Add(91*24*time.Hour)); e != tokens.ErrInvalid {
		t.Fatal(e)
	}
	m2, _, e := s.Create(ctx, user, "expires", []string{"projects:read"}, time.Now().Add(time.Hour))
	if e != nil {
		t.Fatal(e)
	}
	raw2 := "hm_" + m2.ID + "_" + strings.Repeat("_", 43)
	if _, e = db.Exec("UPDATE api_tokens SET token_hash=$2 WHERE id=$1", m2.ID, auth.TokenHash(raw2)); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Resolve(ctx, raw2, "issuer", "aud"); e != nil {
		t.Fatal("valid base64url underscore secret rejected", e)
	}
	if _, e = db.Exec("UPDATE api_tokens SET expires_at=now()-interval '1 second' WHERE id=$1", m2.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Resolve(ctx, raw2, "issuer", "aud"); e != tokens.ErrNotFound {
		t.Fatal("expired accepted", e)
	}
}
