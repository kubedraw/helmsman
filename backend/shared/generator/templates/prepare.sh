#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/../.." && pwd)"
source "$BUNDLE/lib/common.sh"
need_root
need_commands systemctl ip hostnamectl awk
check_host {{q .Host.IP}}
check_marker
source /etc/os-release
case "$ID" in ubuntu|debian) ;; *) fail "Supported host OS: Ubuntu or Debian with systemd." ;; esac
case "$(uname -m)" in x86_64) architecture=amd64 ;; aarch64|arm64) architecture=arm64 ;; *) fail "Supported architectures: amd64 and arm64." ;; esac
{{if eq .Host.Node.Type "worker"}}[[ "$(nproc)" -ge {{.CPU}} ]] || fail "This worker has fewer CPUs than declared."
awk -v required={{.Memory}} '/MemTotal/ { exit ($2 * 1024 < required * 1000000000) }' /proc/meminfo ||
  fail "This worker has less memory than declared."
{{end}}
hostnamectl set-hostname {{q .Host.Name}}
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y ca-certificates curl gnupg openssl iproute2
{{if .RegistryHost}}
[[ -f "$BUNDLE/secrets/registry/ca.crt" ]] || fail "Generate and copy the registry CA before preparing hosts."
install -m 0644 "$BUNDLE/secrets/registry/ca.crt" /usr/local/share/ca-certificates/helmsman-registry.crt
update-ca-certificates
existing_addresses="$(awk -v host={{q .RegistryHost}} '{ for (i=2;i<=NF && $i !~ /^#/;i++) if ($i == host) print $1 }' /etc/hosts)"
if [[ -n "$existing_addresses" ]]; then
  while IFS= read -r address; do
    [[ "$address" == {{q .RegistryIP}} ]] || fail "Registry hostname already maps to another address in /etc/hosts."
  done <<< "$existing_addresses"
else
  printf '%s %s\n' {{q .RegistryIP}} {{q .RegistryHost}} >> /etc/hosts
fi
{{end}}
{{if ne .Host.Node.Type "load-balancer"}}
apt-get install -y conntrack socat ethtool iptables
install -d -m 0755 /opt/cni/bin
cni_directory="$(mktemp -d)"
cni_archive="cni-plugins-linux-$architecture-v1.9.1.tgz"
download_file "https://github.com/containernetworking/plugins/releases/download/v1.9.1/$cni_archive" "$cni_directory/$cni_archive"
download_file "https://github.com/containernetworking/plugins/releases/download/v1.9.1/$cni_archive.sha256" "$cni_directory/$cni_archive.sha256"
(cd "$cni_directory" && sha256sum --check "$cni_archive.sha256")
tar -xzf "$cni_directory/$cni_archive" -C /opt/cni/bin
rm -rf -- "$cni_directory"

swapoff -a
if [[ ! -f /etc/fstab.pre-helmsman ]]; then cp /etc/fstab /etc/fstab.pre-helmsman; fi
sed -i -E '/^[[:space:]]*#/! { /[[:space:]]swap[[:space:]]/ s/^/# helmsman: /; }' /etc/fstab
printf 'overlay\nbr_netfilter\n' > /etc/modules-load.d/helmsman.conf
modprobe overlay
modprobe br_netfilter
cat > /etc/sysctl.d/99-helmsman.conf <<'SYSCTL'
net.bridge.bridge-nf-call-iptables = 1
net.bridge.bridge-nf-call-ip6tables = 1
net.ipv4.ip_forward = 1
SYSCTL
sysctl --system
install -d -m 0755 /etc/apt/keyrings
download_file {{q (printf "https://pkgs.k8s.io/core:/stable:/v%s/deb/Release.key" .Minor)}} /etc/apt/keyrings/helmsman-kubernetes.asc
gpg --batch --yes --dearmor -o /etc/apt/keyrings/helmsman-kubernetes.gpg /etc/apt/keyrings/helmsman-kubernetes.asc
chmod 0644 /etc/apt/keyrings/helmsman-kubernetes.gpg
printf '%s\n' {{q (printf "deb [signed-by=/etc/apt/keyrings/helmsman-kubernetes.gpg] https://pkgs.k8s.io/core:/stable:/v%s/deb/ /" .Minor)}} > /etc/apt/sources.list.d/helmsman-kubernetes.list
{{if eq .Host.Runtime "cri-o"}}
download_file {{q (printf "https://download.opensuse.org/repositories/isv:/cri-o:/stable:/v%s/deb/Release.key" .Minor)}} /etc/apt/keyrings/helmsman-crio.asc
gpg --batch --yes --dearmor -o /etc/apt/keyrings/helmsman-crio.gpg /etc/apt/keyrings/helmsman-crio.asc
chmod 0644 /etc/apt/keyrings/helmsman-crio.gpg
printf '%s\n' {{q (printf "deb [signed-by=/etc/apt/keyrings/helmsman-crio.gpg] https://download.opensuse.org/repositories/isv:/cri-o:/stable:/v%s/deb/ /" .Minor)}} > /etc/apt/sources.list.d/helmsman-crio.list
{{end}}
apt-get update
packages=()
for package in kubelet kubeadm kubectl; do
  selected="$(apt-cache madison "$package" | awk -v version={{q .Version}} 'index($3, version "-") == 1 { print $3 }' | sort -V | tail -n1)"
  [[ -n "$selected" ]] || fail "Selected Kubernetes package version is unavailable: $package {{.Version}}"
  packages+=("$package=$selected")
