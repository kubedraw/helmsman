// Package authtest provides signed credential resolver fixtures for routing tests.
package authtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/auth"
)

// SessionResolver supplies live signed verdicts for focused routing tests.
// Account revocation is tested separately against the real resolver and PostgreSQL.
func SessionResolver(t testing.TB, secret, issuer, audience string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SessionVerdict(t, w, r, secret, issuer, audience)
	}))
	t.Cleanup(server.Close)
	t.Setenv("AUTH_INTERNAL_URL", server.URL)
}

func SessionVerdict(t testing.TB, w http.ResponseWriter, r *http.Request, secret, issuer, audience string) {
	t.Helper()
	var request struct {
		Token string `json:"token"`
	}
	parts := strings.Fields(r.Header.Get("Authorization"))
	if r.Method != "POST" || r.URL.Path != "/internal/sessions/verify" ||
		json.NewDecoder(r.Body).Decode(&request) != nil || len(parts) != 2 ||
		auth.VerifyCredentialProof(request.Token, parts[1], secret, auth.SessionResolverAudience) != nil {
		t.Error("invalid session verification request")
		w.WriteHeader(401)
		return
	}
	claims, err := auth.ParseToken(request.Token, secret, issuer, audience)
	if err != nil || claims.APITokenID != "" {
		w.WriteHeader(401)
		return
	}
	proof, err := auth.CredentialProof(parts[1], secret, auth.SessionResultAudience)
	if err != nil {
		t.Error(err)
		w.WriteHeader(500)
		return
	}
	if err = json.NewEncoder(w).Encode(map[string]string{"proof": proof}); err != nil {
		t.Error(err)
	}
}
