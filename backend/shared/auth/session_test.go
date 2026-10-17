package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSessionVerificationRequiresFreshSignedBoundVerdict(t *testing.T) {
	raw, err := IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "user@example.test", "editor", time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	var previous string
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{"valid", 200, nil}, {"replay", 200, ErrResolverUnavailable}, {"different_token", 200, ErrResolverUnavailable},
		{"request_as_verdict", 200, ErrResolverUnavailable}, {"wrong_signature", 200, ErrResolverUnavailable},
		{"oversized", 200, ErrResolverUnavailable}, {"trailing_json", 200, ErrResolverUnavailable},
		{"malformed", 200, ErrResolverUnavailable}, {"revoked", 401, ErrSessionRevoked},
		{"db_failure", 503, ErrResolverUnavailable}, {"throttled", 429, ErrResolverUnavailable},
		{"redirect", 302, ErrResolverUnavailable}, {"unexpected", 204, ErrResolverUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Token string }
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Token != raw {
					t.Error("credential changed")
				}
				request := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				if VerifyCredentialProof(raw, request, testSecret, SessionResolverAudience) != nil {
					t.Error("invalid service proof")
				}
				proof, proofErr := CredentialProof(request, testSecret, SessionResultAudience)
				if proofErr != nil {
					t.Error(proofErr)
				}
				switch tc.name {
				case "valid":
					previous = proof
				case "replay":
					proof = previous
				case "different_token":
					proof, _ = CredentialProof("another request", testSecret, SessionResultAudience)
				case "request_as_verdict":
					proof = request
				case "wrong_signature":
					proof, _ = CredentialProof(request, strings.Repeat("x", 48), SessionResultAudience)
				case "oversized":
					proof = strings.Repeat("x", 8192)
				case "malformed":
					_, _ = w.Write([]byte("{"))
					return
				}
				w.Header().Set("Location", "/do-not-follow")
				w.WriteHeader(tc.status)
				if tc.status == http.StatusNoContent {
					return
				}
				if encodeErr := json.NewEncoder(w).Encode(map[string]string{"proof": proof}); encodeErr != nil {
					t.Error(encodeErr)
				}
				if tc.name == "trailing_json" {
					_, _ = w.Write([]byte("{}"))
				}
			}))
			defer server.Close()
			t.Setenv("AUTH_INTERNAL_URL", server.URL)
			if err := VerifySession(context.Background(), raw, testSecret); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

func TestSessionVerificationHonorsCancellationAndUnavailableServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("cancelled request sent") }))
	t.Setenv("AUTH_INTERNAL_URL", server.URL)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(VerifySession(ctx, "token", testSecret), ErrResolverUnavailable) {
		t.Fatal("cancelled verification succeeded")
	}
	server.Close()
	if !errors.Is(VerifySession(context.Background(), "token", testSecret), ErrResolverUnavailable) {
		t.Fatal("unavailable resolver allowed access")
	}
}
