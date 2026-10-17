package handler

import (
	stdErrors "errors"
	"go.uber.org/zap"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/auth/repository"
	"github.com/kubedraw/helmsman/backend/auth/sessions"
	"github.com/kubedraw/helmsman/backend/auth/sso"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/errors"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	Sessions *sessions.Store
	SSO      *sso.Handler
	repo     repository.UserRepository
	cfg      *config.Config
}

func NewAuthHandler(repo repository.UserRepository, cfg *config.Config) *AuthHandler {
	return &AuthHandler{repo: repo, cfg: cfg}
}

type RegisterRequest = api.RegisterRequest
type LoginRequest = api.LoginRequest
type LoginResponse = api.LoginResponse

func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && len(email) <= 254
}
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if !validEmail(req.Email) {
		httpx.WriteAppError(w, errors.NewBadRequest("invalid email address"))
		return
	}
	if utf8.RuneCountInString(req.Password) < 10 || len(req.Password) > 72 {
		httpx.WriteAppError(w, errors.NewBadRequest("password must contain at least 10 characters and at most 72 bytes"))
		return
	}
	existing, err := h.repo.GetByEmail(req.Email)
	if err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	if existing != nil {
		httpx.WriteAppError(w, errors.NewConflict("user already exists"))
		return
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	user := &repository.User{ID: uuid.New().String(), Email: req.Email, Password: string(hashed), Role: auth.RoleViewer, SessionVersion: 1}
	if err := h.repo.Create(user); err != nil {
		if stdErrors.Is(err, repository.ErrEmailExists) {
			httpx.WriteAppError(w, errors.NewConflict("user already exists"))
			return
		}
		zap.L().Error("Failed to create user", zap.Error(err))
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, api.RegisterResponse{ID: user.ID, Email: user.Email, Role: api.Role(user.Role)})
}
func (h *AuthHandler) loginUser(w http.ResponseWriter, r *http.Request) *repository.User {
	var req LoginRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return nil
	}
	req.Email = strings.TrimSpace(req.Email)
	// Existing accounts with shorter passwords may still sign in.
	if !validEmail(req.Email) || req.Password == "" || len(req.Password) > 72 {
		httpx.WriteAppError(w, errors.NewUnauthorized("invalid credentials"))
		return nil
	}
	user, err := h.repo.GetByEmail(req.Email)
	if err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return nil
	}
	if user == nil || !auth.ValidRole(user.Role) {
		httpx.WriteAppError(w, errors.NewUnauthorized("invalid credentials"))
		return nil
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		httpx.WriteAppError(w, errors.NewUnauthorized("invalid credentials"))
		return nil
	}
	return user
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user := h.loginUser(w, r)
	if user == nil {
		return
	}
	token, err := auth.IssueToken(h.cfg.JWTSecret, h.cfg.JWTIssuer, h.cfg.JWTAudience,
		user.ID, user.Email, user.Role, h.cfg.JWTExpiry, user.SessionVersion)
	if err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, LoginResponse{Token: token})
}
