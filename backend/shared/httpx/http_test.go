package httpx_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/config"
	apperrors "github.com/kubedraw/helmsman/backend/shared/errors"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
)

func assertError(t *testing.T, w *httptest.ResponseRecorder, status int, code api.ErrorCode) {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status=%d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}
	if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	var response api.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Error.Code != code || response.RequestID != w.Header().Get("X-Request-ID") {
		t.Fatalf("inconsistent error envelope: %+v", response)
	}
	if _, err := uuid.Parse(response.RequestID); err != nil {
		t.Fatal(err)
	}
}

func TestAllErrorStatusesUseOneEnvelope(t *testing.T) {
	for status, code := range map[int]api.ErrorCode{
		400: api.BadRequest, 401: api.Unauthorized, 403: api.Forbidden, 404: api.NotFound,
		405: api.MethodNotAllowed, 409: api.Conflict, 413: api.PayloadTooLarge,
		429: api.RateLimited, 500: api.InternalError, 501: api.NotImplemented,
		502: api.UpstreamUnavailable, 504: api.Timeout,
	} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			w := httptest.NewRecorder()
			httpx.WriteError(w, status, "safe message")
			assertError(t, w, status, code)
		})
	}
}

func TestInternalErrorsAndSerializationFailuresDoNotLeak(t *testing.T) {
	for _, err := range []error{errors.New("private database secret"), fmt.Errorf("wrapped: %w", apperrors.NewInternal(errors.New("private database secret")))} {
		w := httptest.NewRecorder()
		httpx.WriteAppError(w, err)
		assertError(t, w, 500, api.InternalError)
		if strings.Contains(w.Body.String(), "private") {
			t.Fatal("internal error leaked")
		}
	}
	w := httptest.NewRecorder()
	httpx.WriteAppError(w, fmt.Errorf("wrapped: %w", apperrors.NewConflict("already exists")))
	assertError(t, w, 409, api.Conflict)
	w = httptest.NewRecorder()
	httpx.WriteJSON(w, 200, json.RawMessage("invalid private JSON"))
	assertError(t, w, 500, api.InternalError)
}

func TestGeneratedRequestValidationRejectsIncompleteNullAndUnknownFields(t *testing.T) {
	for _, body := range []string{
		"null", "{}", "{\"topology\":null}", "{\"topology\":{\"nodes\":null,\"edges\":[]}}",
		"{\"topology\":{\"nodes\":[],\"edges\":null}}", "{\"topology\":{\"nodes\":[]}}",
		"{\"topology\":{\"nodes\":[{\"id\":\"n\",\"name\":\"node\",\"type\":\"unknown\"}],\"edges\":[]}}",
		"{\"topology\":{\"nodes\":[{\"id\":\"n\",\"name\":\"node\",\"type\":\"worker\",\"properties\":{\"port\":22}}],\"edges\":[]}}",
		"{\"topology\":{\"nodes\":[],\"edges\":[],\"private_field\":\"private-key-secret\"}}",
	} {
		w := httptest.NewRecorder()
		var request api.ValidateRequest
		if httpx.DecodeJSON(w, httptest.NewRequest("POST", "/api/v1/validate", strings.NewReader(body)), &request) {
			t.Fatalf("invalid request accepted: %s", body)
		}
		if w.Code != 400 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(w.Body.String(), "private-key-secret") {
			t.Fatal("submitted value leaked")
		}
	}
	w := httptest.NewRecorder()
	var request api.ValidateRequest
	if !httpx.DecodeJSON(w, httptest.NewRequest("POST", "/api/v1/validate", strings.NewReader("{\"topology\":{\"nodes\":[],\"edges\":[]}}")), &request) {
		t.Fatalf("valid shape rejected: %s", w.Body.String())
	}
}

func TestRouterErrorsAndRequestIDs(t *testing.T) {
	router := httpx.NewRouter()
	router.HandleFunc("GET /api/v1/catalog", httpx.HealthHandler("test"))
	cfg := &config.Config{HTTPMaxBodyBytes: 1024, HTTPRatePerMinute: 120, HTTPRateBurst: 30}
	endpoint := middleware.Stack(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), router)
	for _, tc := range []struct {
		method, path string
		status       int
		code         api.ErrorCode
	}{
		{"GET", "/catalog", 404, api.NotFound},
		{"GET", "/api/v1/missing", 404, api.NotFound},
		{"POST", "/api/v1/catalog", 405, api.MethodNotAllowed},
	} {
		request := httptest.NewRequest(tc.method, tc.path, nil)
		request.Header.Set("X-Request-ID", "not-a-UUID")
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, request)
		assertError(t, w, tc.status, tc.code)
		if tc.status == 405 && w.Header().Get("Allow") != "GET, HEAD" {
			t.Fatal("missing Allow header")
		}
		if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "X-Request-ID") {
			t.Fatal("request ID hidden from CORS client")
		}
	}
	request := httptest.NewRequest("GET", "/api/v1/catalog", nil)
	id := uuid.NewString()
	request.Header.Set("X-Request-ID", id)
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, request)
	if w.Code != 200 || w.Header().Get("X-Request-ID") != id {
		t.Fatal("trusted correlation ID lost")
	}
}

func TestErrorCorrelationIDIsCanonicalized(t *testing.T) {
	id := uuid.NewString()
	for _, raw := range []string{strings.ToUpper(id), strings.ReplaceAll(id, "-", ""), "urn:uuid:" + id} {
		w := httptest.NewRecorder()
		w.Header().Set("X-Request-ID", raw)
		httpx.WriteError(w, 400, "safe message")
		assertError(t, w, 400, api.BadRequest)
		if w.Header().Get("X-Request-ID") != id {
			t.Fatal("noncanonical correlation UUID")
		}
	}
}
