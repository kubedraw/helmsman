package sso

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestDiscoveryFailuresDoNotReachStartupLogsWithProviderData(t *testing.T) {
	const sensitive = "provider-sensitive-fixture"
	for _, variant := range []string{"error body", "issuer mismatch", "invalid JSON", "redirect destination"} {
		t.Run(variant, func(t *testing.T) {
			var issuer string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch variant {
				case "error body":
					http.Error(w, sensitive, http.StatusServiceUnavailable)
				case "issuer mismatch":
					w.Header().Set("Content-Type", "application/json")
					if err := json.NewEncoder(w).Encode(map[string]string{"issuer": "https://" + sensitive + ".example.test"}); err != nil {
						t.Error(err)
					}
				case "invalid JSON":
					_, _ = w.Write([]byte("{" + sensitive))
				case "redirect destination":
					http.Redirect(w, r, issuer+"/redirect?credential="+sensitive, http.StatusFound)
				}
			}))
			defer server.Close()
			issuer = server.URL
			cfg := &config.Config{Env: "development", BrowserOrigin: "http://localhost:3000", OIDCIssuer: issuer,
				OIDCClientID: "fixture", OIDCCallbackURL: "http://localhost:3000/api/v1/auth/oidc/callback",
				OIDCFrontendURL: "http://localhost:3000", OIDCAllowLoopbackHTTP: true}
			handler, err := New(context.Background(), nil, cfg)
			if handler != nil || err == nil {
				t.Fatal("invalid discovery unexpectedly accepted")
			}
			// Use the same zap.Error path as auth startup, including JSON serialization.
			var logged strings.Builder
			logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&logged), zap.ErrorLevel))
			logger.Error("OIDC configuration failed", zap.Error(err))
			output := logged.String()
			if strings.Contains(output, sensitive) || strings.Contains(output, issuer) || strings.Contains(output, "credential=") {
				t.Fatal("provider response or redirect URL leaked into startup logging")
			}
			if !strings.Contains(output, "OIDC discovery failed") {
				t.Fatal("safe failure stage missing")
			}
		})
	}
}
