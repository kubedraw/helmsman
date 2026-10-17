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
