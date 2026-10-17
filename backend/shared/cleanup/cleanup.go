// Package cleanup reports failures of deferred, best-effort resource cleanup.
// Operations that determine success (writes, commits, deadlines) must return their errors.
package cleanup

import (
	"database/sql"
	"errors"
	"go.uber.org/zap"
	"io"
	"net"
	"os"
)

func Close(resource io.Closer) {
	if err := resource.Close(); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, os.ErrClosed) && !errors.Is(err, io.EOF) {
		// Error text from third-party transports may contain credentials.
		zap.L().Warn("Resource cleanup failed", zap.String("operation", "close"))
	}
}

func Rollback(transaction interface{ Rollback() error }) {
	if err := transaction.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		zap.L().Warn("Resource cleanup failed", zap.String("operation", "rollback"))
	}
}
