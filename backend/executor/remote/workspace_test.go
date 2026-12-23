package remote

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestWorkspaceSSHOperationsUseGuardedScriptsAndCanonicalID(t *testing.T) {
	const canonical = "00000000-0000-4000-8000-0000000000ab"
	const inputID = "{00000000-0000-4000-8000-0000000000AB}"
	const filename = "secrets/fixture"
	const content = "private-test-fixture"
	serverKey, _ := testSigner(t)
	clientKey, _ := testSigner(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	client := &Client{Host: Host{Address: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "fixture"}, signer: clientKey, callback: ssh.FixedHostKey(serverKey.PublicKey())}

	commandFor := func(script string, arguments ...string) string {
		t.Helper()
		body, err := controlScript(script)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), "workspace_open") {
			t.Fatal("workspace guards missing")
		}
		command := "sudo -n /bin/bash -c " + quote(string(body)) + " helmsman " + quote(canonical)
		for _, argument := range arguments {
			command += " " + quote(argument)
		}
		return command
	}
	commands := []string{
		commandFor("control/upload.sh"),
		commandFor("control/read-secret.sh", filename),
		commandFor("control/cleanup-secrets.sh"),
	}
	checkArchive := func(input []byte) error {
		archive := tar.NewReader(bytes.NewReader(input))
		header, err := archive.Next()
		if err != nil || header.Name != filename || header.Mode != 0600 || header.Typeflag != tar.TypeReg {
			return errors.New("expected one regular secret artifact with mode 0600")
		}
		data, err := io.ReadAll(archive)
		if err != nil || string(data) != content {
			return errors.New("artifact bytes differ")
		}
		if _, err := archive.Next(); err != io.EOF {
			return errors.New("unexpected additional archive entries")
		}
		return nil
	}
	checkEmpty := func(input []byte) error {
		if len(input) != 0 {
			return errors.New("unexpected operation input")
		}
		return nil
	}
	serverDone := make(chan error, 1)
	go func() {
		checks := []func([]byte) error{checkArchive, checkEmpty, checkEmpty}
		outputs := []string{"", content, ""}
		for i, command := range commands {
			if err := serveSSHCommand(listener, serverKey, command, checks[i], outputs[i], 0); err != nil {
				serverDone <- err
				return
			}
		}
		serverDone <- nil
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Upload(ctx, inputID, []File{{Path: filename, Mode: 0600, Content: []byte(content)}}); err != nil {
		t.Fatal(err)
	}
	data, err := client.ReadSecret(ctx, inputID, filename)
	if err != nil || string(data) != content {
		t.Fatal("secret read failed", err)
	}
	if err := client.CleanupSecrets(ctx, inputID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("SSH fixture did not finish")
	}
}
