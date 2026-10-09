package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

func TestCatalogResponseIncludesSettingsVersionsAndCompatibility(t *testing.T) {
	response := httptest.NewRecorder()
	NewCatalogHandler().GetCatalog(response, httptest.NewRequest("GET", "/api/v1/catalog", nil))
	if response.Code != 200 {
		t.Fatal(response.Code)
	}
	if err := api.ValidateJSON("Catalog", response.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	var catalog api.Catalog
	if err := json.Unmarshal(response.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Components) != 10 || len(catalog.CompatibilityRules) == 0 || catalog.Revision == "" {
		t.Fatal("catalog remains a stub")
	}
	for _, component := range catalog.Components {
		if len(component.SettingsSchema.Properties) == 0 {
			t.Fatalf("missing settings for %s", component.Kind)
		}
	}
	if response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("authenticated catalog cached publicly")
	}
}
