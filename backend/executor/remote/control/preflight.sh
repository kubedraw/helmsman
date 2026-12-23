set -euo pipefail
export LC_ALL=C

# Only fixed result tokens are returned. The executor rejects missing or unknown results.
reject() {
    printf '%s\n' "$1"
    exit 0
}

ip_address=$1
data_dir=$2

[[ "$EUID" == 0 ]] || reject privileges
source /etc/os-release || reject os
case "${ID:-}" in
    ubuntu|debian) ;;
    *) reject os ;;
esac
[[ -d /run/systemd/system ]] || reject systemd
for cmd in bash tar setsid ps ip stat realpath awk cut grep find; do
    command -v "$cmd" >/dev/null || reject commands
done

addresses=$(ip -o -4 addr show | awk '{print $4}' | cut -d/ -f1) || reject ip
grep -Fx -- "$ip_address" <<< "$addresses" >/dev/null || reject ip

for marker in /var/lib/helmsman/topology.sha256 /etc/kubernetes/admin.conf /etc/kubernetes/kubelet.conf /etc/kubernetes/manifests/etcd.yaml; do
    [[ ! -e "$marker" && ! -L "$marker" ]] || reject existing_installation
done

if [[ -n "$data_dir" ]]; then
    resolved=$(realpath -m -- "$data_dir") || reject etcd_directory
    [[ "$resolved" == "$data_dir" && ! -L "$data_dir" ]] || reject etcd_directory
    if [[ -e "$data_dir" ]]; then
        [[ -d "$data_dir" ]] || reject etcd_directory
        contents=$(find "$data_dir" -mindepth 1 -maxdepth 1 -print -quit) || reject etcd_directory
        [[ -z "$contents" ]] || reject etcd_data
    fi
fi

printf 'verified\n'
