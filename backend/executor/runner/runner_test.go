package runner

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/executor/remote"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/generator"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"os"
	"strings"
	"testing"
	"time"
)

type memoryStore struct {
	result       jobs.Result
	tasks        map[string]string
	releases     int
	reservations []string
}

func (s *memoryStore) SavedResult(context.Context, *jobs.Claimed) (jobs.Result, error) {
	return s.result, nil
}
func (s *memoryStore) ReserveHosts(_ context.Context, _ *jobs.Claimed, ids []string) error {
	s.reservations = ids
	return nil
}
func (s *memoryStore) ReleaseHosts(context.Context, *jobs.Claimed) error { s.releases++; return nil }
func (s *memoryStore) BeginTask(_ context.Context, _ *jobs.Claimed, id string) error {
	for _, step := range s.result.Bundle.Steps {
		if step.Id == id {
			for _, d := range step.DependsOn {
				if s.tasks[d] != "succeeded" {
					return errors.New("dependency incomplete")
				}
			}
		}
	}
	if s.tasks[id] != "" {
		return errors.New("repeated task")
	}
	s.tasks[id] = "running"
	return nil
}
func (s *memoryStore) FinishTask(_ context.Context, _ *jobs.Claimed, id, status string, exit *int, _ string) error {
	if s.tasks[id] != "running" || status == "succeeded" && (exit == nil || *exit != 0) {
		return errors.New("unconfirmed task")
	}
	s.tasks[id] = status
	return nil
}

type fakeHost struct {
	uploads int
	cleaned bool
	failure string
	join    []byte
	calls   []string
	cancel  context.CancelFunc
}