done
apt-get install -y "${packages[@]}"
apt-mark hold kubelet kubeadm kubectl
[[ "$(kubeadm version -o short)" == {{q (printf "v%s" .Version)}} ]] || fail "Installed kubeadm version differs from the selected version."
{{if eq .Host.Runtime "cri-o"}}
apt-get install -y cri-o
install -d -m 0755 /etc/crio/crio.conf.d
printf '[crio.runtime]\ncgroup_manager = "systemd"\n' > /etc/crio/crio.conf.d/10-helmsman.conf
systemctl enable --now crio
systemctl restart crio
crio --version | awk -v minor={{q .Minor}} '/^(crio version |Version:)/ { if (index($NF, minor ".") == 1 || index($NF, "v" minor ".") == 1) found=1 } END { exit !found }' || fail "CRI-O minor version differs from Kubernetes."
dpkg-query -W cri-o > /var/lib/helmsman-crio.lock
{{else}}
download_directory="$(mktemp -d)"
trap 'rm -rf -- "$download_directory"' EXIT
archive="containerd-{{.ContainerdVersion}}-linux-$architecture.tar.gz"
download_file "https://github.com/containerd/containerd/releases/download/v{{.ContainerdVersion}}/$archive" "$download_directory/$archive"
download_file "https://github.com/containerd/containerd/releases/download/v{{.ContainerdVersion}}/$archive.sha256sum" "$download_directory/$archive.sha256sum"
(cd "$download_directory" && sha256sum --check "$archive.sha256sum")
tar -xzf "$download_directory/$archive" -C /usr/local
download_file "https://github.com/opencontainers/runc/releases/download/v{{.RuncVersion}}/runc.$architecture" "$download_directory/runc.$architecture"
download_file "https://github.com/opencontainers/runc/releases/download/v{{.RuncVersion}}/runc.sha256sum" "$download_directory/runc.sha256sum"
awk -v file="runc.$architecture" '$2 == file { print }' "$download_directory/runc.sha256sum" > "$download_directory/runc-selected.sha256"
(cd "$download_directory" && sha256sum --check runc-selected.sha256)
install -m 0755 "$download_directory/runc.$architecture" /usr/local/sbin/runc
install -d -m 0755 /etc/containerd
if [[ -f /etc/containerd/config.toml && ! -f /etc/containerd/config.toml.pre-helmsman ]]; then
  cp /etc/containerd/config.toml /etc/containerd/config.toml.pre-helmsman
fi
/usr/local/bin/containerd config default | sed -E 's/(SystemdCgroup[[:space:]]*=[[:space:]]*)false/\1true/' > /etc/containerd/config.toml
grep -Eq 'SystemdCgroup[[:space:]]*=[[:space:]]*true' /etc/containerd/config.toml || fail "Unable to enable systemd cgroups."
cat > /etc/systemd/system/containerd.service <<'SERVICE'
[Unit]
Description=containerd container runtime
Documentation=https://containerd.io
After=network.target
[Service]
ExecStart=/usr/local/bin/containerd
Type=notify
Delegate=yes
KillMode=process
Restart=always
RestartSec=5
LimitNOFILE=infinity
TasksMax=infinity
OOMScoreAdjust=-999
[Install]
WantedBy=multi-user.target
SERVICE
systemctl daemon-reload
systemctl enable --now containerd
systemctl restart containerd
rm -rf -- "$download_directory"
trap - EXIT
{{end}}
systemctl enable kubelet
{{if and .Storage (eq .Host.Node.Type "worker")}}
apt-get install -y open-iscsi nfs-common cryptsetup dmsetup
modprobe iscsi_tcp
systemctl enable --now iscsid
{{end}}
{{end}}
{{if and .RegistryHost (ne .RegistryBackend "harbor")}}apt-get install -y apache2-utils
{{end}}
{{if .Bootstrap}}
download_directory="$(mktemp -d)"
trap 'rm -rf -- "$download_directory"' EXIT
archive="helm-{{.HelmVersion}}-linux-$architecture.tar.gz"
download_file "https://get.helm.sh/$archive" "$download_directory/$archive"
download_file "https://get.helm.sh/$archive.sha256sum" "$download_directory/$archive.sha256sum"
(cd "$download_directory" && sha256sum --check "$archive.sha256sum")
tar -xzf "$download_directory/$archive" -C "$download_directory"
install -m 0755 "$download_directory/linux-$architecture/helm" /usr/local/bin/helm
{{end}}
install -d -m 0700 /var/lib/helmsman
printf '%s\n' "$TOPOLOGY_HASH" > /var/lib/helmsman/topology.sha256
{{if ne .Host.Node.Type "load-balancer"}}dpkg-query -W kubelet kubeadm kubectl > /var/lib/helmsman/packages.lock
{{if eq .Host.Runtime "cri-o"}}cat /var/lib/helmsman-crio.lock >> /var/lib/helmsman/packages.lock
{{else}}printf 'containerd {{.ContainerdVersion}}\nrunc {{.RuncVersion}}\n' >> /var/lib/helmsman/packages.lock
{{end}}
{{end}}
printf 'Host prepared: %s\n' {{q .Host.Name}}
