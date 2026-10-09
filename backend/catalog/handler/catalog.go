package handler

import (
	"net/http"

	"github.com/kubedraw/helmsman/backend/shared/catalog"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

type CatalogHandler struct{}

func NewCatalogHandler() *CatalogHandler { return &CatalogHandler{} }

func (h *CatalogHandler) GetCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteJSON(w, http.StatusOK, catalog.Snapshot())
}
