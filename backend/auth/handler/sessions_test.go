package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/auth/repository"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"golang.org/x/crypto/bcrypt"
)

func TestLiveSessionsRevokeOnAccountChangesAndDoNotResurrect(t *testing.T) {
	db := testutil.Database(t)
	cfg := &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman", JWTExpiry: time.Hour}
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password-only"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.NewString()
	if _, err = db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'session@example.test',$2,'editor')", user, string(hash)); err != nil {
		t.Fatal(err)
	}
	handler := NewAuthHandler(repository.NewUserRepository(db), cfg)
	server := httptest.NewServer(handler.Routes(&teams.Store{DB: db}))
	defer server.Close()
	t.Setenv("AUTH_INTERNAL_URL", server.URL)
	login := func(email string) string {
		t.Helper()
		w := httptest.NewRecorder()
		handler.Login(w, httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"`+email+`","password":"test-password-only"}`)))
		var result LoginResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("login failed: %d %s", w.Code, w.Body.String())
		}
		claims, err := auth.ParseToken(result.Token, testSecret, "auth", "helmsman")
		if err != nil || claims.SessionVersion < 1 {
			t.Fatalf("missing account version: %v", err)
		}
		return result.Token
	}
	protected := middleware.AuthMiddleware(testSecret, "auth", "helmsman")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	check := func(raw string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/catalog", nil)
		r.Header.Set("Authorization", "Bearer "+raw)
		w := httptest.NewRecorder()
		protected.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body.String())
		}
	}
	update := func(statement string, args ...any) {
		t.Helper()
		if _, err := db.Exec(statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	old := login("session@example.test")
	check(old, 204)
	update("UPDATE users SET updated_at=now(),role=role WHERE id=$1", user)
	check(old, 204)
	update("UPDATE users SET role='viewer' WHERE id=$1", user)
	check(old, 401)
	update("UPDATE users SET role='editor' WHERE id=$1", user)
	check(old, 401)
	current := login("session@example.test")
	check(current, 204)
	// The same password with a new hash still invalidates previous sessions.
	hash, err = bcrypt.GenerateFromPassword([]byte("test-password-only"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	update("UPDATE users SET password=$2 WHERE id=$1", user, string(hash))
	check(current, 401)
	current = login("session@example.test")
	update("UPDATE users SET email='renamed@example.test' WHERE id=$1", user)
	check(current, 401)
	current = login("renamed@example.test")
	check(current, 204)
	update("UPDATE users SET session_version=session_version+1 WHERE id=$1", user)
	check(current, 401)
	current = login("renamed@example.test")
	check(current, 204)
	if _, err = db.Exec("UPDATE users SET session_version=session_version-1 WHERE id=$1", user); err == nil {
		t.Fatal("session version decreased")
	}
	check(current, 204)
	// The actual auth routes also protect token and team management.
	r := httptest.NewRequest("GET", "/api/v1/auth/tokens", nil)
	r.Header.Set("Authorization", "Bearer "+current)
	w := httptest.NewRecorder()
	handler.Routes(&teams.Store{DB: db}).ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("current session rejected by auth: %d", w.Code)
	}
	update("DELETE FROM users WHERE id=$1", user)
	check(current, 401)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	check(current, 503)
}

func TestInternalSessionVerificationRequiresServiceProofAndRejectsAPICredentials(t *testing.T) {
	cfg := &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman"}
	h := &SessionHandler{Config: cfg} // A nil DB proves invalid credentials never reach storage.
	raw, err := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "user@example.test", "editor", time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	serviceProof, err := auth.CredentialProof(raw, testSecret, auth.SessionResolverAudience)
	if err != nil {
		t.Fatal(err)
	}
	wrongPurpose, err := auth.ServiceProof(raw, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := auth.ParseToken(raw, testSecret, "auth", "helmsman")
	if err != nil {
		t.Fatal(err)
	}
	claims.APITokenID = uuid.NewString()
	claims.Scopes = []string{"catalog:read"}
	apiProof, err := auth.IssueAPIProof(*claims, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, token, proof string
		want               int
	}{
		{"no_service_proof", raw, "", 401}, {"user_token_as_proof", raw, raw, 401},
		{"wrong_purpose", raw, wrongPurpose, 401}, {"wrong_token", "different", serviceProof, 401},
		{"api_credential", apiProof, "sign", 401}, {"oversized", strings.Repeat("x", 8192), serviceProof, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proof := tc.proof
			if proof == "sign" {
				proof, err = auth.CredentialProof(tc.token, testSecret, auth.SessionResolverAudience)
				if err != nil {
					t.Fatal(err)
				}
			}
			encoded, err := json.Marshal(map[string]string{"token": tc.token})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", "/internal/sessions/verify", strings.NewReader(string(encoded)))
			r.Header.Set("Authorization", "Bearer "+proof)
			w := httptest.NewRecorder()
			h.Verify(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d", w.Code, tc.want)
			}
			if strings.Contains(w.Body.String(), tc.token) {
				t.Fatal("credential leaked")
			}
		})
	}
}
