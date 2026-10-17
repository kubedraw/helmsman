package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

type contextKey string

const UserIDKey contextKey = "user_id"
const roleKey contextKey = "role"
const expiryKey contextKey = "expiry"
const apiIDKey contextKey = "api_token_id"
const scopesKey contextKey = "scopes"

func AuthMiddleware(secret, issuer, audience string, origins ...string) func(http.Handler) http.Handler {
	origin := ""
	if len(origins) > 0 {
		origin = origins[0]
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookieAuth := r.Header.Get("Authorization") == ""
			parts := strings.Fields(r.Header.Get("Authorization"))
			if cookieAuth {
				raw, e := auth.BrowserCookie(r, origin)
				if e == nil {
					parts = []string{"Bearer", raw}
				}
			}
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				w.Header().Set("WWW-Authenticate", "Bearer")
				httpx.WriteError(w, http.StatusUnauthorized, "invalid authorization header")
				return
			}
			var claims *auth.Claims
			var err error
			if strings.HasPrefix(parts[1], "hm_") {
				if cookieAuth {
					err = errors.New("API tokens require bearer authorization")
				} else {
					claims, err = auth.ResolveAPI(r.Context(), parts[1], secret, issuer, audience)
				}
			} else {
				claims, err = auth.ParseToken(parts[1], secret, issuer, audience)
				if err == nil && claims.APITokenID != "" {
					err = errors.New("internal proof cannot be used as a session")
				}
				if err == nil && cookieAuth && claims.ID == "" {
					err = errors.New("browser session ID required")
				}
				if err == nil && cookieAuth && r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" && !auth.ValidCSRF(r, origin, parts[1], secret) {
					httpx.WriteError(w, 403, "invalid CSRF token or origin")
					return
				}
				if err == nil {
					err = auth.VerifySession(r.Context(), parts[1], secret)
				}
			}
			if err == nil && !time.Now().Before(claims.ExpiresAt.Time) {
				err = errors.New("expired credential")
			}
			if err != nil {
				if errors.Is(err, auth.ErrResolverUnavailable) {
					httpx.WriteError(w, 503, "credential verification unavailable")
					return
				}
				w.Header().Set("WWW-Authenticate", "Bearer")
				httpx.WriteError(w, http.StatusUnauthorized, "invalid or expired token")
				return
			}
			if claims.APITokenID != "" {
				scope := auth.RequiredScope(r.Method, r.URL.Path)
				if scope == "" || !auth.HasScope(claims.Scopes, scope) {
					httpx.WriteError(w, 403, "API token scope does not permit this operation")
					return
				}
			}
			deadlineCtx, cancel := context.WithDeadline(r.Context(), claims.ExpiresAt.Time)
			defer cancel()
			ctx := context.WithValue(deadlineCtx, UserIDKey, claims.UserID)
			ctx = context.WithValue(ctx, roleKey, claims.Role)
			ctx = context.WithValue(ctx, expiryKey, claims.ExpiresAt.Time)
			ctx = context.WithValue(ctx, apiIDKey, claims.APITokenID)
			ctx = context.WithValue(ctx, scopesKey, claims.Scopes)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func RequireRoles(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := GetUserID(r.Context()); !ok {
				httpx.WriteError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			role, _ := r.Context().Value(roleKey).(string)
			for _, allowed := range roles {
				if role == allowed {
					next.ServeHTTP(w, r)
					return
				}
			}
			httpx.WriteError(w, http.StatusForbidden, "insufficient permissions")
		})
	}
}

func GetUserID(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(UserIDKey).(string)
	return id, ok && id != ""
}

func GetRole(ctx context.Context) string { role, _ := ctx.Value(roleKey).(string); return role }

func TokenExpiry(ctx context.Context) time.Time { v, _ := ctx.Value(expiryKey).(time.Time); return v }

func APITokenID(ctx context.Context) string { id, _ := ctx.Value(apiIDKey).(string); return id }
func HasScope(ctx context.Context, scope string) bool {
	if APITokenID(ctx) == "" {
		return true
	}
	s, _ := ctx.Value(scopesKey).([]string)
	return auth.HasScope(s, scope)
}
