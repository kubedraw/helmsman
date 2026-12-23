package remote

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"path"
	"strings"
)

type preflightError string

func (e preflightError) Error() string { return string(e) }

// PreflightFailureReason exposes only controlled messages in persisted job events.
func PreflightFailureReason(err error) string {
	var reason preflightError
	if errors.As(err, &reason) {
		return reason.Error()
	}
	return "SSH or preflight command failed"
}

func parsePreflightResult(output []byte) error {
	switch strings.TrimSpace(string(output)) {
	case "verified":
		return nil
	case "privileges":
		return preflightError("root privileges are required")
	case "os":
		return preflightError("Ubuntu or Debian is required")
	case "systemd":
		return preflightError("systemd is required")
	case "commands":
		return preflightError("required system utilities are missing")
	case "ip":
		return preflightError("declared IPv4 address is not present on the host")
	case "existing_installation":
		return preflightError("existing Kubernetes or Helmsman installation detected")
	case "etcd_directory":
		return preflightError("etcd data directory is unsafe or cannot be inspected")
	case "etcd_data":
		return preflightError("etcd data directory is not empty")
	default:
		return preflightError("unexpected preflight response")
	}
}

func (c *Client) Preflight(ctx context.Context, ip, dataDir string) error {
	address, err := netip.ParseAddr(ip)
	if err != nil || !address.Is4() || (dataDir != "" && (path.Clean(dataDir) != dataDir || !strings.HasPrefix(dataDir, "/") || dataDir == "/" || strings.ContainsAny(dataDir, "\x00\r\n"))) {
		return preflightError("invalid preflight target")
	}
	script, err := controls.ReadFile("control/preflight.sh")
	if err != nil {
		return preflightError("preflight script unavailable")
	}
	output, err := c.small(ctx, "sudo -n /bin/bash -s -- "+quote(ip)+" "+quote(dataDir), bytes.NewReader(script), 1024)
	if err != nil {
		return preflightError("SSH connection or non-interactive sudo failed")
	}
	return parsePreflightResult(output)
}
