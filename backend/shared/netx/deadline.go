package netx

import (
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"net"
	"time"
)

// SetDeadline closes an unusable transport before the caller can start a handshake or command.
func SetDeadline(connection net.Conn, deadline time.Time) error {
	if err := connection.SetDeadline(deadline); err != nil {
		cleanup.Close(connection)
		return errors.New("cannot configure connection deadline")
	}
	return nil
}
