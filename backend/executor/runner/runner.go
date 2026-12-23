package runner

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"github.com/kubedraw/helmsman/backend/executor/remote"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/catalog"
	"github.com/kubedraw/helmsman/backend/shared/generator"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Store interface {
	SavedResult(context.Context, *jobs.Claimed) (jobs.Result, error)
	ReserveHosts(context.Context, *jobs.Claimed, []string) error
	ReleaseHosts(context.Context, *jobs.Claimed) error
	BeginTask(context.Context, *jobs.Claimed, string) error
	FinishTask(context.Context, *jobs.Claimed, string, string, *int, string) error
}
type Transport interface {
	Preflight(context.Context, string, string) error
	Upload(context.Context, string, []remote.File) error
	Run(context.Context, string, string, string, []string, func(string) error) (remote.Outcome, error)
	ReadSecret(context.Context, string, string) ([]byte, error)
	CleanupSecrets(context.Context, string) error
}
type Runner struct {
	Store     Store
	Inventory *remote.Inventory
	Connect   func(remote.Host) (Transport, error)
}

func New(store Store, inventory *remote.Inventory) *Runner {
	return &Runner{Store: store, Inventory: inventory, Connect: func(h remote.Host) (Transport, error) { return remote.NewClient(h, inventory.KnownHostsFile) }}
}
func ValidateBundle(graph api.Topology, bundle api.GenerateResponse) (generator.RuntimePlan, error) {
	result := analysis.Analyze(&graph)
	if !result.Valid {
		return generator.RuntimePlan{}, errors.New("captured topology is invalid")
	}
	expected, issues, e := generator.Generate(graph, result)
	if e != nil || len(issues) > 0 {
		return generator.RuntimePlan{}, errors.New("captured settings are invalid")
	}
	a, _ := json.Marshal(expected)
	b, _ := json.Marshal(bundle)
	if string(a) != string(b) {
		return generator.RuntimePlan{}, errors.New("saved plan differs from the current canonical generator; start a new job")
	}
	return generator.Runtime(bundle)
}

