package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAPTCanReadGeneratedKeyringWithPrivateUmask(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Unix permission behavior requires Linux")
	}
	for _, cmd := range []string{"bash", "gpg"} {
		if _, e := exec.LookPath(cmd); e != nil {
			t.Skip(cmd + " unavailable")
		}
	}
	generated := filesOf(generateFixture(t, graphFixture(t, "single")))
	var preparation string
	for path, file := range generated {
		if strings.HasSuffix(path, "/prepare.sh") {
			preparation = file.Content
			break
		}
	}
	start := strings.Index(preparation, "install -d -m 0755 /etc/apt/keyrings")
	end := strings.Index(preparation[start:], "apt-get update") + start
	if start < 0 || end <= start {
		t.Fatal("apt setup section absent")
	}
	dir := t.TempDir()
	if e := os.MkdirAll(filepath.Join(dir, "sources.list.d"), 0755); e != nil {
		t.Fatal(e)
	}
	script := "set -euo pipefail\numask 077\ndownload_file() { cp \"$KEY_FIXTURE\" \"$2\"; }\n" + strings.ReplaceAll(preparation[start:end], "/etc/apt", dir)
	file := filepath.Join(dir, "setup.sh")
	if e := os.WriteFile(file, []byte(script), 0600); e != nil {
		t.Fatal(e)
	}
	fixture, e := filepath.Abs("testdata/kubernetes-release.asc")
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command("bash", file)
	cmd.Env = append(os.Environ(), "KEY_FIXTURE="+fixture)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("setup: %v %s", e, out)
	}
	key := filepath.Join(dir, "keyrings/helmsman-kubernetes.gpg")
	info, e := os.Stat(key)
	if e != nil {
		t.Fatal(e)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("apt cannot read public key: permissions=%o", info.Mode().Perm())
	}
	if out, e := exec.Command("gpg", "--show-keys", key).CombinedOutput(); e != nil {
		t.Fatalf("invalid keyring: %v %s", e, out)
	}
}
