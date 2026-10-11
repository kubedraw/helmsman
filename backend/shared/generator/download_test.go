package generator

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDownloadRetriesPartialTransferAndPreservesTargetOnFailure(t *testing.T) {
	bash, e := exec.LookPath("bash")
	if e != nil {
		t.Skip("bash unavailable")
	}
	if e = exec.Command(bash, "-c", "command -v curl >/dev/null").Run(); e != nil {
		t.Skip("curl unavailable")
	}
	data, e := os.ReadFile("templates/common.sh")
	if e != nil {
		t.Fatal(e)
	}
	source := strings.ReplaceAll(string(data), "\r\n", "\n")
	start := strings.Index(source, "download_file()")
	end := strings.Index(source[start:], "\n}\n") + start + 3
	function := source[start:end]
	for _, success := range []bool{true, false} {
		t.Run(map[bool]string{true: "partial_then_success", false: "permanent_failure"}[success], func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				w.Header().Set("Content-Length", "12")
				w.Header().Set("Connection", "close")
				if success && n > 1 {
					_, _ = w.Write([]byte("completefile"))
				} else {
					_, _ = w.Write([]byte("bad"))
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			ca := filepath.Join(dir, "ca.pem")
			target := filepath.Join(dir, "artifact")
			if e = os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(target, []byte("previous-valid"), 0600); e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			script := filepath.Join(dir, "download.sh")
			if e = os.WriteFile(script, []byte("curl() { command curl --cacert \"$TEST_CA\" \"$@\"; }\n"+function+"\ndownload_file \"$1\" \"$2\"\n"), 0600); e != nil {
				t.Fatal(e)
			}
			cmd := exec.CommandContext(ctx, bash, filepath.ToSlash(script), server.URL, filepath.ToSlash(target))
			cmd.Env = append(os.Environ(), "TEST_CA="+filepath.ToSlash(ca))
			output, e := cmd.CombinedOutput()
			if success && e != nil {
				t.Fatalf("download: %v %s", e, output)
			}
			if !success && e == nil {
				t.Fatal("incomplete transfer reported success")
			}
			got, _ := os.ReadFile(target)
			want := "previous-valid"
			if success {
				want = "completefile"
			}
			if string(got) != want {
				t.Fatalf("target=%q want=%q", got, want)
			}
			if calls.Load() < 2 {
				t.Fatal("partial transfer was not retried")
			}
			partial, _ := filepath.Glob(target + ".part.*")
			if len(partial) > 0 {
				t.Fatalf("partial files left: %v", partial)
			}
		})
	}
}
