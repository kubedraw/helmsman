package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestPreflightResultUsesOnlyKnownMessages(t *testing.T) {
	cases := map[string]string{
		"privileges":            "root privileges are required",
		"os":                    "Ubuntu or Debian is required",
		"systemd":               "systemd is required",
		"commands":              "required system utilities are missing",
		"ip":                    "declared IPv4 address is not present on the host",
		"existing_installation": "existing Kubernetes or Helmsman installation detected",
		"etcd_directory":        "etcd data directory is unsafe or cannot be inspected",
		"etcd_data":             "etcd data directory is not empty",
	}
	if err := parsePreflightResult([]byte("verified\n")); err != nil {
		t.Fatal(err)
	}
	for token, reason := range cases {
		err := parsePreflightResult([]byte(token + "\n"))
		if err == nil || PreflightFailureReason(err) != reason {
			t.Errorf("token %q: %v", token, err)
		}
	}
	for _, output := range []string{"", "secret-fixture", "verified\nsecret-fixture", "ip\nverified"} {
		err := parsePreflightResult([]byte(output))
		if err == nil || err.Error() != "unexpected preflight response" {
			t.Errorf("unexpected output was accepted or exposed: %v", err)
		}
	}
	if reason := PreflightFailureReason(errors.New("secret-fixture")); strings.Contains(reason, "secret-fixture") {
		t.Fatal("untrusted error was exposed")
	}
}

func TestPreflightSSHResult(t *testing.T) {
	for _, tc := range []struct {
		name, stdout, reason string
		exit                 uint32
	}{
		{name: "verified", stdout: "verified\n"},
		{name: "nonempty", stdout: "etcd_data\n", reason: "etcd data directory is not empty"},
		{name: "unexpected", stdout: "verified\nprivate-fixture\n", reason: "unexpected preflight response"},
		{name: "sudo failure", stdout: "verified\n", exit: 1, reason: "SSH connection or non-interactive sudo failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverKey, _ := testSigner(t)
			clientKey, _ := testSigner(t)
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = listener.Close() }()
			serverDone := make(chan error, 1)
			go func() {
				serverDone <- serveControlCommand(listener, serverKey, "sudo -n /bin/bash -s -- '10.0.0.1' '/var/lib/etcd'", "control/preflight.sh", tc.stdout, tc.exit)
			}()
			client := &Client{
				Host:   Host{Address: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "fixture"},
				signer: clientKey, callback: ssh.FixedHostKey(serverKey.PublicKey()),
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err = client.Preflight(ctx, "10.0.0.1", "/var/lib/etcd")
			if tc.reason == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || PreflightFailureReason(err) != tc.reason {
				t.Fatalf("expected %q, got %v", tc.reason, err)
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

func serveControlCommand(listener net.Listener, key ssh.Signer, command, filename, output string, exit uint32) error {
	expected, err := controlScript(filename)
	if err != nil {
		return err
	}
	return serveSSHCommand(listener, key, command, func(input []byte) error {
		if string(input) != string(expected) {
			return errors.New("control script was not transferred")
		}
		return nil
	}, output, exit)
}

func serveSSHCommand(listener net.Listener, key ssh.Signer, command string, checkInput func([]byte) error, output string, exit uint32) error {
	raw, err := listener.Accept()
	if err != nil {
		return err
	}
	defer func() { _ = raw.Close() }()
	config := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil }}
	config.AddHostKey(key)
	conn, channels, requests, err := ssh.NewServerConn(raw, config)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	go ssh.DiscardRequests(requests)
	channelRequest, ok := <-channels
	if !ok || channelRequest.ChannelType() != "session" {
		return errors.New("expected SSH session")
	}
	channel, sessionRequests, err := channelRequest.Accept()
	if err != nil {
		return err
	}
	defer func() { _ = channel.Close() }()
	request, ok := <-sessionRequests
	if !ok || request.Type != "exec" {
		return errors.New("expected SSH exec")
	}
	var payload struct{ Command string }
	if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
		return err
	}
	if payload.Command != command {
		return fmt.Errorf("unexpected SSH command: %q", payload.Command)
	}
	if err := request.Reply(true, nil); err != nil {
		return err
	}
	input, err := io.ReadAll(channel)
	if err != nil {
		return err
	}
	if err := checkInput(input); err != nil {
		return err
	}
	if _, err := io.WriteString(channel, output); err != nil {
		return err
	}
	if _, err := io.WriteString(channel.Stderr(), "private-fixture\n"); err != nil {
		return err
	}
	_, err = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{exit}))
	return err
}

func TestPreflightRejectsInvalidTargetBeforeSSH(t *testing.T) {
	client := &Client{}
	for _, target := range []struct{ ip, directory string }{
		{"not-an-ip", ""}, {"::1", ""}, {"::ffff:10.0.0.1", ""},
		{"10.0.0.1", "/"}, {"10.0.0.1", "relative"}, {"10.0.0.1", "/etc/../var"},
		{"10.0.0.1", "/var/etcd\nsecret"},
	} {
		err := client.Preflight(context.Background(), target.ip, target.directory)
		if err == nil || PreflightFailureReason(err) != "invalid preflight target" {
			t.Errorf("invalid target accepted: %v", err)
		}
	}
}
