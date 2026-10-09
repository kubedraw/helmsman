package handler

import (
	stdErrors "errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/auth/repository"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/errors"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"golang.org/x/crypto/bcrypt"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"
)

type AuthHandler struct {
	repo repository.UserRepository
	cfg  *config.Config
}

func NewAuthHandler(repo repository.UserRepository, cfg *config.Config) *AuthHandler {
	return &AuthHandler{repo: repo, cfg: cfg}
}

type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}
type LoginResponse struct {
	Token string `json:"token"`
}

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
		writeError(w, errors.NewBadRequest("invalid email address"))
		return
	}
	if utf8.RuneCountInString(req.Password) < 10 || len(req.Password) > 72 {
		writeError(w, errors.NewBadRequest("password must contain at least 10 characters and at most 72 bytes"))
		return
	}
	existing, err := h.repo.GetByEmail(req.Email)
	if err != nil {
		writeError(w, errors.NewInternal(err))
		return
	}
	if existing != nil {
		writeError(w, errors.NewConflict("user already exists"))
		return
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, errors.NewInternal(err))
		return
	}
	user := &repository.User{ID: uuid.New().String(), Email: req.Email, Password: string(hashed), Role: auth.RoleViewer}
	if err := h.repo.Create(user); err != nil {
		if stdErrors.Is(err, repository.ErrEmailExists) {
			writeError(w, errors.NewConflict("user already exists"))
			return
		}
		slog.Error("Failed to create user", "error", err)
		writeError(w, errors.NewInternal(err))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": user.ID, "email": user.Email, "role": user.Role})
}
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	// Existing accounts with shorter passwords may still sign in.
	if !validEmail(req.Email) || req.Password == "" || len(req.Password) > 72 {
		writeError(w, errors.NewUnauthorized("invalid credentials"))
		return
	}
	user, err := h.repo.GetByEmail(req.Email)
	if err != nil {
		writeError(w, errors.NewInternal(err))
		return
	}
	if user == nil || !auth.ValidRole(user.Role) {
		writeError(w, errors.NewUnauthorized("invalid credentials"))
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		writeError(w, errors.NewUnauthorized("invalid credentials"))
		return
	}
	token, err := auth.IssueToken(h.cfg.JWTSecret, h.cfg.JWTIssuer, h.cfg.JWTAudience,
		user.ID, user.Email, user.Role, h.cfg.JWTExpiry)
	if err != nil {
		writeError(w, errors.NewInternal(err))
		return
	}
	writeJSON(w, http.StatusOK, LoginResponse{Token: token})
}
