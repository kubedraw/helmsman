package httpx

import (
	"net/http"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

func HealthHandler(service string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, api.Health{Status: api.Ok, Service: service})
	}
}
