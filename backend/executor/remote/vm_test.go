package remote

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIsolatedVMExecutionAndConfirmedCancellation(t *testing.T) {
	filename := os.Getenv("HELMSMAN_TEST_VM_INVENTORY")
	if filename == "" {
		t.Skip("isolated VM inventory is not configured")
	}
	inventory, e := LoadInventory(filename, "development")
	if e != nil {
		t.Fatal(e)
	}
	client, e := NewClient(inventory.Hosts[0], inventory.KnownHostsFile)
	if e != nil {
		t.Fatal(e)
	}
	id := uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	files := []File{{Path: "tests/success.sh", Mode: 0700, Content: []byte("#!/bin/bash\nprintf 'ready\\nabcdef.0123456789abcdef\\n'\n")}, {Path: "tests/slow.sh", Mode: 0700, Content: []byte("#!/bin/bash\nprintf 'started\\n'\nsleep 120 &\nwait\n")}, {Path: "secrets/test.env", Mode: 0600, Content: []byte("private-fixture")}}
	if e = client.Upload(ctx, id, files); e != nil {
		t.Fatal(e)
	}
	secret, e := client.ReadSecret(ctx, id, "secrets/test.env")
	if e != nil || string(secret) != "private-fixture" {
		t.Fatal("private transfer failed", e)
	}
	var mu sync.Mutex
	var logs []string
	outcome, e := client.Run(ctx, id, "success", "tests/success.sh", nil, func(line string) error { mu.Lock(); defer mu.Unlock(); logs = append(logs, line); return nil })
	if e != nil || !outcome.Stopped || outcome.ExitCode == nil || *outcome.ExitCode != 0 {
		t.Fatal(outcome, e)
	}
	mu.Lock()
	joined := strings.Join(logs, "\n")
	mu.Unlock()
	if strings.Contains(joined, "abcdef.0123456789abcdef") || !strings.Contains(joined, "ready") {
		t.Fatal("stream redaction failed")
	}
	task, stop := context.WithCancel(ctx)
	started := make(chan struct{}, 1)
	type result struct {
		o Outcome
		e error
	}
	done := make(chan result, 1)
	go func() {
		o, e := client.Run(task, id, "cancel", "tests/slow.sh", nil, func(line string) error {
			if strings.Contains(line, "started") {
				select {
				case started <- struct{}{}:
				default:
				}
			}
			return nil
		})
		done <- result{o, e}
	}()
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		stop()
		t.Fatal("remote task never started")
	}
	stop()
	select {
	case r := <-done:
		if r.e == nil || !r.o.Stopped {
			t.Fatal("cancellation unconfirmed", r)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("remote cancellation timed out")
	}
	check, checkCancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer checkCancel()
	if !client.Stop(check, id, "cancel") {
		t.Fatal("remote group is still active")
	}
	if e = client.CleanupSecrets(check, id); e != nil {
		t.Fatal(e)
	}
	if _, e = client.ReadSecret(check, id, "secrets/test.env"); e == nil {
		t.Fatal("runtime secret was left on host")
	}
	expired, expiryCancel := context.WithTimeout(ctx, 30*time.Second)
	defer expiryCancel()
	timeoutStarted := false
	outcome, e = client.Run(expired, id, "timeout", "tests/slow.sh", nil, func(line string) error {
		if strings.Contains(line, "started") {
			timeoutStarted = true
		}
		return nil
	})
	if !timeoutStarted || e == nil || !outcome.Stopped || (!errors.Is(expired.Err(), context.DeadlineExceeded)) {
		t.Fatal("timeout did not terminate remote group", outcome, e)
	}
}
