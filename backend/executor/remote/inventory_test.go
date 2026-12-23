package remote

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeInventory(t *testing.T, value Inventory) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "inventory.json")
	b, _ := json.Marshal(value)
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	return p
}
func TestInventoryRequiresTrustedUniqueHostsAndCurrentGrants(t *testing.T) {
	h := Host{ID: "lab-cp", GraphIP: "10.88.0.10", Address: "127.0.0.1", Port: 2222, User: "helmsman", KeyFile: "key", HostKeySHA256: "SHA256:" + strings.Repeat("a", 43), FailureDomain: "lab-cp", AllowDevelopment: true}
	cfg := Inventory{KnownHostsFile: "known_hosts", Hosts: []Host{h}}
	inv, e := LoadInventory(writeInventory(t, cfg), "development")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = inv.Find(h.GraphIP, "", ""); e != nil {
		t.Fatal(e)
	}
	if _, e = inv.Find("10.88.0.99", "", ""); e == nil {
		t.Fatal("arbitrary target accepted")
	}
	if _, e = LoadInventory(writeInventory(t, cfg), "production"); e == nil {
		t.Fatal("development grant accepted in production")
	}
	for _, change := range []func(*Host){func(h *Host) { h.Address = "untrusted.example" }, func(h *Host) { h.GraphIP = "example.com" }, func(h *Host) { h.HostKeySHA256 = "" }, func(h *Host) { h.User = "root;echo" }, func(h *Host) { h.TimeoutSeconds = 7201 }} {
		modified := h
		change(&modified)
		if _, e = LoadInventory(writeInventory(t, Inventory{KnownHostsFile: "known", Hosts: []Host{modified}}), "development"); e == nil {
			t.Fatal("invalid host accepted")
		}
	}
	second := h
	second.ID = "other"
	second.GraphIP = "10.88.0.11"
	second.Port = 2223
	if _, e = LoadInventory(writeInventory(t, Inventory{KnownHostsFile: "known", Hosts: []Host{h, second}}), "development"); e == nil {
		t.Fatal("cloned host key accepted")
	}
	h.AllowDevelopment = false
	h.AllowedTeams = []string{"7c66dbe1-e101-44a2-8f7d-7857a44969a1"}
	inv, e = LoadInventory(writeInventory(t, Inventory{KnownHostsFile: "known", Hosts: []Host{h}}), "production")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = inv.Find(h.GraphIP, "", "foreign"); e == nil {
		t.Fatal("foreign team accepted")
	}
	if _, e = inv.Find(h.GraphIP, "", h.AllowedTeams[0]); e != nil {
		t.Fatal(e)
	}
}
func TestArtifactPathsCannotEscapeOwnedJobDirectory(t *testing.T) {
	for _, name := range []string{"../secret", "/etc/passwd", "a/../../b", "a\\b", "a//b", "a/./b", "name'bad", "x\nbad", ".", ".."} {
		if ValidPath(name) {
			t.Fatal(name)
		}
	}
	if !ValidPath("hosts/cp-1/init.sh") {
		t.Fatal("valid canonical path rejected")
	}
}

func TestCanonicalJobIDForEveryWorkspaceOperation(t *testing.T) {
	const canonical = "00000000-0000-4000-8000-0000000000ab"
	for _, value := range []string{canonical, "00000000-0000-4000-8000-0000000000AB", "{00000000-0000-4000-8000-0000000000ab}"} {
		actual, err := canonicalJobID(value)
		if err != nil || actual != canonical {
			t.Fatalf("job ID was not canonicalized: %q, %v", actual, err)
		}
	}
	for _, value := range []string{"", "../outside", "00000000-0000-0000-0000-000000000000"} {
		if _, err := canonicalJobID(value); err == nil {
			t.Fatalf("unsafe job ID accepted: %q", value)
		}
	}
}
