package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBundleIDsAreNormalizedBeforeDatabaseAndManifestUse(t *testing.T) {
	canonical := "28d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
	for _, raw := range []string{canonical, strings.ToUpper(canonical), strings.ReplaceAll(canonical, "-", ""), "urn:uuid:" + canonical} {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("id", raw)
		w := httptest.NewRecorder()
		id, ok := bundleID(w, r)
		if !ok || id != canonical {
			t.Fatal("non-canonical project reference", id, ok)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("id", "not-a-uuid")
	w := httptest.NewRecorder()
	if _, ok := bundleID(w, r); ok || w.Code != 400 {
		t.Fatal("invalid UUID accepted")
	}
}
