package remote

import (
	"context"
	"errors"
	"net"
	"path"
	"strings"
)

func (c *Client) Preflight(ctx context.Context, ip, dataDir string) error {
	if net.ParseIP(ip) == nil || (dataDir != "" && (path.Clean(dataDir) != dataDir || !strings.HasPrefix(dataDir, "/") || dataDir == "/" || strings.ContainsAny(dataDir, "\x00\r\n"))) {
		return errors.New("invalid preflight target")
	}
	script := "set -euo pipefail; test \"$EUID\" = 0; source /etc/os-release; case \"$ID\" in ubuntu|debian) ;; *) exit 1;; esac; test -d /run/systemd/system; for cmd in bash tar setsid ps ip stat realpath; do command -v \"$cmd\" >/dev/null; done; ip -o -4 addr show | awk '{print $4}' | cut -d/ -f1 | grep -Fx -- " + quote(ip) + " >/dev/null; test ! -e /var/lib/helmsman/topology.sha256; test ! -e /etc/kubernetes/admin.conf; test ! -e /etc/kubernetes/kubelet.conf; test ! -e /etc/kubernetes/manifests/etcd.yaml;"
	if dataDir != "" {
		script += " d=" + quote(dataDir) + "; test ! -L \"$d\"; if test -e \"$d\"; then test -d \"$d\"; test -z \"$(find \"$d\" -mindepth 1 -maxdepth 1 -print -quit)\"; fi;"
	}
	_, e := c.small(ctx, "sudo -n /bin/bash -c "+quote(script), nil, 1024)
	return e
}
