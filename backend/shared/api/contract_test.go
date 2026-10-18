package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSpecificationAndSerializedDTOsAgree(t *testing.T) {
	if _, err := Document(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	id := "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
	topology := Topology{Nodes: []Node{{ID: "cp", Type: NodeTypeControlPlane, Name: "cp", Properties: map[string]string{"port": "6443"}}}, Edges: []Edge{}}
	for name, value := range map[string]interface{}{
		"RegisterResponse":              RegisterResponse{ID: id, Email: "user@example.com", Role: Viewer},
		"LoginResponse":                 LoginResponse{Token: "signed-token"},
		"Project":                       Project{Revision: 1, ID: id, Name: "project", UserID: id, CreatedAt: now, UpdatedAt: now},
		"ProjectRevision":               ProjectRevision{ProjectID: id, Revision: 1, Name: "project", CreatedAt: now},
		"ProjectRevisionPage":           ProjectRevisionPage{Items: []ProjectRevisionSummary{}},
		"RestoreProjectRevisionRequest": RestoreProjectRevisionRequest{ExpectedRevision: 1},
		"ProjectBundle":                 ProjectBundle{ID: id, ProjectID: id, Revision: 1, CreatedBy: id, CreatedAt: now, TopologyHash: strings.Repeat("a", 64), Sha256: strings.Repeat("b", 64), Size: 1024, FileCount: 1},
		"CreateProjectBundleRequest":    CreateProjectBundleRequest{Revision: 1},
		"BundleProjectRef":              BundleProjectRef{ID: id, Revision: 1},
		"CreateProjectRequest":          CreateProjectRequest{Name: "project"},
		"UpdateProjectRequest":          UpdateProjectRequest{ExpectedRevision: 1},
		"Topology":                      topology,
		"ValidateResponse":              ValidateResponse{Valid: true, Errors: []FieldError{}},
		"GenerateResponse":              GenerateResponse{BundleVersion: "1", TopologyHash: strings.Repeat("0", 64), Artifacts: []Artifact{}, Steps: []GenerationStep{}, Warnings: []FieldError{}},
		"AnalyzeResponse":               AnalyzeResponse{Errors: []FieldError{{Field: "nodes", Message: "empty graph"}}, Warnings: []FieldError{}, NodeOrder: []string{}, Stages: []AnalysisStage{}, Dependencies: []AnalysisDependency{}, Ha: HAReport{Mode: "stacked"}},
		"ApplyRequest":                  ApplyRequest{Host: "host", User: "operator", Key: "private-key-placeholder", Command: "true"},
		"ApplyResponse":                 ApplyResponse{Status: Success},
		"Catalog":                       Catalog{Revision: "test", Components: []CatalogComponent{{Kind: NodeTypeWorker, Label: "Worker", Category: CatalogComponentCategoryCompute, PropertyOrder: []string{}, Versions: []ComponentVersion{}, Requires: []NodeType{}, SettingsSchema: SettingsSchema{Type: Object, Properties: map[string]SettingSchema{}, Required: []string{}}}}, CompatibilityRules: []CompatibilityRule{}, KubernetesVersions: []KubernetesVersion{}, CNIs: []CNI{}, HelmCharts: []HelmChart{}},
		"Health":                        Health{Status: Ok},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if err = ValidateJSON(name, data); err != nil {
				t.Fatalf("DTO drift: %s: %v", data, err)
			}
		})
	}
}
