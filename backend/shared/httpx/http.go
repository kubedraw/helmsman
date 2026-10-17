package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	apperrors "github.com/kubedraw/helmsman/backend/shared/errors"
)

func WriteJSON(w http.ResponseWriter, status int, data interface{}) {
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	body, err := json.Marshal(data)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

func errorCode(status int) api.ErrorCode {
	switch status {
	case 400:
		return api.BadRequest
	case 401:
		return api.Unauthorized
	case 403:
		return api.Forbidden
	case 404:
		return api.NotFound
	case 405:
		return api.MethodNotAllowed
	case 409:
		return api.Conflict
	case 413:
		return api.PayloadTooLarge
	case 429:
		return api.RateLimited
	case 501:
		return api.NotImplemented
	case 502:
		return api.UpstreamUnavailable
	case 504:
		return api.Timeout
	default:
		return api.InternalError
	}
}

func WriteError(w http.ResponseWriter, status int, message string) {
	WriteErrorCode(w, status, errorCode(status), message)
}

func WriteErrorCode(w http.ResponseWriter, status int, code api.ErrorCode, message string, details ...api.FieldError) {
	requestID := w.Header().Get("X-Request-ID")
	if parsed, err := uuid.Parse(requestID); err == nil {
		requestID = parsed.String()
	} else {
		requestID = uuid.NewString()
	}
	w.Header().Set("X-Request-ID", requestID)
	WriteJSON(w, status, api.ErrorResponse{
		Error:     api.APIError{Code: code, Message: message, Details: details},
		RequestID: requestID,
	})
}

func WriteAppError(w http.ResponseWriter, err error) {
	status, message := http.StatusInternalServerError, "internal server error"
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		status = appErr.Code
		if status < 500 {
			message = appErr.Message
		}
	}
	WriteError(w, status, message)
}

// DecodeJSON accepts exactly one JSON object, rejects unknown fields and validates
// generated request DTOs against the same embedded OpenAPI schema.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	decoder := json.NewDecoder(r.Body)
	var body json.RawMessage
	err := decoder.Decode(&body)
	if err == nil {
		var extra interface{}
		err = decoder.Decode(&extra)
		if err == io.EOF {
			strict := json.NewDecoder(bytes.NewReader(body))
			strict.DisallowUnknownFields()
			if err = strict.Decode(dst); err == nil {
				model := reflect.TypeOf(dst)
				if model.Kind() == reflect.Pointer {
					model = model.Elem()
				}
				if model.PkgPath() == "github.com/kubedraw/helmsman/backend/shared/api" {
					if err = api.ValidateJSON(model.Name(), body); err != nil {
						var schemaError *openapi3.SchemaError
						if errors.As(err, &schemaError) {
							field := strings.Join(schemaError.JSONPointer(), ".")
							if field == "" {
								field = "body"
							}
							WriteErrorCode(w, 400, api.ValidationFailed, "request does not match the API schema",
								api.FieldError{Field: field, Message: "invalid or missing value"})
						} else {
							WriteError(w, 500, "internal server error")
						}
						return false
					}
				}
				return true
			}
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		WriteError(w, http.StatusRequestEntityTooLarge, "request body too large")
	} else {
		WriteError(w, http.StatusBadRequest, "invalid request body")
	}
	return false
}

func NewServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
}
