package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"go.uber.org/zap"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
)

func newProxy(target string) http.Handler {
	u, err := url.Parse(target)
	if err != nil {
		panic(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.Transport = telemetry.Transport{Base: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 90 * time.Second, MaxResponseHeaderBytes: 65536}}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		httpx.WriteError(w, http.StatusBadGateway, "upstream service unavailable")
	}
	return proxy
}

// Buffer a bounded body before forwarding, so oversized chunked requests cannot reach an upstream.
func boundedProxy(cfg *config.Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			defer cleanup.Close(r.Body)
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cfg.HTTPMaxBodyBytes))
			if err != nil {
				var limit *http.MaxBytesError
				if errors.As(err, &limit) {
					httpx.WriteError(w, http.StatusRequestEntityTooLarge, "request body too large")
				} else {
					httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
				}
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
		}
		next.ServeHTTP(w, r)
	})
}

func newRouter(cfg *config.Config, proxies map[string]http.Handler) http.Handler {
	mux := httpx.NewRouter()
	mux.HandleFunc("GET /health", httpx.HealthHandler("api-gateway"))
	mux.HandleFunc("GET /api/v1/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(api.Specification)
	})

	protect := middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.BrowserOrigin)
	read := func(service string) http.Handler { return protect(boundedProxy(cfg, proxies[service])) }
	write := func(service string) http.Handler {
		return protect(middleware.RequireRoles("editor", "admin")(boundedProxy(cfg, proxies[service])))
	}
	mux.Handle("POST /api/v1/auth/register", boundedProxy(cfg, proxies["auth"]))
	mux.Handle("POST /api/v1/auth/login", boundedProxy(cfg, proxies["auth"]))
	mux.Handle("POST /api/v1/auth/session", boundedProxy(cfg, proxies["auth"]))
	browserRead := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			httpx.WriteError(w, 401, "browser cookie required")
			return
		}
		read("auth").ServeHTTP(w, r)
	})
	mux.Handle("GET /api/v1/auth/session", browserRead)
	mux.Handle("DELETE /api/v1/auth/session", browserRead)
	for _, path := range []string{"/api/v1/auth/providers", "/api/v1/auth/oidc/login", "/api/v1/auth/oidc/callback"} {
		mux.Handle("GET "+path, boundedProxy(cfg, proxies["auth"]))
	}
	mux.Handle("GET /api/v1/projects", read("storage"))
	mux.Handle("GET /api/v1/projects/{id}", read("storage"))
	mux.Handle("POST /api/v1/projects", read("storage"))
	mux.Handle("PUT /api/v1/projects/{id}", read("storage"))
	mux.Handle("DELETE /api/v1/projects/{id}", read("storage"))
	mux.Handle("GET /api/v1/projects/{id}/revisions", read("storage"))
	mux.Handle("GET /api/v1/projects/{id}/revisions/{revision}", read("storage"))
	mux.Handle("POST /api/v1/projects/{id}/revisions/{revision}/restore", read("storage"))
	mux.Handle("GET /api/v1/projects/{id}/bundles", read("provisioner"))
	mux.Handle("POST /api/v1/projects/{id}/bundles", read("provisioner"))
	mux.Handle("GET /api/v1/project-bundles/{id}", read("provisioner"))
	mux.Handle("GET /api/v1/project-bundles/{id}/download", read("provisioner"))
	mux.Handle("DELETE /api/v1/project-bundles/{id}", read("provisioner"))
	mux.Handle("POST /api/v1/validate", read("topology"))
	mux.Handle("POST /api/v1/analyze", read("topology"))
	mux.Handle("POST /api/v1/generate", write("provisioner"))
	mux.Handle("POST /api/v1/apply", write("executor"))
	mux.Handle("GET /api/v1/catalog", read("catalog"))
	mux.Handle("GET /api/v1/auth/tokens", read("auth"))
	mux.Handle("POST /api/v1/auth/tokens", read("auth"))
	mux.Handle("DELETE /api/v1/auth/tokens/{id}", read("auth"))
	mux.Handle("GET /api/v1/teams", read("auth"))
	mux.Handle("POST /api/v1/teams", write("auth"))
	mux.Handle("GET /api/v1/teams/{id}/members", read("auth"))
	mux.Handle("PUT /api/v1/teams/{id}/members", read("auth"))
	mux.Handle("DELETE /api/v1/teams/{id}/members", read("auth"))
	mux.Handle("GET /api/v1/templates", read("storage"))
	mux.Handle("GET /api/v1/templates/{id}", read("storage"))
	mux.Handle("POST /api/v1/templates", write("storage"))
	mux.Handle("PUT /api/v1/templates/{id}", write("storage"))
	mux.Handle("DELETE /api/v1/templates/{id}", write("storage"))
	mux.Handle("GET /api/v1/execution/capabilities", read("provisioner"))
	mux.Handle("POST /api/v1/jobs", read("provisioner"))
	mux.Handle("GET /api/v1/jobs", read("provisioner"))
	mux.Handle("GET /api/v1/jobs/{id}", read("provisioner"))
	mux.Handle("GET /api/v1/jobs/{id}/events", read("provisioner"))
	mux.Handle("GET /api/v1/jobs/{id}/result", read("provisioner"))
	mux.Handle("GET /api/v1/jobs/{id}/artifacts", read("provisioner"))
	mux.Handle("GET /api/v1/jobs/{id}/tasks", read("provisioner"))
	mux.Handle("GET /api/v1/jobs/{id}/logs", read("provisioner"))
	mux.Handle("GET /api/v1/artifacts/{id}/download", read("provisioner"))
	mux.Handle("POST /api/v1/jobs/{id}/cancel", read("provisioner"))
	return mux
}

