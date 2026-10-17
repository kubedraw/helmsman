package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestHTTPLogsCorrelateRequestsWithoutCredentials(t *testing.T) {
	core, entries := observer.New(zap.InfoLevel)
	endpoint := RequestIDMiddleware()(LoggerMiddleware(zap.New(core))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })))
	request := httptest.NewRequest("POST", "/api/v1/auth/oidc/callback?code=private-oidc-code", strings.NewReader("private-request-body"))
	request.Header.Set("Authorization", "Bearer private-api-token")
	request.Header.Set("Cookie", "session=private-cookie")
	response := httptest.NewRecorder()
	endpoint.ServeHTTP(response, request)
	logs := entries.All()
	if len(logs) != 2 {
		t.Fatalf("got %d logs", len(logs))
	}
	for _, entry := range logs {
		fields := entry.ContextMap()
		if fields["request_id"] != response.Header().Get("X-Request-ID") || fields["path"] != "/api/v1/auth/oidc/callback" {
			t.Fatal("request correlation lost")
		}
		for _, value := range fields {
			if text, ok := value.(string); ok && strings.Contains(text, "private-") {
				t.Fatal("credentials appeared in HTTP logs")
			}
		}
	}
}
