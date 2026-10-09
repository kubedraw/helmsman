package handler

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode"

	executorssh "github.com/kubedraw/helmsman/backend/executor/ssh"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"golang.org/x/crypto/ssh"
)

type ExecutorHandler struct {
	execute func(context.Context, ApplyRequest) (string, string, error)
	slots   chan struct{}
}

func NewExecutorHandler(callback ssh.HostKeyCallback) *ExecutorHandler {
	return &ExecutorHandler{
		slots: make(chan struct{}, 4),
		execute: func(ctx context.Context, req ApplyRequest) (string, string, error) {
			return executorssh.NewClient(req.Host, req.Port, req.User, req.Key, callback).Execute(ctx, req.Command)
		},
	}
}

type ApplyRequest struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	Key     string `json:"key"`
	Command string `json:"command"`
}

func validHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-') {
				return false
			}
		}
	}
	return true
}

func (h *ExecutorHandler) Apply(w http.ResponseWriter, r *http.Request) {
	var req ApplyRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.Port == 0 {
		req.Port = 22
	}
	if !validHost(req.Host) || req.Port < 1 || req.Port > 65535 || req.User == "" || len(req.User) > 128 ||
		strings.ContainsFunc(req.User, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) ||
		strings.TrimSpace(req.Key) == "" || strings.TrimSpace(req.Command) == "" {
		httpx.WriteError(w, http.StatusBadRequest, "valid host, port, user, key and command are required")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		w.Header().Set("Retry-After", "5")
		httpx.WriteError(w, http.StatusTooManyRequests, "executor is busy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	stdout, stderr, err := h.execute(ctx, req)
	if err != nil {
		status, message := http.StatusBadGateway, "SSH execution failed; check credentials and trusted host keys"
		if errors.Is(err, context.DeadlineExceeded) {
			status, message = http.StatusGatewayTimeout, "SSH execution timed out"
		}
		if errors.Is(err, executorssh.ErrOutputLimit) {
			message = "SSH command output exceeded limit"
		}
		// Raw SSH errors and private keys must never appear in responses or application logs.
		writeJSON(w, status, map[string]interface{}{"error": message, "stdout": stdout, "stderr": stderr})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "success", "stdout": stdout, "stderr": stderr})
}

func (h *ExecutorHandler) Routes(cfg *config.Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "executor"})
	})
	protect := middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)
	mux.Handle("POST /apply", protect(middleware.RequireRoles("editor", "admin")(http.HandlerFunc(h.Apply))))
	return mux
}