func main() {
	logger.New("production")
	defer func() { _ = zap.L().Sync() }()
	cfg, err := config.Load()
	if err != nil {
		zap.L().Error("Invalid configuration", zap.Error(err))
		os.Exit(1)
	}
	log := logger.New(cfg.Env)
	traces, err := telemetry.New(context.Background(), cfg.Telemetry, cfg.Env, "helmsman-api-gateway", cfg.AppVersion)
	if err != nil {
		log.Error("Invalid tracing configuration", zap.Error(err))
		os.Exit(1)
	}
	defer traces.Shutdown()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	upstreams, err := config.LoadGateway()
	if err != nil {
		log.Error("Invalid gateway configuration", zap.Error(err))
		os.Exit(1)
	}
	proxies := make(map[string]http.Handler)
	for name, endpoint := range upstreams.Endpoints() {
		proxies[name] = newProxy(endpoint)
	}
	addr := cfg.Address(8000)
	lifecycle := httpx.NewLifecycle(nil)
	lifecycle.Tracing = traces
	lifecycle.Check = func(ctx context.Context) error {
		results := make(chan error, 6)
		client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		for _, endpoint := range upstreams.Endpoints() {
			go func(endpoint string) {
				req, e := http.NewRequestWithContext(ctx, "GET", endpoint+"/ready", nil)
				if e == nil {
					var response *http.Response
					response, e = client.Do(req)
					if e == nil {
						cleanup.Close(response.Body)
						if response.StatusCode != 200 {
							e = errors.New("upstream not ready")
						}
					}
				}
				results <- e
			}(endpoint)
		}
		for range 6 {
			select {
			case e := <-results:
				if e != nil {
					return e
				}
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	log.Info("Gateway starting", zap.String("address", addr))
	if err := httpx.Serve(ctx, httpx.NewServer(addr, lifecycle.Handler(middleware.Stack(cfg, log, newRouter(cfg, proxies)))), lifecycle); err != nil {
		log.Error("Gateway failed", zap.Error(err))
		os.Exit(1)
	}
}
