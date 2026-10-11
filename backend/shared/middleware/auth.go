package middleware

import (
	"context"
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

func AuthMiddleware(secret, issuer, audience string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			parts := strings.Fields(r.Header.Get("Authorization"))
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				w.Header().Set("WWW-Authenticate", "Bearer")
				httpx.WriteError(w, http.StatusUnauthorized, "invalid authorization header")
				return
			}
			claims, err := auth.ParseToken(parts[1], secret, issuer, audience)
			if err != nil {
				w.Header().Set("WWW-Authenticate", "Bearer")
				httpx.WriteError(w, http.StatusUnauthorized, "invalid or expired token")
				return
			}
			deadlineCtx, cancel := context.WithDeadline(r.Context(), claims.ExpiresAt.Time)
			defer cancel()
			ctx := context.WithValue(deadlineCtx, UserIDKey, claims.UserID)
			ctx = context.WithValue(ctx, roleKey, claims.Role)
			ctx = context.WithValue(ctx, expiryKey, claims.ExpiresAt.Time)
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
