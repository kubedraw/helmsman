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
	for _, command := range []string{"bash", "gpg"} {
		if _, err := exec.LookPath(command); err != nil {
			t.Fatalf("%s is required for the Linux APT-keyring test: %v", command, err)
		}
	}
	for _, cri := range []string{"containerd", "cri-o"} {
		t.Run(cri, func(t *testing.T) {
			graph := graphFixture(t, "single")
			for i := range graph.Nodes {
				if graph.Nodes[i].Type == "control-plane" || graph.Nodes[i].Type == "worker" {
					graph.Nodes[i].Properties["cri"] = cri
				}
			}
			response := generateFixture(t, graph)
			plan, err := Runtime(response)
			if err != nil {
				t.Fatal(err)
			}
			generated := filesOf(response)
			checked := 0
			for _, host := range plan.Hosts {
				if host.Kind != "control-plane" && host.Kind != "worker" {
					continue
				}
				checked++
				t.Run(host.Key, func(t *testing.T) {
					path := "hosts/" + host.Key + "/prepare.sh"
					file, ok := generated[path]
					if !ok {
						t.Fatalf("Kubernetes host preparation script missing: %s", path)
					}
					preparation := file.Content
					start := strings.Index(preparation, "install -d -m 0755 /etc/apt/keyrings")
					if start < 0 {
						t.Fatalf("APT-keyring setup start missing in %s", path)
					}
					end := strings.Index(preparation[start:], "\napt-get update\n")
					if end < 0 {
						t.Fatalf("APT-keyring setup end missing in %s", path)
					}
					testAPTKeyringPermissions(t, preparation[start:start+end], cri)
				})
			}
			if checked == 0 {
				t.Fatal("fixture has no Kubernetes hosts to check")
			}
		})
	}
}

func testAPTKeyringPermissions(t *testing.T, setup, cri string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sources.list.d"), 0755); err != nil {
		t.Fatal(err)
	}
	script := "set -euo pipefail\numask 077\ndownload_file() { cp \"$KEY_FIXTURE\" \"$2\"; }\n" +
		strings.ReplaceAll(setup, "/etc/apt", dir) + "\n"
	file := filepath.Join(dir, "setup.sh")
	if err := os.WriteFile(file, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	fixture, err := filepath.Abs("testdata/kubernetes-release.asc")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", file)
	command.Env = append(os.Environ(), "KEY_FIXTURE="+fixture)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("setup: %v %s", err, output)
	}
	info, err := os.Stat(filepath.Join(dir, "keyrings"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0755 {
		t.Fatalf("APT cannot traverse keyring directory: permissions=%o", info.Mode().Perm())
	}
	keys := []string{"kubernetes"}
	if cri == "cri-o" {
		keys = append(keys, "crio")
	}
	for _, name := range keys {
		key := filepath.Join(dir, "keyrings", "helmsman-"+name+".gpg")
		info, err := os.Stat(key)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0644 {
			t.Fatalf("APT cannot read %s key: permissions=%o", name, info.Mode().Perm())
		}
		if output, err := exec.Command("gpg", "--show-keys", key).CombinedOutput(); err != nil {
			t.Fatalf("invalid %s keyring: %v %s", name, err, output)
		}
	}
}