var tokenPattern = regexp.MustCompile(`^[a-z0-9]{6}\.[a-z0-9]{16}$`)
var hexPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func JoinCredentials(raw []byte, hash string) ([]string, error) {
	if len(raw) > 4096 {
		return nil, errors.New("join credential file too large")
	}
	fields := map[string]string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || seen[key] {
			return nil, errors.New("invalid join credential fields")
		}
		switch key {
		case "TOKEN", "CA_HASH", "CERTIFICATE_KEY", "TOPOLOGY_HASH":
		default:
			return nil, errors.New("unknown join credential field")
		}
		seen[key] = true
		fields[key] = value
	}
	if len(fields) != 4 || fields["TOPOLOGY_HASH"] != hash || !tokenPattern.MatchString(fields["TOKEN"]) || !strings.HasPrefix(fields["CA_HASH"], "sha256:") || !hexPattern.MatchString(strings.TrimPrefix(fields["CA_HASH"], "sha256:")) || (fields["CERTIFICATE_KEY"] != "" && !hexPattern.MatchString(fields["CERTIFICATE_KEY"])) {
		return nil, errors.New("join credentials do not match the captured topology")
	}
	return []string{fields["TOKEN"], fields["CA_HASH"], fields["CERTIFICATE_KEY"]}, nil
}
func manualTLS(plan generator.RuntimePlan, inventory *remote.Inventory) ([]remote.File, error) {
	if plan.ManualTLSDomain == "" {
		return nil, nil
	}
	read := func(name string) ([]byte, error) {
		p := inventory.SecretFiles[name]
		if p == "" {
			return nil, errors.New("manual ingress TLS is not configured in inventory")
		}
		raw, e := os.ReadFile(p)
		if e != nil || len(raw) > 64<<10 {
			return nil, errors.New("cannot read manual ingress TLS")
		}
		return raw, nil
	}
	cert, e := read("ingress/tls.crt")
	if e != nil {
		return nil, e
	}
	key, e := read("ingress/tls.key")
	if e != nil {
		return nil, e
	}
	pair, e := tls.X509KeyPair(cert, key)
	if e != nil {
		return nil, errors.New("invalid ingress certificate pair")
	}
	leaf, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil || leaf.VerifyHostname(plan.ManualTLSDomain) != nil || time.Now().Before(leaf.NotBefore) || time.Until(leaf.NotAfter) < 24*time.Hour {
		return nil, errors.New("ingress certificate domain or validity mismatch")
	}
	return []remote.File{{Path: "secrets/ingress/tls.crt", Content: cert, Mode: 0644}, {Path: "secrets/ingress/tls.key", Content: key, Mode: 0600}}, nil
}
func (r *Runner) Process(ctx context.Context, c *jobs.Claimed, emit func(string, string, string, string) error) (code string, err error) {
	if c.Job.Mode != "execution" || c.Job.Phase != "execute" {
		return "invalid_phase", errors.New("execution phase required")
	}
	result, e := r.Store.SavedResult(ctx, c)
	if e != nil {
		return "plan_unavailable", e
	}
	var graph api.Topology
	if e = json.Unmarshal(c.Job.Topology, &graph); e != nil {
		return "invalid_graph", e
	}
	plan, e := ValidateBundle(graph, result.Bundle)
	if e != nil {
		return "plan_mismatch", e
	}
	team := ""
	if c.Job.TeamID != nil {
		team = *c.Job.TeamID
	}
	clients := map[string]Transport{}
	hosts := map[string]remote.Host{}
	ids := []string{}
	dirs := map[string]string{}
	for _, n := range graph.Nodes {
		if n.Type == "etcd" {
			dirs[n.ID] = n.Properties["dataDir"]
			if dirs[n.ID] == "" {
				dirs[n.ID] = catalog.DefaultProperty(n.Type, "dataDir")
			}
		}
	}
	for _, h := range plan.Hosts {
		host, e := r.Inventory.Find(h.IP, c.Job.UserID, team)
		if e != nil {
			return "host_not_authorized", e
		}
		if h.FailureDomain != "" && h.FailureDomain != host.FailureDomain {
			return "failure_domain_mismatch", errors.New("inventory failure domain differs from topology")
		}
		client, e := r.Connect(host)
		if e != nil {
			return "host_configuration_invalid", e
		}
		clients[h.IP] = client
		hosts[h.IP] = host
		ids = append(ids, host.ID)
	}
	if e = r.Store.ReserveHosts(ctx, c, ids); e != nil {
		return "host_reserved", e
	}
	confirmed := true
	uploaded := map[string]bool{}
	defer func() {
		if !confirmed {
			return
		}
		var cleanup sync.WaitGroup
		var cleanupMu sync.Mutex
		for _, h := range plan.Hosts {
			if !uploaded[h.IP] {
				continue
			}
			cleanup.Add(1)
			go func(h generator.RuntimeHost) {
				defer cleanup.Done()
				end, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				e := clients[h.IP].CleanupSecrets(end, c.Job.ID)
				cancel()
				if e != nil {
					cleanupMu.Lock()
					confirmed = false
					code = "secret_cleanup_unconfirmed"
					err = jobs.ErrInterrupted
					cleanupMu.Unlock()
				}
			}(h)
		}
		cleanup.Wait()
		if confirmed {
			end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if e := r.Store.ReleaseHosts(end, c); e != nil {
				code = "reservation_release_failed"
				err = jobs.ErrInterrupted
			}
		}
	}()
	for _, h := range plan.Hosts {
		preflight, cancel := context.WithTimeout(ctx, 90*time.Second)
		e = clients[h.IP].Preflight(preflight, h.IP, dirs[h.NodeID])
		preflightErr := preflight.Err()
		cancel()
		if ctx.Err() != nil {
			return "cancelled", jobs.ErrCancelled
		}
		if e != nil {
			reason := remote.PreflightFailureReason(e)
			if errors.Is(preflightErr, context.DeadlineExceeded) {
				reason = "host preflight timed out"
			}
			if emitErr := emit("host", "Host preflight failed: "+h.Name+" — "+reason, "", "failed"); emitErr != nil {
				return "event_storage_failed", emitErr
			}
			return "host_preflight_failed", e
		}
		if e = emit("host", "Host identity, operating system and empty installation verified: "+h.Name, "", "verified"); e != nil {
			return "event_storage_failed", e
		}
	}
	private, known, e := generator.RuntimeSecrets(plan)
	if e != nil {
		return "pki_failed", e
	}
	tlsFiles, e := manualTLS(plan, r.Inventory)
	if e != nil {
		return "manual_tls_missing", e
	}
	public := []remote.File{}
	for _, a := range result.Bundle.Artifacts {
		mode := int64(0644)
		if a.Mode == "0600" {
			mode = 0600
		}
		if a.Mode == "0700" {
			mode = 0700
		}
		public = append(public, remote.File{Path: a.Path, Content: []byte(a.Content), Mode: mode})
	}
	for _, h := range plan.Hosts {
		if e = ctx.Err(); e != nil {
			return "cancelled", jobs.ErrCancelled
		}
		files := append([]remote.File{}, public...)
		for _, p := range private[h.IP] {
			files = append(files, remote.File{Path: p.Path, Content: p.Content, Mode: p.Mode})
		}
		if h.IP == plan.BootstrapIP {
			files = append(files, tlsFiles...)
		}
		uploaded[h.IP] = true
		upload, cancel := context.WithTimeout(ctx, 90*time.Second)
		e = clients[h.IP].Upload(upload, c.Job.ID, files)
		cancel()
		if e != nil {
			if ctx.Err() != nil {
				return "cancelled", jobs.ErrCancelled
			}
			return "artifact_transfer_failed", e
		}
	}
	var join []byte
	var logMu sync.Mutex
	logLimited := false
	finish := func(step, status string, exit *int, message string) error {
		end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return r.Store.FinishTask(end, c, step, status, exit, message)
	}
	for _, step := range result.Bundle.Steps {
		if ctx.Err() != nil {
			return "cancelled", jobs.ErrCancelled
		}
		if e = r.Store.BeginTask(ctx, c, step.Id); e != nil {
			if errors.Is(e, context.Canceled) {
				return "cancelled", jobs.ErrCancelled
			}
			return "task_start_failed", e
		}
		if step.Scope == "operator" {
			zero := 0
			if e = finish(step.Id, "succeeded", &zero, "Runtime leaf certificates and passwords generated in memory"); e != nil {
				return "task_storage_failed", e
			}
			continue
		}
		client := clients[step.Host]
		if client == nil {
			return "invalid_task_host", errors.New("task target is absent from canonical host plan")
		}
		task, cancel := context.WithTimeout(ctx, hosts[step.Host].Timeout())
		if strings.HasSuffix(step.ArtifactPath, "/join.sh") {
			if len(join) == 0 {
				cancel()
				_ = finish(step.Id, "failed", nil, "Bootstrap did not supply fresh join credentials")
				return "join_credentials_missing", errors.New("fresh join credentials missing")
			}
			if e = client.Upload(task, c.Job.ID, []remote.File{{Path: "state/join.env", Content: join, Mode: 0600}}); e != nil {
				cancel()
				_ = finish(step.Id, "failed", nil, "Join credential transfer failed")
				return "join_transfer_failed", e
			}
		}
		outcome, runErr := client.Run(task, c.Job.ID, step.Id, step.ArtifactPath, known, func(line string) error {
			logMu.Lock()
			defer logMu.Unlock()
			if logLimited {
				return nil
			}
			e := emit("log", line, step.Id, "running")
			if errors.Is(e, jobs.ErrLogLimit) {
				logLimited = true
				return emit("warning", "Log quota reached; further command output omitted", step.Id, "running")
			}
			return e
		})
		taskCause := task.Err()
		cancel()
		if !outcome.Stopped {
			confirmed = false
			_ = finish(step.Id, "interrupted", outcome.ExitCode, "Remote termination could not be confirmed; host reservation retained")
			return "termination_unconfirmed", jobs.ErrInterrupted
		}
		if runErr != nil {
			status := "failed"
			message := "Remote command failed"
			if ctx.Err() != nil {
				status = "cancelled"
				message = "Remote process group stopped after cancellation"
			} else if taskCause == context.DeadlineExceeded {
				message = "Host task deadline exceeded; process group stopped"
			}
			if e = finish(step.Id, status, outcome.ExitCode, message); e != nil {
				return "task_storage_failed", e
			}
			if ctx.Err() != nil {
				return "cancelled", jobs.ErrCancelled
			}
			if taskCause == context.DeadlineExceeded {
				return "host_timeout_terminated", runErr
			}
			return "remote_command_failed", runErr
		}
		if outcome.ExitCode == nil || *outcome.ExitCode != 0 {
			confirmed = false
			_ = finish(step.Id, "interrupted", nil, "Remote exit status missing")
			return "exit_unconfirmed", jobs.ErrInterrupted
		}
		if strings.HasSuffix(step.ArtifactPath, "/init.sh") {
			join, e = client.ReadSecret(ctx, c.Job.ID, "state/join.env")
			if e != nil {
				_ = finish(step.Id, "failed", outcome.ExitCode, "Cannot retrieve fresh join credentials")
				return "join_read_failed", e
			}
			values, e := JoinCredentials(join, plan.TopologyHash)
			if e != nil {
				_ = finish(step.Id, "failed", outcome.ExitCode, "Invalid bootstrap credential file")
				return "join_invalid", e
			}
			known = append(known, values...)
		}
		if e = finish(step.Id, "succeeded", outcome.ExitCode, "Remote command exited with status 0"); e != nil {
			return "task_storage_failed", e
		}
	}
	return "installed", nil
}