func (f *fakeHost) Preflight(ctx context.Context, _, _ string) error {
	if f.failure == "preflight" {
		return errors.New("private-fixture")
	}
	if f.failure == "preflight_cancel" {
		f.cancel()
		return ctx.Err()
	}
	return nil
}
func (f *fakeHost) Upload(_ context.Context, _ string, files []remote.File) error {
	f.uploads++
	for _, a := range files {
		if strings.Contains(a.Path, "authority/ca.key") {
			return errors.New("CA private key leaked")
		}
		if a.Path == "state/join.env" && a.Mode != 0600 {
			return errors.New("join file mode")
		}
	}
	return nil
}
func (f *fakeHost) ReadSecret(context.Context, string, string) ([]byte, error) { return f.join, nil }
func (f *fakeHost) CleanupSecrets(context.Context, string) error               { f.cleaned = true; return nil }
func (f *fakeHost) Run(ctx context.Context, _, step, file string, _ []string, emit func(string) error) (remote.Outcome, error) {
	f.calls = append(f.calls, file)
	if f.failure == "lost" {
		return remote.Outcome{Started: true, Stopped: false}, errors.New("lost")
	}
	if f.failure == "cancel" {
		f.cancel()
		return remote.Outcome{Started: true, Stopped: true}, ctx.Err()
	}
	if f.failure == "timeout" {
		<-ctx.Done()
		return remote.Outcome{Started: true, Stopped: true}, ctx.Err()
	}
	zero := 0
	if e := emit("safe command output"); e != nil {
		return remote.Outcome{Started: true, Stopped: true}, e
	}
	return remote.Outcome{Started: true, Stopped: true, ExitCode: &zero}, nil
}
func fixture(t *testing.T) (*Runner, *memoryStore, *jobs.Claimed, map[string]*fakeHost) {
	t.Helper()
	raw, e := os.ReadFile("../../shared/topology/testdata/single.json")
	if e != nil {
		t.Fatal(e)
	}
	var graph api.Topology
	if e = json.Unmarshal(raw, &graph); e != nil {
		t.Fatal(e)
	}
	result := analysis.Analyze(&graph)
	bundle, issues, e := generator.Generate(graph, result)
	if e != nil || len(issues) > 0 {
		t.Fatal(e, issues)
	}
	plan, e := generator.Runtime(bundle)
	if e != nil {
		t.Fatal(e)
	}
	user := uuid.NewString()
	inventory := &remote.Inventory{}
	clients := map[string]*fakeHost{}
	for _, h := range plan.Hosts {
		inventory.Hosts = append(inventory.Hosts, remote.Host{ID: h.Key, GraphIP: h.IP, AllowedUsers: []string{user}, TimeoutSeconds: 60})
		clients[h.IP] = &fakeHost{join: []byte("TOKEN=abcdef.0123456789abcdef\nCA_HASH=sha256:" + strings.Repeat("a", 64) + "\nCERTIFICATE_KEY=\nTOPOLOGY_HASH=" + bundle.TopologyHash + "\n")}
	}
	s := &memoryStore{result: jobs.Result{Analysis: result, Bundle: bundle}, tasks: map[string]string{}}
	r := New(s, inventory)
	r.Connect = func(h remote.Host) (Transport, error) { return clients[h.GraphIP], nil }
	return r, s, &jobs.Claimed{Job: api.Job{ID: uuid.NewString(), UserID: user, Mode: "execution", Phase: "execute", Topology: raw}}, clients
}
func TestCanonicalPlanIsTheOnlyExecutableSource(t *testing.T) {
	r, s, c, _ := fixture(t)
	s.result.Bundle.Artifacts[0].Content += "malicious"
	code, e := r.Process(context.Background(), c, func(string, string, string, string) error { return nil })
	if e == nil || code != "plan_mismatch" || len(s.reservations) != 0 {
		t.Fatal("modified artifact accepted", code, e)
	}
	if r == nil {
		t.Fatal("missing runner")
	}
}
func TestAllHostsPreflightBeforeAnyUpload(t *testing.T) {
	r, s, c, clients := fixture(t)
	clients["10.0.0.21"].failure = "preflight"
	failed := 0
	code, e := r.Process(context.Background(), c, func(kind, message, _, status string) error {
		if kind == "host" && status == "failed" {
			failed++
			if !strings.Contains(message, "worker-02") || !strings.Contains(message, "SSH or preflight command failed") || strings.Contains(message, "private-fixture") {
				t.Errorf("unexpected event: %q", message)
			}
		}
		return nil
	})
	if e == nil || code != "host_preflight_failed" || s.releases != 1 || failed != 1 {
		t.Fatal(code, e)
	}
	for _, h := range clients {
		if h.uploads > 0 || len(h.calls) > 0 {
			t.Fatal("host changed before complete preflight")
		}
	}
}

func TestCancellationDuringPreflightReleasesHostsWithoutUpload(t *testing.T) {
	r, s, c, clients := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clients["10.0.0.21"].failure = "preflight_cancel"
	clients["10.0.0.21"].cancel = cancel
	code, err := r.Process(ctx, c, func(_, _, _, status string) error {
		if status == "failed" {
			t.Error("cancellation reported as host failure")
		}
		return nil
	})
	if code != "cancelled" || !errors.Is(err, jobs.ErrCancelled) || s.releases != 1 {
		t.Fatal(code, err, s.releases)
	}
	for _, h := range clients {
		if h.uploads > 0 || len(h.calls) > 0 {
			t.Fatal("host changed during preflight")
		}
	}
}

