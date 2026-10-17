# Installation bundle

Topology revision: {{.Hash}}
Kubernetes: {{.Version}}

This bundle targets fresh Ubuntu/Debian VMs with systemd, amd64 or arm64, root access and Internet access to the pinned repositories. VM creation and disk/network allocation are performed by the operator, for example in local Proxmox. The bundle does not provision VMs or dispatch SSH jobs.

Extract the archive into an installation directory on each appropriate VM. Host actions verify the declared IP before changing configuration. Preserve file permissions. Review manifest.json for file SHA-256 values and the exact dependency plan. Scripts install a new cluster; automatic reset and upgrades are not performed.

## Hosts
| Name | IP | Component | Runtime |
| --- | --- | --- | --- |
{{range .Hosts}}| {{.Name}} | {{.IP}} | {{.Node.Type}} | {{.Runtime}} |
{{end}}
CPU and memory settings are minimum checks for workers, not requests to create VMs. Longhorn capacity is the cluster-data PVC size in GiB; allocate disk space for the configured replicas. LB memberIps are physical IPs. vip is a separate shared address; reserve it and permit VRRP protocol 112 between members.

## Order
Run each step on the indicated host only after its dependencies complete. Steps in the same stage may run in parallel.
| Stage | Target IP | Action | Script |
| --- | --- | --- | --- |
{{range .Steps}}| {{.Stage}} | {{.Host}} | {{.Title}} | {{.ArtifactPath}} |
{{end}}
Cluster component scripts run on bootstrap {{.Bootstrap.Name}} ({{.Bootstrap.IP}}) with /etc/kubernetes/admin.conf.

Examples:

    sudo bash run.sh {{.Bootstrap.Name}} prepare
    sudo bash run.sh {{.Bootstrap.Name}} init
    sudo bash run.sh cluster cni

Prepare LB and external etcd first when present. Prepare the other hosts before init/join. Follow the manifest plan for joins and addons. After all steps:

    sudo bash run.sh cluster finalize

## Runtime secrets
For external etcd, registry or Grafana, run this once on a trusted operator machine with openssl:

    bash run.sh operator pki

Private files are created under secrets with restrictive permissions. Keep secrets/etcd/authority/ca.key and secrets/registry/authority/ca.key on the operator machine. Copy only secrets/etcd/members/HOST to the corresponding etcd VM; copy secrets/etcd/client to control-plane VMs. Registry preparation needs only secrets/registry/ca.crt on hosts; its install action needs tls.crt/tls.key/admin-password on bootstrap. Grafana installation needs secrets/monitoring/admin-password.

Bootstrap init creates state/join.env with a fresh two-hour token, pinned CA hash and, for HA, the certificate upload key. This file is not part of the API response. Securely transfer it to each joining VM and install it as root, mode 0600:

    sudo install -o root -g root -m 0600 transferred-join.env /var/lib/helmsman/join.env
    sudo bash join.sh TARGET_HOSTNAME /var/lib/helmsman/join.env

Refresh expired credentials on bootstrap:

    sudo bash run.sh {{.Bootstrap.Name}} refresh-join

Never commit runtime secrets, kubeconfig or join credentials. The parser validates fields and does not source or execute the credentials file. Do not copy entire private PKI folders to every host.

## Component configuration
containerd and runc binaries are pinned and checksum-verified. CRI-O comes from the selected Kubernetes minor repository; the installed package version is recorded in each host packages.lock. Kubelet uses systemd cgroups. Kubernetes packages match the selected patch and are held.

CNI provider, version, CIDR and encapsulation are selected from the catalog. Native routing requires routed Pod connectivity or a shared L2 network. Helm releases use explicit versions and generated values files.

Ingress uses NodePorts 30080/30443. Manual TLS requires secrets/ingress/tls.crt and tls.key for the selected TLS Domain before installation. cert-manager mode creates a self-signed lab certificate; use a trusted issuer for public traffic.

Registry uses the selected HTTPS NodePort. Hosts map the declared registry name to the first worker IP and trust the generated CA. The admin password is stored only in runtime secrets. Configure project access and imagePullSecrets for private repositories.

Storage config creates the selected StorageClass and cluster-data PVC. CoreDNS domain is part of kubeadm configuration; replica count is configured after workers join. Monitoring retention is reflected in chart values. Services without storage use ephemeral data.

Opening external ports, network reachability and Proxmox VM management remain operator responsibilities.
