package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/envconfig"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
)

const SessionResolverAudience = "helmsman-session-resolver"
const SessionResultAudience = "helmsman-session-result"

var ErrSessionRevoked = errors.New("session is no longer valid")

// VerifySession checks live account state on every request. A signed, token-bound
// verdict prevents a forged HTTP 200 or a verdict for another JWT granting access.
func VerifySession(ctx context.Context, raw, secret string) error {
	var settings struct {
		URL string `env:"AUTH_INTERNAL_URL" env-default:"http://helmsman-auth:8081"`
	}
	if err := envconfig.Read(&settings); err != nil {
		return ErrResolverUnavailable
	}
	proof, err := CredentialProof(raw, secret, SessionResolverAudience)
	if err != nil {
		return ErrResolverUnavailable
	}
	body, err := json.Marshal(map[string]string{"token": raw})
	if err != nil {
		return ErrResolverUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(settings.URL, "/")+"/internal/sessions/verify", bytes.NewReader(body))
	if err != nil {
		return ErrResolverUnavailable
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+proof)
	telemetry.Inject(request)
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return ErrResolverUnavailable
	}
	defer cleanup.Close(response.Body)
	if response.StatusCode == http.StatusUnauthorized {
		return ErrSessionRevoked
	}
	if response.StatusCode != http.StatusOK {
		return ErrResolverUnavailable
	}
	var result struct {
		Proof string `json:"proof"`
	}
	encoded, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || len(encoded) > 4096 {
		return ErrResolverUnavailable
	}
	if err = json.Unmarshal(encoded, &result); err != nil {
		return ErrResolverUnavailable
	}
	if len(result.Proof) > 4096 || VerifyCredentialProof(proof, result.Proof, secret, SessionResultAudience) != nil {
		return ErrResolverUnavailable
	}
	return nil
}