func TestPreflightFailureEventMustBePersisted(t *testing.T) {
	r, s, c, clients := fixture(t)
	clients["10.0.0.21"].failure = "preflight"
	storageErr := errors.New("event storage unavailable")
	code, err := r.Process(context.Background(), c, func(_, _, _, status string) error {
		if status == "failed" {
			return storageErr
		}
		return nil
	})
	if code != "event_storage_failed" || !errors.Is(err, storageErr) || s.releases != 1 {
		t.Fatal(code, err, s.releases)
	}
	for _, h := range clients {
		if h.uploads > 0 || len(h.calls) > 0 {
			t.Fatal("host changed after event storage failure")
		}
	}
}
func TestFullExecutionRequiresRealExitStatusesAndTransfersJoinCredentials(t *testing.T) {
	r, s, c, clients := fixture(t)
	code, e := r.Process(context.Background(), c, func(string, string, string, string) error { return nil })
	if e != nil || code != "installed" || s.releases != 1 {
		t.Fatal(code, e)
	}
	for _, step := range s.result.Bundle.Steps {
		if s.tasks[step.Id] != "succeeded" {
			t.Fatal(step.Id)
		}
	}
	for ip, h := range clients {
		if !h.cleaned || h.uploads == 0 {
			t.Fatal(ip, "not cleaned")
		}
	}
	if clients["10.0.0.20"].uploads != 2 {
		t.Fatal("join credentials were not transferred")
	}
}
func TestUnknownRemoteOutcomeRetainsReservationsAndPrivateFiles(t *testing.T) {
	r, s, c, clients := fixture(t)
	clients["10.0.0.10"].failure = "lost"
	code, e := r.Process(context.Background(), c, func(string, string, string, string) error { return nil })
	if !errors.Is(e, jobs.ErrInterrupted) || code != "termination_unconfirmed" || s.releases != 0 {
		t.Fatal(code, e)
	}
	for _, h := range clients {
		if h.cleaned {
			t.Fatal("files removed while command may still use them")
		}
	}
}
func TestConfirmedCancelAndHostTimeout(t *testing.T) {
	for _, failure := range []string{"cancel", "timeout"} {
		t.Run(failure, func(t *testing.T) {
			r, s, c, clients := fixture(t)
			h := clients["10.0.0.10"]
			h.failure = failure
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			h.cancel = cancel
			for i := range r.Inventory.Hosts {
				r.Inventory.Hosts[i].TimeoutSeconds = 1
			}
			started := time.Now()
			code, e := r.Process(ctx, c, func(string, string, string, string) error { return nil })
			if e == nil || s.releases != 1 || !h.cleaned {
				t.Fatal(code, e)
			}
			if failure == "cancel" && !errors.Is(e, jobs.ErrCancelled) {
				t.Fatal(e)
			}
			if failure == "timeout" && (code != "host_timeout_terminated" || time.Since(started) > 5*time.Second) {
				t.Fatal(code, e)
			}
		})
	}
}
func TestLogQuotaDoesNotInventFailureOrPreventCompletion(t *testing.T) {
	r, s, c, _ := fixture(t)
	logs, warnings := 0, 0
	code, e := r.Process(context.Background(), c, func(kind, _, _, _ string) error {
		if kind == "log" {
			logs++
			return jobs.ErrLogLimit
		}
		if kind == "warning" {
			warnings++
		}
		return nil
	})
	if e != nil || code != "installed" || logs != 1 || warnings != 1 || s.releases != 1 {
		t.Fatal(code, e, logs, warnings)
	}
}
func TestJoinCredentialParserRejectsStaleDuplicateAndExtraFields(t *testing.T) {
	hash := strings.Repeat("b", 64)
	good := "TOKEN=abcdef.0123456789abcdef\nCA_HASH=sha256:" + strings.Repeat("a", 64) + "\nCERTIFICATE_KEY=\nTOPOLOGY_HASH=" + hash + "\n"
	for _, raw := range []string{good + "CERTIFICATE_KEY=\n", good + "EXTRA=secret\n", strings.Replace(good, hash, strings.Repeat("c", 64), 1), strings.Replace(good, "abcdef.0123456789abcdef", "invalid", 1)} {
		if _, e := JoinCredentials([]byte(raw), hash); e == nil {
			t.Fatal("invalid credentials accepted")
		}
	}
	if _, e := JoinCredentials([]byte(good), hash); e != nil {
		t.Fatal(e)
	}
}
