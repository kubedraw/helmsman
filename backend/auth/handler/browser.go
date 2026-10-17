package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/kubedraw/helmsman/backend/auth/sessions"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

func (h *AuthHandler) BrowserLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !auth.BrowserOriginAllowed(r, h.cfg.BrowserOrigin) || r.Header.Get(auth.CSRFHeader) != "login" {
		httpx.WriteError(w, 403, "invalid browser login origin")
		return
	}
	if strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]) != "application/json" {
		httpx.WriteError(w, 400, "browser login requires application/json")
		return
	}
	user := h.loginUser(w, r)
	if user == nil {
		return
	}
	if h.Sessions == nil {
		httpx.WriteError(w, 503, "authentication unavailable")
		return
	}
	previous, _ := auth.BrowserCookie(r, h.cfg.BrowserOrigin)
	raw, claims, err := h.Sessions.Start(r.Context(), h.cfg, user.ID, user.Email, user.Role, user.SessionVersion, previous)
	if err != nil {
		switch {
		case errors.Is(err, sessions.ErrQuota):
			w.Header().Set("Retry-After", "60")
			httpx.WriteError(w, 429, "browser session quota exceeded")
		case errors.Is(err, sessions.ErrInactive):
			httpx.WriteError(w, 401, "account changed; sign in again")
		default:
			httpx.WriteError(w, 503, "authentication unavailable")
		}
		return
	}
	auth.SetBrowserCookie(w, h.cfg.BrowserOrigin, raw, claims.ExpiresAt.Time)
	h.writeSession(w, raw, claims)
}
func (h *AuthHandler) cookieClaims(w http.ResponseWriter, r *http.Request) (string, *auth.Claims) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Authorization") != "" {
		httpx.WriteError(w, 401, "browser cookie required")
		return "", nil
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != h.cfg.BrowserOrigin {
		httpx.WriteError(w, 403, "invalid browser origin")
		return "", nil
	}
	raw, err := auth.BrowserCookie(r, h.cfg.BrowserOrigin)
	if err != nil {
		httpx.WriteError(w, 401, "browser cookie required")
		return "", nil
	}
	claims, err := auth.ParseToken(raw, h.cfg.JWTSecret, h.cfg.JWTIssuer, h.cfg.JWTAudience)
	if err != nil || claims.ID == "" || claims.APITokenID != "" {
		httpx.WriteError(w, 401, "invalid browser session")
		return "", nil
	}
	return raw, claims
}
func (h *AuthHandler) writeSession(w http.ResponseWriter, raw string, claims *auth.Claims) {
	httpx.WriteJSON(w, 200, api.BrowserSession{
		User:      api.SessionUser{ID: claims.UserID, Email: claims.Email, Role: api.Role(claims.Role), ExpiresAt: claims.ExpiresAt.Time},
		CSRFToken: auth.CSRFToken(raw, h.cfg.JWTSecret),
	})
}
func (h *AuthHandler) BrowserSession(w http.ResponseWriter, r *http.Request) {
	raw, claims := h.cookieClaims(w, r)
	if claims == nil {
		return
	}
	h.writeSession(w, raw, claims)
}
func (h *AuthHandler) BrowserLogout(w http.ResponseWriter, r *http.Request) {
	_, claims := h.cookieClaims(w, r)
	if claims == nil {
		return
	}
	if err := h.Sessions.Revoke(r.Context(), claims.UserID, claims.ID); err != nil {
		httpx.WriteError(w, 503, "logout unavailable; retry")
		return
	}
	auth.ClearBrowserCookie(w, h.cfg.BrowserOrigin)
	w.WriteHeader(204)
}
