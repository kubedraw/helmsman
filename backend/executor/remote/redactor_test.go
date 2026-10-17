package remote

import (
	"errors"
	"strings"
	"testing"
)

func TestRedactorNeverEmitsSplitSecretsOrPrivateKeys(t *testing.T) {
	token := "abcdef.0123456789abcdef"
	key := strings.Repeat("a", 64)
	var lines []string
	r := NewRedactor([]string{"custom-private-password"}, func(line string) error { lines = append(lines, line); return nil }, nil)
	raw := "hello\n" + token + " " + key + " password=example custom-private-password\n-----BEGIN OPENSSH PRIVATE KEY-----\nVERY_PRIVATE_PAYLOAD\n-----END OPENSSH PRIVATE KEY-----\nafter\n"
	for _, c := range []byte(raw) {
		if _, e := r.Write([]byte{c}); e != nil {
			t.Fatal(e)
		}
	}
	if e := r.Flush(); e != nil {
		t.Fatal(e)
	}
	result := strings.Join(lines, "\n")
	for _, secret := range []string{token, key, "example", "custom-private-password", "VERY_PRIVATE_PAYLOAD"} {
		if strings.Contains(result, secret) {
			t.Fatal("secret leaked")
		}
	}
	if !strings.Contains(result, "hello") || !strings.Contains(result, "after") || !strings.Contains(result, "[redacted]") {
		t.Fatal(result)
	}
}
func TestOversizedLineCannotLeakSecretOrBoundaryPEM(t *testing.T) {
	var lines []string
	r := NewRedactor(nil, func(line string) error { lines = append(lines, line); return nil }, nil)
	if _, err := r.Write([]byte(strings.Repeat("x", 8190) + "-----BEGIN RSA PRIVATE KEY-----\nPRIVATE_CONTENT\n-----END RSA PRIVATE KEY-----\nsafe\n")); err != nil {
		t.Error(err)
	}
	if err := r.Flush(); err != nil {
		t.Error(err)
	}
	result := strings.Join(lines, "\n")
	if strings.Contains(result, "PRIVATE_CONTENT") || strings.Contains(result, "RSA PRIVATE") {
		t.Fatal("boundary PEM leaked")
	}
	if !strings.Contains(result, "safe") {
		t.Fatal("did not resume after private key")
	}
	r = NewRedactor(nil, func(line string) error { lines = append(lines, line); return nil }, nil)
	if _, err := r.Write([]byte(strings.Repeat("x", 8190) + "abcdef.0123456789abcdef\n")); err != nil {
		t.Error(err)
	}
	if err := r.Flush(); err != nil {
		t.Error(err)
	}
	if strings.Contains(strings.Join(lines, "\n"), "0123456789abcdef") {
		t.Fatal("long line secret leaked")
	}
}
func TestLogSinkFailureStopsRemoteProcessing(t *testing.T) {
	stopped := false
	r := NewRedactor(nil, func(string) error { return errors.New("sink failed") }, func() { stopped = true })
	if _, err := r.Write([]byte("record\nsecret\n")); err != nil {
		t.Error(err)
	}
	if e := r.Flush(); e == nil || !stopped {
		t.Fatal("log sink failure did not request stop")
	}
}
