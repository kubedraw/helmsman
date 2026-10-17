package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/netx"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const MaxOutputBytes = 1 << 20

var ErrOutputLimit = errors.New("SSH command output exceeded limit")

type Client struct {
	host            string
	port            int
	user            string
	key             string
	hostKeyCallback ssh.HostKeyCallback
}

func NewClient(host string, port int, user, key string, callback ssh.HostKeyCallback) *Client {
	return &Client{host: host, port: port, user: user, key: key, hostKeyCallback: callback}
}

type boundedOutput struct {
	mu       sync.Mutex
	buffer   bytes.Buffer
	exceeded bool
	close    func()
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	remaining := MaxOutputBytes - b.buffer.Len()
	if len(p) > remaining {
		b.buffer.Write(p[:remaining])
		b.exceeded = true
		b.mu.Unlock()
		b.close()
		return remaining, ErrOutputLimit
	}
	n, err := b.buffer.Write(p)
	b.mu.Unlock()
	return n, err
}

func (b *boundedOutput) result() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String(), b.exceeded
}

func (c *Client) Execute(ctx context.Context, command string) (string, string, error) {
	if c.hostKeyCallback == nil {
		return "", "", errors.New("trusted SSH host keys are required")
	}
	signer, err := ssh.ParsePrivateKey([]byte(c.key))
	if err != nil {
		return "", "", errors.New("invalid SSH private key")
	}
	addr := net.JoinHostPort(c.host, strconv.Itoa(c.port))
	transport, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", "", fmt.Errorf("SSH connection failed: %w", err)
	}
	defer cleanup.Close(transport)
	// Closing the transport also interrupts handshake, channel creation and running commands.
	stop := context.AfterFunc(ctx, func() { cleanup.Close(transport) })
	defer stop()
	deadline := time.Now().Add(10 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := netx.SetDeadline(transport, deadline); err != nil {
		return "", "", err
	}
	cfg := &ssh.ClientConfig{User: c.user, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: c.hostKeyCallback}
	conn, chans, reqs, err := ssh.NewClientConn(transport, addr, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", fmt.Errorf("SSH handshake failed: %w", err)
	}
	if err := netx.SetDeadline(transport, time.Time{}); err != nil {
		return "", "", err
	}
	client := ssh.NewClient(conn, chans, reqs)
	defer cleanup.Close(client)
	session, err := client.NewSession()
	if err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", fmt.Errorf("SSH session failed: %w", err)
	}
	defer cleanup.Close(session)
	closeConnection := func() { cleanup.Close(transport) }
	stdout := &boundedOutput{close: closeConnection}
	stderr := &boundedOutput{close: closeConnection}
	session.Stdout, session.Stderr = stdout, stderr
	err = session.Run(command)
	out, outLimit := stdout.result()
	errOut, errLimit := stderr.result()
	if outLimit || errLimit {
		return out, errOut, ErrOutputLimit
	}
	if ctx.Err() != nil {
		return out, errOut, ctx.Err()
	}
	if err != nil {
		return out, errOut, fmt.Errorf("SSH command failed: %w", err)
	}
	return out, errOut, nil
}
