package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/config"
)

func TestAuthRoutesUseTheSharedContract(t *testing.T) {
	handler := NewAuthHandler(&fakeUsers{}, &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman", JWTExpiry: time.Hour})
	endpoint := handler.Routes()
	body := "{\"email\":\"contract@example.com\",\"password\":\"long-password\"}"
	for _, tc := range []struct {
		path, schema string
		status       int
	}{
		{"/api/v1/auth/register", "RegisterResponse", 201},
		{"/api/v1/auth/login", "LoginResponse", 200},
	} {
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, httptest.NewRequest("POST", tc.path, strings.NewReader(body)))
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		if err := api.ValidateJSON(tc.schema, w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{"null", "{}", "{\"email\":\"contract@example.com\",\"password\":null}"} {
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatalf("invalid DTO status=%d", w.Code)
		}
		if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, httptest.NewRequest("POST", "/auth/login", strings.NewReader(body)))
	if w.Code != 404 {
		t.Fatal("unversioned auth route remains")
	}
}
