package remote

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/netx"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"io"
	"net"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed control/*.sh
var controls embed.FS

type Client struct {
	Host     Host
	signer   ssh.Signer
	callback ssh.HostKeyCallback
}
type File struct {
	Path    string
	Content []byte
	Mode    int64
}
type Outcome struct {
	Started, Stopped bool
	ExitCode         *int
	Cause            string
}

var safePath = regexp.MustCompile(`^[a-zA-Z0-9_.-]+(?:/[a-zA-Z0-9_.-]+)*$`)

func itoa(n int) string { return strconv.Itoa(n) }
func ValidPath(name string) bool {
	return len(name) <= 300 && safePath.MatchString(name) && path.Clean(name) == name && !strings.HasPrefix(name, "/") && name != "." && name != ".." && !strings.HasPrefix(name, "../")
}
func NewClient(host Host, trust string) (*Client, error) {
	key, e := os.ReadFile(host.KeyFile)
	if e != nil || len(key) > 64<<10 {
		return nil, errors.New("cannot read private SSH key")
	}
	var signer ssh.Signer
	if host.KeyPassphraseFile != "" {
		phrase, e := os.ReadFile(host.KeyPassphraseFile)
		if e != nil {
			return nil, errors.New("cannot read SSH passphrase")
		}
		signer, e = ssh.ParsePrivateKeyWithPassphrase(key, bytes.TrimSpace(phrase))
		if e != nil {
			return nil, errors.New("invalid encrypted SSH key")
		}
	} else {
		signer, e = ssh.ParsePrivateKey(key)
		if e != nil {
			return nil, errors.New("invalid SSH key")
		}
	}
	verify, e := knownhosts.New(trust)
	if e != nil {
		return nil, errors.New("invalid trusted SSH host keys")
	}
	callback := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if e := verify(hostname, remote, key); e != nil {
			return errors.New("SSH host key is not trusted")
		}
		fingerprintKey := key
		if certificate, ok := key.(*ssh.Certificate); ok {
			fingerprintKey = certificate.Key
		}
		if ssh.FingerprintSHA256(fingerprintKey) != host.HostKeySHA256 {
			return errors.New("SSH host fingerprint mismatch")
		}
		return nil
	}
	return &Client{Host: host, signer: signer, callback: callback}, nil
}
func (c *Client) connect(ctx context.Context) (*ssh.Client, error) {
	address := net.JoinHostPort(c.Host.Address, itoa(c.Host.Port))
	transport, e := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", address)
	if e != nil {
		return nil, errors.New("SSH connection failed")
	}
	stop := context.AfterFunc(ctx, func() { cleanup.Close(transport) })
	deadline := time.Now().Add(10 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if e := netx.SetDeadline(transport, deadline); e != nil {
		stop()
		return nil, e
	}
	connection, channels, requests, e := ssh.NewClientConn(transport, address, &ssh.ClientConfig{User: c.Host.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(c.signer)}, HostKeyCallback: c.callback})
	stop()
	if e != nil {
		cleanup.Close(transport)
		return nil, errors.New("SSH handshake failed")
	}
	if e := netx.SetDeadline(transport, time.Time{}); e != nil {
		return nil, e
	}
	return ssh.NewClient(connection, channels, requests), nil
}
func canonicalJobID(id string) (string, error) {
	parsed, e := uuid.Parse(id)
	if e != nil || parsed == uuid.Nil {
		return "", errors.New("invalid job ID")
	}
	return parsed.String(), nil
}
func quote(s string) string      { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func stepKey(step string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(step))) }

func controlScript(name string) ([]byte, error) {
	workspace, err := controls.ReadFile("control/workspace.sh")
	if err != nil {
		return nil, err
	}
	script, err := controls.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return append(append(workspace, '\n'), script...), nil
}

type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, ErrOutputLimit
	}
	return b.Buffer.Write(p)
}
func (c *Client) small(ctx context.Context, command string, input io.Reader, limit int) ([]byte, error) {
	connection, e := c.connect(ctx)
	if e != nil {
		return nil, e
	}
	defer cleanup.Close(connection)
	stop := context.AfterFunc(ctx, func() { cleanup.Close(connection) })
	defer stop()
	session, e := connection.NewSession()
	if e != nil {
		return nil, errors.New("SSH session failed")
	}
	defer cleanup.Close(session)
	output := &limitedBuffer{limit: limit}
	session.Stdout = output
	session.Stderr = io.Discard
	session.Stdin = input
	if e = session.Run(command); e != nil {
		return nil, errors.New("SSH administrative operation failed")
	}
	return output.Bytes(), nil
}

func (c *Client) workspaceOperation(ctx context.Context, filename, id string, input io.Reader, limit int, arguments ...string) ([]byte, error) {
	job, err := canonicalJobID(id)
	if err != nil {
		return nil, err
	}
	script, err := controlScript(filename)
	if err != nil {
		return nil, err
	}
	command := "sudo -n /bin/bash -c " + quote(string(script)) + " helmsman " + quote(job)
	for _, argument := range arguments {
		command += " " + quote(argument)
	}
	return c.small(ctx, command, input, limit)
}

func (c *Client) Upload(ctx context.Context, id string, files []File) error {
	if _, err := canonicalJobID(id); err != nil {
		return err
	}
	var e error
	var buffer bytes.Buffer
	archive := tar.NewWriter(&buffer)
	total := 0
	seen := map[string]bool{}
	for _, file := range files {
		if !ValidPath(file.Path) || seen[file.Path] || (file.Mode != 0600 && file.Mode != 0644 && file.Mode != 0700) {
			return errors.New("unsafe upload artifact")
		}
		seen[file.Path] = true
		total += len(file.Content)
		if total > 32<<20 {
			return errors.New("upload quota exceeded")
		}
		if e = archive.WriteHeader(&tar.Header{Name: file.Path, Mode: file.Mode, Size: int64(len(file.Content)), Typeflag: tar.TypeReg}); e != nil {
			return e
		}
		if _, e = archive.Write(file.Content); e != nil {
			return e
		}
	}
	if e = archive.Close(); e != nil {
		return e
	}
	_, e = c.workspaceOperation(ctx, "control/upload.sh", id, bytes.NewReader(buffer.Bytes()), 1024)
	return e
}
func (c *Client) ReadSecret(ctx context.Context, id, name string) ([]byte, error) {
	if !ValidPath(name) || (!strings.HasPrefix(name, "secrets/") && name != "state/join.env") {
		return nil, errors.New("unsafe secret path")
	}
	return c.workspaceOperation(ctx, "control/read-secret.sh", id, nil, 64<<10, name)
}
func (c *Client) CleanupSecrets(ctx context.Context, id string) error {
	_, e := c.workspaceOperation(ctx, "control/cleanup-secrets.sh", id, nil, 1024)
	return e
}

type stopConfirmation struct {
	stopped  bool
	exitCode *int
}

func parseStopConfirmation(output []byte) stopConfirmation {
	value := strings.TrimSpace(string(output))
	if value == "STOPPED" {
		return stopConfirmation{stopped: true}
	}
	marker, number, ok := strings.Cut(value, " ")
	if !ok || marker != "STOPPED" {
		return stopConfirmation{}
	}
	code, err := strconv.Atoi(number)
	if err != nil || code < 0 || code > 255 || strconv.Itoa(code) != number {
		return stopConfirmation{}
	}
	return stopConfirmation{stopped: true, exitCode: &code}
}

func (c *Client) confirmStop(ctx context.Context, id, step string) stopConfirmation {
	job, e := canonicalJobID(id)
	if e != nil {
		return stopConfirmation{}
	}
	script, e := controlScript("control/stop.sh")
	if e != nil {
		return stopConfirmation{}
	}
	output, e := c.small(ctx, "sudo -n /bin/bash -s -- "+quote(job)+" "+quote(stepKey(step)), bytes.NewReader(script), 1024)
	if e != nil {
		return stopConfirmation{}
	}
	return parseStopConfirmation(output)
}

func (c *Client) Stop(ctx context.Context, id, step string) bool {
	return c.confirmStop(ctx, id, step).stopped
}
func (c *Client) Run(ctx context.Context, id, step, artifact string, secrets []string, emit func(string) error) (Outcome, error) {
	job, e := canonicalJobID(id)
	if e != nil {
		return Outcome{Stopped: true}, e
	}
	if !ValidPath(artifact) || !strings.HasSuffix(artifact, ".sh") || step == "" {
		return Outcome{Stopped: true}, errors.New("unsafe task script")
	}
	script, e := controlScript("control/run.sh")
	if e != nil {
		return Outcome{Stopped: true}, e
	}
	if emit == nil {
		emit = func(string) error { return nil }
	}
	connection, e := c.connect(ctx)
	if e != nil {
		return Outcome{Stopped: true, Cause: "connection_failed"}, e
	}
	defer cleanup.Close(connection)
	session, e := connection.NewSession()
	if e != nil {
		return Outcome{Stopped: true, Cause: "connection_failed"}, errors.New("SSH session failed")
	}
	defer cleanup.Close(session)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stdout := NewRedactor(secrets, func(line string) error { return emit("stdout: " + line) }, cancel)
	stderr := NewRedactor(secrets, func(line string) error { return emit("stderr: " + line) }, cancel)
	session.Stdout = stdout
	session.Stderr = stderr
	session.Stdin = bytes.NewReader(script)
	done := make(chan error, 1)
	// Conservatively assume a command may have started once the request is sent.
	go func() {
		done <- session.Run("sudo -n /bin/bash -s -- " + quote(job) + " " + quote(stepKey(step)) + " " + quote(artifact))
	}()
	outcome := Outcome{Started: true}
	var commandErr error
	reportedExit := -1
	select {
	case commandErr = <-done:
		outErr, errErr := stdout.Flush(), stderr.Flush()
		if outErr != nil || errErr != nil {
			commandErr = errors.Join(commandErr, outErr, errErr)
			outcome.Cause = "log_sink_failed"
		} else if commandErr == nil {
			zero := 0
			outcome.ExitCode = &zero
			outcome.Stopped = true
			outcome.Cause = "exited"
			return outcome, nil
		} else {
			var exit *ssh.ExitError
			if errors.As(commandErr, &exit) {
				// An SSH exit status can also come from the wrapper before it confirms
				// that the payload's process group has stopped.
				reportedExit = exit.ExitStatus()
			}
		}
	case <-runCtx.Done():
		commandErr = runCtx.Err()
		outcome.Cause = "cancelled"
	}
	stopping, stop := context.WithTimeout(context.Background(), 20*time.Second)
	confirmation := c.confirmStop(stopping, id, step)
	outcome.Stopped = confirmation.stopped
	stop()
	cleanup.Close(connection)
	if outcome.Cause == "" {
		outcome.Cause = "connection_lost"
	}
	if !outcome.Stopped {
		outcome.Cause = "termination_unconfirmed"
		return outcome, errors.New("remote termination could not be confirmed")
	}
	if ctx.Err() != nil {
		return outcome, ctx.Err()
	}
	if reportedExit > 0 && reportedExit <= 255 {
		if confirmation.exitCode != nil && *confirmation.exitCode == reportedExit {
			outcome.ExitCode = confirmation.exitCode
			outcome.Cause = "exited"
			return outcome, errors.New("remote script returned a nonzero exit status")
		}
		outcome.Cause = "exit_status_unconfirmed"
	}
	if errors.Is(commandErr, ErrOutputLimit) {
		return outcome, ErrOutputLimit
	}
	return outcome, errors.New("remote task interrupted; process group stopped")
}
