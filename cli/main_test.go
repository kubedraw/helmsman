package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestURLAndCredentialPolicy(t *testing.T) {
	for _, base := range []string{"http://remote.example/api/v1", "file:///tmp", "https://user:secret@example.com", "https://example.com?token=secret"} {
		if _, e := NewClient(base, "secret"); e == nil {
			t.Fatal(base)
		}
	}
	if _, e := NewClient("https://example.com/api/v1", ""); e == nil {
		t.Fatal("empty token accepted")
	}
	if _, e := NewClient("http://127.0.0.1:8000/api/v1", "hm_test"); e != nil {
		t.Fatal(e)
	}
}
func TestEventsReplayGapAndPartial(t *testing.T) {
	cursor := int64(0)
	count := 0
	frame := "id: 1\r\nevent: job\r\ndata: {\"sequence\":1,\"kind\":\"log\",\"message\":\"привет\",\"status\":\"running\",\"created_at\":\"2026-10-10T00:00:00Z\"}\r\n\r\n"
	if e := readEvents(strings.NewReader(": heartbeat\n\n"+frame+frame), &cursor, func(api.JobEvent) error { count++; return nil }); e != nil || count != 1 || cursor != 1 {
		t.Fatal(e, count, cursor)
	}
	if e := readEvents(strings.NewReader(strings.ReplaceAll(frame, "1", "3")), &cursor, func(api.JobEvent) error { return nil }); e == nil {
		t.Fatal("sequence gap accepted")
	}
	cursor = 0
	if e := readEvents(strings.NewReader(strings.TrimSuffix(frame, "\r\n")), &cursor, func(api.JobEvent) error { return nil }); e == nil {
		t.Fatal("truncated frame accepted")
	}
}
func TestDownloadsVerifyHashAndPreserveExistingFiles(t *testing.T) {
	corrupt := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("missing credential")
		}
		content := "#!/bin/bash\nprintf 'готово\\n'\n"
		sum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
		if corrupt {
			sum = strings.Repeat("0", 64)
		}
		w.Header().Set("X-Artifact-SHA256", sum)
		if _, err := fmt.Fprint(w, content); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	c, e := NewClient(server.URL, "secret")
	if e != nil {
		t.Fatal(e)
	}
	destination := filepath.Join(t.TempDir(), "artifact.sh")
	if e = c.Download(context.Background(), "/artifact", destination, true); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(destination)
	if e = c.Download(context.Background(), "/artifact", destination, true); e == nil {
		t.Fatal("existing file overwritten")
	}
	after, _ := os.ReadFile(destination)
	if !bytes.Equal(before, after) {
		t.Fatal("existing file changed")
	}
	corrupt = true
	bad := filepath.Join(t.TempDir(), "bad.sh")
	if e = c.Download(context.Background(), "/artifact", bad, true); e == nil {
		t.Fatal("corrupt download accepted")
	}
	if _, e = os.Stat(bad); !os.IsNotExist(e) {
		t.Fatal("partial file retained")
	}
}
func TestRunUsesCanonicalRevisionAndWatchReportsFailed(t *testing.T) {
	id := "6e266cee-fde5-45c7-8e2d-4b1fdcce1b89"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /jobs":
			var req api.CreateJobRequest
			if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
				t.Fatal(e)
			}
			if req.GraphRevision != 7 || req.ProjectID != id || req.Mode != "simulation" {
				t.Error("incorrect DTO", req)
			}
			if err := json.NewEncoder(w).Encode(map[string]string{"id": id}); err != nil {
				t.Error(err)
			}
		case "GET /jobs/" + id:
			if err := json.NewEncoder(w).Encode(api.Job{ID: id, Status: "failed", ResultCode: "timeout"}); err != nil {
				t.Error(err)
			}
		case "GET /jobs/" + id + "/events":
			if _, err := fmt.Fprint(w, "id: 1\ndata: {\"sequence\":1,\"kind\":\"status\",\"message\":\"failed\",\"status\":\"failed\",\"created_at\":\"2026-10-10T00:00:00Z\"}\n\n"); err != nil {
				t.Error(err)
			}
		default:
			http.Error(w, "missing", 404)
		}
	}))
	defer server.Close()
	c, _ := NewClient(server.URL, "secret")
	var out bytes.Buffer
	if e := run(context.Background(), c, []string{"simulate", id, "7"}, &out); e != nil {
		t.Fatal(e)
	}
	if e := c.Watch(context.Background(), id, &out); e == nil || !strings.Contains(e.Error(), "timeout") {
		t.Fatal("failed job appeared successful", e)
	}
	if !strings.Contains(out.String(), `"status":"failed"`) {
		t.Fatal(out.String())
	}
}
