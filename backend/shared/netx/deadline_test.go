package netx

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

type badDeadline struct {
	net.Conn
	closed bool
}

func (c *badDeadline) SetDeadline(time.Time) error { return errors.New("private transport value") }
func (c *badDeadline) Close() error                { c.closed = true; return nil }
func TestUnusableDeadlineClosesTransportAndSanitizesError(t *testing.T) {
	connection := &badDeadline{}
	err := SetDeadline(connection, time.Now())
	if err == nil || !connection.closed || strings.Contains(err.Error(), "private") {
		t.Fatal("failed deadline must stop the transport with a safe error")
	}
}
func TestDeadlineCanBeSetAndCleared(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = client.Close(); _ = server.Close() }()
	if err := SetDeadline(client, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := SetDeadline(client, time.Time{}); err != nil {
		t.Fatal(err)
	}
}
