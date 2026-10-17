package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	cryptossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func keyPair(t *testing.T) (cryptossh.Signer, string) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := cryptossh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	data, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: data}))
}

func trustedCallback(t *testing.T, addr string, key cryptossh.PublicKey) cryptossh.HostKeyCallback {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte(knownhosts.Line([]string{addr}, key)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	callback, err := knownhosts.New(path)
	if err != nil {
		t.Fatal(err)
	}
	return callback
}

func startSSHServer(t *testing.T, signer cryptossh.Signer, mode string) (string, <-chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan struct{})
	t.Cleanup(func() {
		_ = listener.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("test SSH server did not stop")
		}
	})
	go func() {
		defer close(done)
		transport, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = transport.Close() }()
		cfg := &cryptossh.ServerConfig{PublicKeyCallback: func(cryptossh.ConnMetadata, cryptossh.PublicKey) (*cryptossh.Permissions, error) { return nil, nil }}
		cfg.AddHostKey(signer)
		conn, chans, reqs, err := cryptossh.NewServerConn(transport, cfg)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		go cryptossh.DiscardRequests(reqs)
		for incoming := range chans {
			if incoming.ChannelType() != "session" {
				if err := incoming.Reject(cryptossh.UnknownChannelType, "unsupported"); err != nil {
					t.Error(err)
				}
				continue
			}
			channel, requests, err := incoming.Accept()
			if err != nil {
				return
			}
			for request := range requests {
				if request.Type != "exec" {
					if err := request.Reply(false, nil); err != nil {
						t.Error(err)
					}
					continue
				}
				if err := request.Reply(true, nil); err != nil {
					t.Error(err)
				}
				close(started)
				switch mode {
				case "hold":
					// A running command may have closed stdin; only transport closure ends it.
					_ = conn.Wait()
				case "overflow":
					_, _ = io.Copy(channel, strings.NewReader(strings.Repeat("x", MaxOutputBytes+65536))) // Cancellation/overflow deliberately interrupts this fixture.
				default:
					if _, err := channel.Write([]byte("ok")); err != nil {
						t.Error(err)
					}
					if _, err := channel.Stderr().Write([]byte("warning")); err != nil {
						t.Error(err)
					}
					if _, err := channel.SendRequest("exit-status", false, cryptossh.Marshal(struct{ Status uint32 }{0})); err != nil {
						t.Error(err)
					}
				}
				_ = channel.Close()
				_ = conn.Wait() // The client may already have cancelled the transport.
				return
			}
		}
	}()
	return listener.Addr().String(), started
}

func TestHostKeysMustMatch(t *testing.T) {
	signer, _ := keyPair(t)
	wrong, _ := keyPair(t)
	addr := "127.0.0.1:2222"
	callback := trustedCallback(t, addr, signer.PublicKey())
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}
	if err := callback(addr, remote, signer.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if err := callback(addr, remote, wrong.PublicKey()); err == nil {
		t.Fatal("changed host key accepted")
	}
	if err := callback("unknown.example:2222", remote, signer.PublicKey()); err == nil {
		t.Fatal("unknown host accepted")
	}
	path := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	empty, err := knownhosts.New(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := empty(addr, remote, signer.PublicKey()); err == nil {
		t.Fatal("empty trust file accepted a host")
	}
}

func TestExecuteWithVerifiedServer(t *testing.T) {
	server, _ := keyPair(t)
	_, private := keyPair(t)
	addr, _ := startSSHServer(t, server, "success")
	host, portText, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portText)
	client := NewClient(host, port, "operator", private, trustedCallback(t, addr, server.PublicKey()))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stdout, stderr, err := client.Execute(ctx, "test-command")
	if err != nil || stdout != "ok" || stderr != "warning" {
		t.Fatalf("out=%q stderr=%q err=%v", stdout, stderr, err)
	}
}

func TestChangedServerKeyRejectsHandshake(t *testing.T) {
	server, _ := keyPair(t)
	wrong, _ := keyPair(t)
	_, private := keyPair(t)
	addr, _ := startSSHServer(t, server, "success")
	host, portText, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portText)
	client := NewClient(host, port, "operator", private, trustedCallback(t, addr, wrong.PublicKey()))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := client.Execute(ctx, "test-command"); err == nil {
		t.Fatal("MITM server accepted")
	}
}

func TestCancellationAndOutputLimits(t *testing.T) {
	for _, mode := range []string{"hold", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			server, _ := keyPair(t)
			_, private := keyPair(t)
			addr, started := startSSHServer(t, server, mode)
			host, portText, _ := net.SplitHostPort(addr)
			port, _ := strconv.Atoi(portText)
			client := NewClient(host, port, "operator", private, trustedCallback(t, addr, server.PublicKey()))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				stdout, _, err := client.Execute(ctx, "test-command")
				if mode == "overflow" && !errors.Is(err, ErrOutputLimit) {
					err = fmt.Errorf("stdout bytes=%d: %w", len(stdout), err)
				}
				if len(stdout) > MaxOutputBytes {
					err = fmt.Errorf("output not bounded: %d", len(stdout))
				}
				result <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("command never started")
			}
			if mode == "hold" {
				select {
				case err := <-result:
					t.Fatalf("command ended before cancellation: %v", err)
				case <-time.After(25 * time.Millisecond):
				}
				cancel()
			}
			select {
			case err := <-result:
				if mode == "hold" && !errors.Is(err, context.Canceled) {
					t.Fatalf("cancel error=%v", err)
				}
				if mode == "overflow" && !errors.Is(err, ErrOutputLimit) {
					t.Fatalf("output error=%v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("SSH execution did not stop")
			}
		})
	}
}

func TestHandshakeRespectsCancellation(t *testing.T) {
	_, private := keyPair(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		// No SSH banner is sent. Cancellation must interrupt a stalled handshake.
		_, _ = io.Copy(io.Discard, conn) // Cancellation/overflow deliberately interrupts this fixture.
	}()
	host, portText, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	callback := func(string, net.Addr, cryptossh.PublicKey) error { return errors.New("untrusted host") }
	client := NewClient(host, port, "operator", private, callback)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, _, err := client.Execute(ctx, "test-command"); err == nil {
		t.Fatal("silent server accepted")
	}
	if time.Since(start) > time.Second {
		t.Fatal("handshake ignored cancellation")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("connection left open")
	}
}
