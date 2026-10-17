package middleware

import (
	"go.uber.org/zap"
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

const maxRateClients = 4096

type bucket struct {
	tokens  float64
	updated time.Time
}
type rateLimiter struct {
	mu        sync.Mutex
	clients   map[string]bucket
	perSecond float64
	burst     float64
	now       func() time.Time
}

func newRateLimiter(perMinute, burst int) *rateLimiter {
	return &rateLimiter{clients: make(map[string]bucket), perSecond: float64(perMinute) / 60, burst: float64(burst), now: time.Now}
}

func (l *rateLimiter) allow(key string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	current, exists := l.clients[key]
	if !exists {
		if len(l.clients) >= maxRateClients {
			for id, entry := range l.clients {
				if now.Sub(entry.updated) >= 10*time.Minute {
					delete(l.clients, id)
				}
			}
			if len(l.clients) >= maxRateClients {
				return false, 60
			}
		}
		current = bucket{tokens: l.burst, updated: now}
	}
	elapsed := math.Max(0, now.Sub(current.updated).Seconds())
	current.tokens = math.Min(l.burst, current.tokens+elapsed*l.perSecond)
	current.updated = now
	if current.tokens < 1 {
		l.clients[key] = current
		return false, int(math.Ceil((1 - current.tokens) / l.perSecond))
	}
	current.tokens--
	l.clients[key] = current
	return true, 0
}

func RateLimitMiddleware(perMinute, burst int) func(http.Handler) http.Handler {
	limiter := newRateLimiter(perMinute, burst)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = r.RemoteAddr
			}
			// Never trust client-controlled forwarding headers.
			allowed, retry := limiter.allow(ip)
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				httpx.WriteError(w, http.StatusTooManyRequests, "too many requests")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func BodyLimitMiddleware(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > maxBytes {
				httpx.WriteError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}

// Stack shares the same limits and middleware ordering across every service.
func Stack(cfg *config.Config, log *zap.Logger, mux http.Handler) http.Handler {
	authLimit := RateLimitMiddleware(10, 5)(mux)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == "POST" && (r.URL.Path == api.Prefix+"/auth/login" || r.URL.Path == api.Prefix+"/auth/register" || r.URL.Path == api.Prefix+"/auth/session")) || (r.Method == "GET" && (r.URL.Path == api.Prefix+"/auth/oidc/login" || r.URL.Path == api.Prefix+"/auth/oidc/callback")) {
			authLimit.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	var chain = BodyLimitMiddleware(cfg.HTTPMaxBodyBytes)(handler)
	public := RateLimitMiddleware(cfg.HTTPRatePerMinute, cfg.HTTPRateBurst)(chain)
	// Each public request can be verified by both gateway and upstream. Keep
	// bounded service traffic separate so it does not consume the login budget.
	credentials := RateLimitMiddleware(4*cfg.HTTPRatePerMinute, 4*cfg.HTTPRateBurst)(chain)
	chain = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && (r.URL.Path == "/internal/sessions/verify" || r.URL.Path == "/internal/api-tokens/resolve") {
			credentials.ServeHTTP(w, r)
			return
		}
		public.ServeHTTP(w, r)
	})
	chain = LoggerMiddleware(log)(chain)
	chain = CORSMiddleware()(chain)
	return RequestIDMiddleware()(chain)
}
