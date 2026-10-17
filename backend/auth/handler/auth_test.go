package handler

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kubedraw/helmsman/backend/auth/repository"
	sharedauth "github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"golang.org/x/crypto/bcrypt"
)

type fakeUsers struct {
	user      *repository.User
	createErr error
}

func (f *fakeUsers) Create(u *repository.User) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.user = u
	return nil
}
func (f *fakeUsers) GetByEmail(email string) (*repository.User, error) {
	if f.user != nil && f.user.Email == email {
		return f.user, nil
	}
	return nil, nil
}
func (f *fakeUsers) GetByID(id string) (*repository.User, error) { return f.user, nil }

const testSecret = "test-only-secret-012345678901234567890123456789"

func TestRegistrationAndLogin(t *testing.T) {
	repo := &fakeUsers{}
	cfg := &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman", JWTExpiry: time.Hour}
	h := NewAuthHandler(repo, cfg)
	for _, body := range []string{
		`{"email":"u@example.com","password":"long-password","role":"admin"}`,
		`{"email":"invalid","password":"long-password"}`,
		`{"email":"u@example.com","password":"short"}`,
		`{"email":"u@example.com","password":"` + strings.Repeat("x", 73) + `"}`,
	} {
		w := httptest.NewRecorder()
		h.Register(w, httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader(body)))
		if w.Code != 400 || repo.user != nil {
			t.Fatalf("invalid registration accepted: %d", w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.Register(w, httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader(`{"email":" u@example.com ","password":"long-password"}`)))
	if w.Code != 201 || repo.user.Role != "viewer" || repo.user.Password == "long-password" || strings.Contains(w.Body.String(), "password") {
		t.Fatalf("registration status=%d", w.Code)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(repo.user.Password), []byte("long-password")); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"viewer", "editor", "admin", "unknown"} {
		repo.user.Role = role
		repo.user.SessionVersion++
		w = httptest.NewRecorder()
		h.Login(w, httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"u@example.com","password":"long-password"}`)))
		if role == "unknown" {
			if w.Code != 401 {
				t.Fatal("invalid role logged in")
			}
			continue
		}
		if w.Code != 200 {
			t.Fatalf("login status=%d body=%s", w.Code, w.Body.String())
		}
		var result struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		c, err := sharedauth.ParseToken(result.Token, testSecret, "auth", "helmsman")
		if err != nil || c.UserID != repo.user.ID || c.Role != role || c.SessionVersion != repo.user.SessionVersion {
			t.Fatalf("invalid issued token: %v", err)
		}
	}
	w = httptest.NewRecorder()
	h.Login(w, httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"u@example.com","password":"wrong-password"}`)))
	if w.Code != 401 {
		t.Fatal("bad password logged in")
	}
}

func TestRegistrationConflictAndInternalError(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{{repository.ErrEmailExists, 409}, {errors.New("database error containing sensitive value"), 500}} {
		h := NewAuthHandler(&fakeUsers{createErr: tc.err}, &config.Config{})
		w := httptest.NewRecorder()
		h.Register(w, httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader(`{"email":"u@example.com","password":"long-password"}`)))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "sensitive") {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
}
