package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testSigner(t *testing.T) (ssh.Signer, []byte) {
	t.Helper()
	_, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	der, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		t.Fatal(e)
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	signer, e := ssh.ParsePrivateKey(raw)
	if e != nil {
		t.Fatal(e)
	}
	return signer, raw
}
func TestTrustFailureNeverSendsRemoteCommand(t *testing.T) {
	serverKey, _ := testSigner(t)
	wrongKey, _ := testSigner(t)
	_, clientKey := testSigner(t)
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = listener.Close() }()
	var sessions atomic.Int32
	go func() {
		raw, e := listener.Accept()
		if e != nil {
			return
		}
		defer func() { _ = raw.Close() }()
		config := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil }}
		config.AddHostKey(serverKey)
		conn, chans, reqs, e := ssh.NewServerConn(raw, config)
		if e != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		go ssh.DiscardRequests(reqs)
		for ch := range chans {
			sessions.Add(1)
			if err := ch.Reject(ssh.Prohibited, "test"); err != nil {
				t.Error(err)
			}
		}
	}()
	folder := t.TempDir()
	keyFile := filepath.Join(folder, "client")
	trust := filepath.Join(folder, "known_hosts")
	if err := os.WriteFile(keyFile, clientKey, 0600); err != nil {
		t.Error(err)
	}
	if err := os.WriteFile(trust, []byte(knownhosts.Line([]string{listener.Addr().String()}, wrongKey.PublicKey())+"\n"), 0600); err != nil {
		t.Error(err)
	}
	endpoint := listener.Addr().(*net.TCPAddr)
	client, e := NewClient(Host{Address: "127.0.0.1", Port: endpoint.Port, User: "test", KeyFile: keyFile, HostKeySHA256: ssh.FingerprintSHA256(serverKey.PublicKey())}, trust)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	outcome, e := client.Run(ctx, uuid.NewString(), "prepare", "hosts/test/prepare.sh", nil, nil)
	if e == nil || outcome.Started || !outcome.Stopped || sessions.Load() != 0 {
		t.Fatal("untrusted host received a command", outcome, e, sessions.Load())
	}
}
func TestLostTransportCannotReportConfirmedCancellation(t *testing.T) {
	serverKey, _ := testSigner(t)
	_, clientKey := testSigner(t)
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	go func() {
		raw, e := listener.Accept()
		if e != nil {
			return
		}
		defer func() { _ = raw.Close() }()
		config := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil }}
		config.AddHostKey(serverKey)
		conn, chans, reqs, e := ssh.NewServerConn(raw, config)
		if e != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		go ssh.DiscardRequests(reqs)
		for ch := range chans {
			channel, requests, e := ch.Accept()
			if e != nil {
				return
			}
			defer func() { _ = channel.Close() }()
			for r := range requests {
				if r.Type == "exec" {
					if err := r.Reply(true, nil); err != nil {
						t.Error(err)
					}
					_ = listener.Close()
					_ = conn.Close()
					return
				}
				if err := r.Reply(false, nil); err != nil {
					t.Error(err)
				}
			}
		}
	}()
	defer func() { _ = listener.Close() }()
	folder := t.TempDir()
	keyFile := filepath.Join(folder, "client")
	trust := filepath.Join(folder, "known_hosts")
	if err := os.WriteFile(keyFile, clientKey, 0600); err != nil {
		t.Error(err)
	}
	if err := os.WriteFile(trust, []byte(knownhosts.Line([]string{listener.Addr().String()}, serverKey.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	endpoint := listener.Addr().(*net.TCPAddr)
	client, e := NewClient(Host{Address: "127.0.0.1", Port: endpoint.Port, User: "test", KeyFile: keyFile, HostKeySHA256: ssh.FingerprintSHA256(serverKey.PublicKey())}, trust)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	outcome, e := client.Run(ctx, uuid.NewString(), "prepare", "hosts/test/prepare.sh", nil, nil)
	if e == nil || !outcome.Started || outcome.Stopped || outcome.ExitCode != nil || !strings.Contains(outcome.Cause, "unconfirmed") {
		t.Fatal("lost host reported stopped", outcome, e)
	}
}

func TestNonzeroSSHExitRequiresIndependentGroupConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, response, cause string
		exit, stopExit        uint32
		stopped, recorded     bool
	}{
		{name: "payload failure", exit: 7, response: "STOPPED 7\n", stopped: true, recorded: true, cause: "exited"},
		{name: "wrapper failure", exit: 76, response: "STOPPED\n", stopped: true, cause: "exit_status_unconfirmed"},
		{name: "mismatch", exit: 7, response: "STOPPED 9\n", stopped: true, cause: "exit_status_unconfirmed"},
		{name: "unknown group", exit: 76, stopExit: 3, cause: "termination_unconfirmed"},
		{name: "invalid response", exit: 75, response: "STOPPED 999\n", cause: "termination_unconfirmed"},
		{name: "failed stop command", exit: 7, response: "STOPPED 7\n", stopExit: 3, cause: "termination_unconfirmed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverKey, _ := testSigner(t)
			clientKey, _ := testSigner(t)
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = listener.Close() }()
			id, step, artifact := uuid.NewString(), "prepare", "hosts/test/prepare.sh"
			prefix := "sudo -n /bin/bash -s -- " + quote(id) + " " + quote(stepKey(step))
			serverDone := make(chan error, 1)
			go func() {
				err := serveControlCommand(listener, serverKey, prefix+" "+quote(artifact), "control/run.sh", "", tc.exit)
				if err == nil {
					err = serveControlCommand(listener, serverKey, prefix, "control/stop.sh", tc.response, tc.stopExit)
				}
				serverDone <- err
			}()
			client := &Client{Host: Host{Address: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "fixture"}, signer: clientKey, callback: ssh.FixedHostKey(serverKey.PublicKey())}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			outcome, err := client.Run(ctx, id, step, artifact, nil, nil)
			if err == nil || !outcome.Started || outcome.Stopped != tc.stopped || outcome.Cause != tc.cause {
				t.Fatalf("unexpected result: %+v, %v", outcome, err)
			}
			if tc.recorded {
				if outcome.ExitCode == nil || *outcome.ExitCode != int(tc.exit) {
					t.Fatal("confirmed payload exit code missing", outcome)
				}
			} else if outcome.ExitCode != nil {
				t.Fatal("unconfirmed payload exit code", *outcome.ExitCode)
			}
			select {
			case err := <-serverDone:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("SSH fixture did not finish")
			}
		})
	}
}
