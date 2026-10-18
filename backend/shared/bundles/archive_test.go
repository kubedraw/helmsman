package bundles

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/generator"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"io"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile("../topology/testdata/single.json")
	if err != nil {
		t.Fatal(err)
	}
	return body
}
func TestArchivePreservesCanonicalFilesModesAndProjectProvenance(t *testing.T) {
	var graph api.Topology
	if err := json.Unmarshal(fixture(t), &graph); err != nil {
		t.Fatal(err)
	}
	source := api.BundleProjectRef{ID: "28d7b9dc-e2a0-4f83-9cdb-16b34d75aabb", Revision: 7}
	bundle, issues, err := generator.GenerateProject(graph, analysis.Analyze(&graph), source)
	if err != nil || len(issues) != 0 {
		t.Fatal(issues, err)
	}
	body, err := archive(bundle)
	if err != nil {
		t.Fatal(err)
	}
	again, err := archive(bundle)
	if err != nil || !bytes.Equal(body, again) {
		t.Fatal("archive is not deterministic", err)
	}
	expected := map[string]api.Artifact{}
	for _, file := range bundle.Artifacts {
		expected[file.Path] = file
	}
	reader := tar.NewReader(bytes.NewReader(body))
	count := 0
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		file, ok := expected[header.Name]
		if !ok || string(content) != file.Content || checksum(content) != file.Sha256 || header.Typeflag != tar.TypeReg || header.ModTime.Unix() != 0 || header.Uid != 0 || header.Gid != 0 {
			t.Fatal("archive changed generated files", header.Name)
		}
		if header.Mode != 0600 && header.Mode != 0644 && header.Mode != 0700 {
			t.Fatal("unsafe archive mode")
		}
		if header.Name == "manifest.json" {
			var manifest struct{ Project api.BundleProjectRef }
			if err := json.Unmarshal(content, &manifest); err != nil || manifest.Project != source {
				t.Fatal("archive lost provenance", err)
			}
		}
		count++
	}
	if count != len(bundle.Artifacts) {
		t.Fatal("files lost", count)
	}
	plain, _, err := generator.Generate(graph, analysis.Analyze(&graph))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range plain.Artifacts {
		if file.Path != "manifest.json" && expected[file.Path].Content != file.Content {
			t.Fatal("saved package uses another generator")
		}
	}
	for _, source := range []api.BundleProjectRef{{ID: "bad", Revision: 1}, {ID: source.ID, Revision: 0}} {
		if _, _, err := generator.GenerateProject(graph, analysis.Analyze(&graph), source); err == nil {
			t.Fatal("invalid provenance accepted")
		}
	}
}
func TestArchiveRejectsUnsafePathsChecksumsModesAndExcessFiles(t *testing.T) {
	file := api.Artifact{Path: "run.sh", Content: "true\n", Sha256: checksum([]byte("true\n")), Mode: "0700"}
	for _, name := range []string{"../escape", "/absolute", "a/../escape", "a//file", "a\\file", "C:/file", ".", "folder/"} {
		bad := file
		bad.Path = name
		if _, err := archive(api.GenerateResponse{Artifacts: []api.Artifact{bad}}); err == nil {
			t.Fatal("unsafe path accepted", name)
		}
	}
	bad := file
	bad.Sha256 = strings.Repeat("0", 64)
	if _, err := archive(api.GenerateResponse{Artifacts: []api.Artifact{bad}}); err == nil {
		t.Fatal("corrupt file accepted")
	}
	bad = file
	bad.Mode = "0777"
	if _, err := archive(api.GenerateResponse{Artifacts: []api.Artifact{bad}}); err == nil {
		t.Fatal("unsafe mode accepted")
	}
	if _, err := archive(api.GenerateResponse{Artifacts: []api.Artifact{file, file}}); err == nil {
		t.Fatal("duplicate path accepted")
	}
	if _, err := archive(api.GenerateResponse{Artifacts: make([]api.Artifact, 10001)}); err == nil {
		t.Fatal("excess files accepted")
	}
}
