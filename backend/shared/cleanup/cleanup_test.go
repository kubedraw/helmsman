package cleanup

import (
	"database/sql"
	"errors"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"net"
	"testing"
)

type resource struct {
	err   error
	calls int
}

func (r *resource) Close() error    { r.calls++; return r.err }
func (r *resource) Rollback() error { r.calls++; return r.err }
func TestCleanupReportsUnexpectedErrorsWithoutSecrets(t *testing.T) {
	core, entries := observer.New(zap.WarnLevel)
	undo := zap.ReplaceGlobals(zap.New(core))
	defer undo()
	for _, err := range []error{nil, net.ErrClosed, errors.New("private-credential")} {
		r := &resource{err: err}
		Close(r)
		if r.calls != 1 {
			t.Fatal("resource not closed")
		}
	}
	for _, err := range []error{nil, sql.ErrTxDone, errors.New("private-credential")} {
		r := &resource{err: err}
		Rollback(r)
		if r.calls != 1 {
			t.Fatal("transaction not rolled back")
		}
	}
	if entries.Len() != 2 {
		t.Fatal("unexpected cleanup logs", entries.Len())
	}
	for _, entry := range entries.All() {
		if len(entry.ContextMap()) != 1 {
			t.Fatal("error values must not be logged")
		}
	}
}
