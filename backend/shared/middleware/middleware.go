package middleware

import (
	"context"
	"go.uber.org/zap"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
)

// LoggerMiddleware логирует каждый HTTP-запрос
func LoggerMiddleware(logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			requestID := r.Context().Value(requestIDKey{})
			if requestID == nil {
				requestID = uuid.New().String()
			}

			requestLog := logger.With(telemetry.Fields(r.Context())...)
			requestLog.Info("HTTP request",
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.String("remote_addr", r.RemoteAddr),
				zap.String("request_id", requestID.(string)),
			)

			next.ServeHTTP(w, r)

			requestLog.Info("HTTP response",
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.Duration("duration", time.Since(start)),
				zap.String("request_id", requestID.(string)),
			)
		})
	}
}

// CORSMiddleware добавляет CORS-заголовки
func CORSMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID, Last-Event-ID")
			w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After, WWW-Authenticate, Allow")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

type requestIDKey struct{}

// RequestIDMiddleware добавляет уникальный ID к каждому запросу
func RequestIDMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := r.Header.Get("X-Request-ID")
			if parsed, err := uuid.Parse(requestID); err == nil {
				requestID = parsed.String()
			} else {
				requestID = uuid.NewString()
			}
			r.Header.Set("X-Request-ID", requestID)
			ctx := context.WithValue(r.Context(), requestIDKey{}, requestID)
			w.Header().Set("X-Request-ID", requestID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
