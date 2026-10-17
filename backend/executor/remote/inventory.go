package remote

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"io"
	"net"
	"os"
	"regexp"
	"strings"
	"time"
)

type Host struct {
	ID                string   `json:"id"`
	GraphIP           string   `json:"graph_ip"`
	Address           string   `json:"address"`
	Port              int      `json:"port"`
	User              string   `json:"user"`
	KeyFile           string   `json:"key_file"`
	KeyPassphraseFile string   `json:"key_passphrase_file,omitempty"`
	HostKeySHA256     string   `json:"host_key_sha256"`
	FailureDomain     string   `json:"failure_domain"`
	AllowedUsers      []string `json:"allowed_users"`
	AllowedTeams      []string `json:"allowed_teams"`
	AllowDevelopment  bool     `json:"allow_development,omitempty"`
	TimeoutSeconds    int      `json:"timeout_seconds,omitempty"`
}
type Inventory struct {
	SecretFiles    map[string]string `json:"secret_files,omitempty"`
	KnownHostsFile string            `json:"known_hosts_file"`
	Hosts          []Host            `json:"hosts"`
	development    bool
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}$`)
var username = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

func LoadInventory(filename, environment string) (*Inventory, error) {
	f, e := os.Open(filename)
	if e != nil {
		return nil, errors.New("cannot read execution inventory")
	}
	defer cleanup.Close(f)
	var inventory Inventory
	decoder := json.NewDecoder(io.LimitReader(f, 1<<20))
	decoder.DisallowUnknownFields()
	if e = decoder.Decode(&inventory); e != nil {
		return nil, errors.New("invalid execution inventory")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("inventory must contain exactly one object")
	}
	inventory.development = environment == "development"
	if inventory.KnownHostsFile == "" || len(inventory.Hosts) == 0 || len(inventory.Hosts) > 1000 {
		return nil, errors.New("inventory requires trusted host keys and hosts")
	}
	for name, filename := range inventory.SecretFiles {
		if (name != "ingress/tls.crt" && name != "ingress/tls.key") || filename == "" {
			return nil, errors.New("unsupported inventory secret file")
		}
	}
	ids, ips, addresses, keys := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i := range inventory.Hosts {
		h := &inventory.Hosts[i]
		if h.Port == 0 {
			h.Port = 22
		}
		if h.TimeoutSeconds == 0 {
			h.TimeoutSeconds = 1800
		}
		ip, address := net.ParseIP(h.GraphIP), net.ParseIP(h.Address)
		if !identifier.MatchString(h.ID) || ip == nil || ip.To4() == nil || address == nil || !username.MatchString(h.User) || h.Port < 1 || h.Port > 65535 || h.KeyFile == "" || !strings.HasPrefix(h.HostKeySHA256, "SHA256:") || len(h.HostKeySHA256) != 50 || h.FailureDomain == "" || h.TimeoutSeconds < 10 || h.TimeoutSeconds > 3600 {
			return nil, errors.New("invalid inventory host")
		}
		h.GraphIP = ip.String()
		h.Address = address.String()
		endpoint := net.JoinHostPort(h.Address, itoa(h.Port))
		if ids[h.ID] || ips[h.GraphIP] || addresses[endpoint] || keys[h.HostKeySHA256] {
			return nil, errors.New("inventory hosts must have unique physical IDs, IPs, endpoints and host keys")
		}
		ids[h.ID] = true
		ips[h.GraphIP] = true
		addresses[endpoint] = true
		keys[h.HostKeySHA256] = true
		for _, grant := range append(append([]string{}, h.AllowedUsers...), h.AllowedTeams...) {
			id, e := uuid.Parse(grant)
			if e != nil || id == uuid.Nil {
				return nil, errors.New("invalid inventory account or team grant")
			}
		}
		if !inventory.development && h.AllowDevelopment {
			return nil, errors.New("development host grants are forbidden in production")
		}
		if len(h.AllowedUsers) == 0 && len(h.AllowedTeams) == 0 && !h.AllowDevelopment {
			return nil, errors.New("inventory host requires explicit user or team grants")
		}
	}
	return &inventory, nil
}
func (i *Inventory) Find(ip, user, team string) (Host, error) {
	for _, h := range i.Hosts {
		if h.GraphIP != ip {
			continue
		}
		if i.development && h.AllowDevelopment {
			return h, nil
		}
		for _, allowed := range h.AllowedUsers {
			if allowed == user {
				return h, nil
			}
		}
		for _, allowed := range h.AllowedTeams {
			if team != "" && allowed == team {
				return h, nil
			}
		}
		return Host{}, errors.New("execution host is not authorized for this account or team")
	}
	return Host{}, errors.New("graph host is absent from trusted execution inventory")
}
func (h Host) Timeout() time.Duration { return time.Duration(h.TimeoutSeconds) * time.Second }
