package generator

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

const harborVersion = "1.19.2"
const certManagerVersion = "v1.21.2"
const prometheusVersion = "92.2.0"
const victoriaMetricsVersion = "0.95.1"
const lokiVersion = "7.3.0"
const grafanaVersion = "13.4.0"
const alloyVersion = "1.13.1"
const registryImage = "registry:3.1.2"
const zotImage = "ghcr.io/project-zot/zot:v2.1.22"

func (b *bundle) clusterDomain() string {
	if n := b.find("dns"); n != nil {
		return property(*n, "domain")
	}
	return "cluster.local"
}
func (b *bundle) affinity(app string) map[string]any {
	topology := "kubernetes.io/hostname"
	if b.result.Ha.Enabled {
		topology = "topology.kubernetes.io/zone"
	}
	return map[string]any{"podAntiAffinity": map[string]any{"requiredDuringSchedulingIgnoredDuringExecution": []any{
		map[string]any{"topologyKey": topology, "labelSelector": map[string]any{"matchLabels": map[string]string{"app.kubernetes.io/name": app}}},
	}}}
}
func (b *bundle) helmFiles(n api.Node, prefix, release, repo, url, chart, version, namespace string, values map[string]any) []string {
	b.add(prefix+"values.yaml", "config", n.ID, "0644", yamlText(values))
	return []string{
		"helm repo add " + quote(repo) + " " + quote(url) + " --force-update",
		"helm repo update " + quote(repo),
		"helm upgrade --install " + quote(release) + " " + quote(repo+"/"+chart) + " --version " + quote(version) + " --namespace " + quote(namespace) + " --create-namespace -f \"$SCRIPT_DIR/values.yaml\" --wait --timeout 10m --atomic",
	}
}
func (b *bundle) addClusterComponent(n api.Node) (string, error) {
	prefix := "cluster/" + string(n.Type) + "/"
	commands := []string{}
	switch n.Type {
	case "cni":
		if property(n, "provider") == "calico" {
			encapsulation := map[string]string{"vxlan": "VXLAN", "ipip": "IPIP", "none": "None"}[property(n, "encapsulation")]
			bgp := "Disabled"
			if encapsulation != "VXLAN" {
				bgp = "Enabled"
			}
			values := map[string]any{
				"installation": map[string]any{"calicoNetwork": map[string]any{"nodeAddressAutodetectionV4": map[string]string{"kubernetes": "NodeInternalIP"}, "bgp": bgp, "ipPools": []any{map[string]any{"cidr": property(n, "podCidr"), "blockSize": 24, "encapsulation": encapsulation, "natOutgoing": "Enabled", "nodeSelector": "all()"}}}},
				"tolerations":  []any{map[string]string{"key": "node-role.kubernetes.io/control-plane", "operator": "Exists", "effect": "NoSchedule"}},
			}
			commands = b.helmFiles(n, prefix, "calico", "projectcalico", "https://docs.tigera.io/calico/charts", "tigera-operator", "v"+property(n, "version"), "tigera-operator", values)
			apiVersion := "admissionregistration.k8s.io/v1/MutatingAdmissionPolicy"
			if b.minor == "1.35" {
				apiVersion = "admissionregistration.k8s.io/v1beta1/MutatingAdmissionPolicy"
			}
			commands = append(commands[:2], append([]string{
				"helm template calico-crds projectcalico/projectcalico.org.v3 --version " + quote("v"+property(n, "version")) + " --api-versions " + quote(apiVersion) + " | kubectl apply --server-side -f -",
			}, commands[2:]...)...)
			commands = append(commands, "kubectl wait --for=condition=Available tigerastatus/calico --timeout=10m")
		} else {
			routing := "tunnel"
			if property(n, "encapsulation") == "none" {
				routing = "native"
			}
			values := map[string]any{
				"autoDirectNodeRoutes": routing == "native", "routingMode": routing, "tunnelProtocol": "vxlan", "ipv4NativeRoutingCIDR": property(n, "podCidr"),
				"kubeProxyReplacement": false, "k8sServiceHost": strings.Split(b.result.ApiEndpoint, ":")[0], "k8sServicePort": strings.Split(b.result.ApiEndpoint, ":")[1],
				"ipam":     map[string]any{"mode": "kubernetes"},
				"operator": map[string]any{"replicas": 1, "tolerations": []any{map[string]string{"key": "node-role.kubernetes.io/control-plane", "operator": "Exists", "effect": "NoSchedule"}}},
			}
			commands = b.helmFiles(n, prefix, "cilium", "cilium", "https://helm.cilium.io", "cilium", property(n, "version"), "kube-system", values)
			commands = append(commands, "kubectl -n kube-system rollout status daemonset/cilium --timeout=10m")
		}
	case "ingress":
		namespace := "traefik"
		commands = append(commands, "kubectl create namespace traefik --dry-run=client -o yaml | kubectl apply -f -")
		tls := property(n, "tls")
		if tls == "manual" {
			commands = append(commands,
				"[[ -f \"$BUNDLE/secrets/ingress/tls.crt\" && -f \"$BUNDLE/secrets/ingress/tls.key\" ]] || fail \"Supply secrets/ingress/tls.crt and tls.key for manual TLS.\"",
				"openssl x509 -in \"$BUNDLE/secrets/ingress/tls.crt\" -noout -checkhost "+quote(property(n, "tlsDomain"))+" >/dev/null",
				"kubectl -n traefik create secret tls helmsman-ingress-tls --cert=\"$BUNDLE/secrets/ingress/tls.crt\" --key=\"$BUNDLE/secrets/ingress/tls.key\" --dry-run=client -o yaml | kubectl apply -f -",
			)
		} else if tls == "cert-manager" {
			commands = append(commands,
				"helm repo add jetstack https://charts.jetstack.io --force-update", "helm repo update jetstack",
				"helm upgrade --install cert-manager jetstack/cert-manager --version "+quote(certManagerVersion)+" --namespace cert-manager --create-namespace --set crds.enabled=true --wait --timeout 10m --atomic",
			)
			issuer := map[string]any{"apiVersion": "cert-manager.io/v1", "kind": "ClusterIssuer", "metadata": map[string]string{"name": "helmsman-selfsigned"}, "spec": map[string]any{"selfSigned": map[string]any{}}}
			certificate := map[string]any{"apiVersion": "cert-manager.io/v1", "kind": "Certificate", "metadata": map[string]string{"name": "helmsman-ingress", "namespace": namespace}, "spec": map[string]any{
				"secretName": "helmsman-ingress-tls", "dnsNames": []string{property(n, "tlsDomain")}, "issuerRef": map[string]string{"name": "helmsman-selfsigned", "kind": "ClusterIssuer"},
			}}
			b.add(prefix+"certificate.yaml", "manifest", n.ID, "0644", yamlText(issuer)+"---\n"+yamlText(certificate))
			commands = append(commands, "kubectl apply -f \"$SCRIPT_DIR/certificate.yaml\"", "kubectl -n traefik wait --for=condition=Ready certificate/helmsman-ingress --timeout=5m")
			b.response.Warnings = append(b.response.Warnings, api.FieldError{Field: "nodes", Message: "Ingress cert-manager mode creates a self-signed lab certificate. Configure a trusted issuer before public exposure."})
		}
		values := map[string]any{
			"deployment": map[string]int{"replicas": number(n, "replicas")}, "affinity": b.affinity("traefik"),
			"service": map[string]string{"type": "NodePort"},
			"ports":   map[string]any{"web": map[string]any{"nodePort": 30080}, "websecure": map[string]any{"nodePort": 30443, "expose": map[string]bool{"default": tls != "none"}}},
		}
		commands = append(commands, b.helmFiles(n, prefix, "traefik", "traefik", "https://traefik.github.io/charts", "traefik", property(n, "version"), namespace, values)...)
		if tls != "none" {
			store := map[string]any{"apiVersion": "traefik.io/v1alpha1", "kind": "TLSStore", "metadata": map[string]string{"name": "default", "namespace": namespace}, "spec": map[string]any{"defaultCertificate": map[string]string{"secretName": "helmsman-ingress-tls"}}}
			b.add(prefix+"tls-store.yaml", "manifest", n.ID, "0644", yamlText(store))
			commands = append(commands, "kubectl apply -f \"$SCRIPT_DIR/tls-store.yaml\"")
		}
	case "storage":
		replicas := number(n, "replicas")
		values := map[string]any{"persistence": map[string]any{"defaultClass": false, "defaultClassReplicaCount": replicas}, "defaultSettings": map[string]any{
			"defaultReplicaCount": replicas, "defaultDataPath": "/var/lib/longhorn", "createDefaultDiskLabeledNodes": true, "replicaSoftAntiAffinity": false, "replicaZoneSoftAntiAffinity": !b.result.Ha.Enabled,
		}}
		commands = b.helmFiles(n, prefix, "longhorn", "longhorn", "https://charts.longhorn.io", "longhorn", property(n, "version"), "longhorn-system", values)
		parameters := map[string]string{"numberOfReplicas": fmt.Sprint(replicas), "staleReplicaTimeout": "2880", "replicaSoftAntiAffinity": "disabled"}
		if b.result.Ha.Enabled {
			parameters["replicaZoneSoftAntiAffinity"] = "disabled"
		}
		sc := map[string]any{"apiVersion": "storage.k8s.io/v1", "kind": "StorageClass", "metadata": map[string]string{"name": "helmsman-longhorn"}, "provisioner": "driver.longhorn.io", "allowVolumeExpansion": true, "reclaimPolicy": property(n, "reclaim"), "volumeBindingMode": "Immediate", "parameters": parameters}
		pvc := map[string]any{"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": map[string]string{"name": "cluster-data", "namespace": "default"}, "spec": map[string]any{"accessModes": []string{"ReadWriteOnce"}, "storageClassName": "helmsman-longhorn", "resources": map[string]any{"requests": map[string]string{"storage": fmt.Sprintf("%dGi", number(n, "capacity"))}}}}
		b.add(prefix+"storage.yaml", "manifest", n.ID, "0644", yamlText(sc)+"---\n"+yamlText(pvc))
		commands = append(commands, "kubectl apply -f \"$SCRIPT_DIR/storage.yaml\"", "kubectl wait --for=jsonpath='{.status.phase}'=Bound pvc/cluster-data --timeout=10m")
	case "dns":
		commands = append(commands, fmt.Sprintf("kubectl -n kube-system scale deployment/coredns --replicas=%d", number(n, "replicas")))
		patch := map[string]any{"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"affinity": b.affinity("coredns")}}}}
		// kubeadm's CoreDNS selector is k8s-app, not app.kubernetes.io/name.
		topology := "kubernetes.io/hostname"
		if b.result.Ha.Enabled {
			topology = "topology.kubernetes.io/zone"
		}
		patch["spec"].(map[string]any)["template"].(map[string]any)["spec"] = map[string]any{"affinity": map[string]any{"podAntiAffinity": map[string]any{"requiredDuringSchedulingIgnoredDuringExecution": []any{
			map[string]any{"topologyKey": topology, "labelSelector": map[string]any{"matchLabels": map[string]string{"k8s-app": "kube-dns"}}},
		}}}}
		b.add(prefix+"patch.yaml", "config", n.ID, "0644", yamlText(patch))
		commands = append(commands, "kubectl -n kube-system patch deployment coredns --type=merge --patch-file \"$SCRIPT_DIR/patch.yaml\"", "kubectl -n kube-system rollout status deployment/coredns --timeout=10m")
	case "registry":
		commands = b.registryCommands(n, prefix)
	case "monitoring":
		commands = b.monitoringCommands(n, prefix)
	}
	file := prefix + "install.sh"
	data := b.context()
	data["Commands"] = commands
	data["WaitWorkers"] = n.Type != "cni"
	data["WorkerNodes"] = b.members("worker")
	if err := b.script(file, n.ID, "cluster.sh", data); err != nil {
		return "", err
	}
	return file, nil
}

func (b *bundle) registryCommands(n api.Node, prefix string) []string {
	namespace := "registry"
	commands := []string{
		"kubectl create namespace registry --dry-run=client -o yaml | kubectl apply -f -",
		"[[ -f \"$BUNDLE/secrets/registry/tls.crt\" && -f \"$BUNDLE/secrets/registry/tls.key\" ]] || fail \"Generate and securely copy registry TLS files first.\"",
		"kubectl -n registry create secret tls helmsman-registry-tls --cert=\"$BUNDLE/secrets/registry/tls.crt\" --key=\"$BUNDLE/secrets/registry/tls.key\" --dry-run=client -o yaml | kubectl apply -f -",
	}
	persistent := b.find("storage") != nil
	if !persistent {
		b.response.Warnings = append(b.response.Warnings, api.FieldError{Field: "nodes", Message: "Registry has no storage component; its data is ephemeral."})
	}
	if property(n, "backend") == "harbor" {
		commands = append(commands, "kubectl -n registry create secret generic helmsman-harbor-admin --from-file=HARBOR_ADMIN_PASSWORD=\"$BUNDLE/secrets/registry/admin-password\" --dry-run=client -o yaml | kubectl apply -f -")
		persistence := map[string]any{"enabled": persistent}
		if persistent {
			claim := map[string]any{}
			for _, key := range []string{"registry", "jobservice", "database", "redis", "trivy"} {
				value := map[string]any{"storageClass": "helmsman-longhorn", "size": "10Gi"}
				if key == "jobservice" {
					value = map[string]any{"jobLog": value}
				}
				claim[key] = value
			}
			persistence["persistentVolumeClaim"] = claim
		}
		values := map[string]any{
			"expose":                      map[string]any{"type": "nodePort", "tls": map[string]any{"enabled": true, "certSource": "secret", "secret": map[string]string{"secretName": "helmsman-registry-tls"}}, "nodePort": map[string]any{"ports": map[string]any{"https": map[string]int{"port": 443, "nodePort": number(n, "port")}}}},
			"externalURL":                 fmt.Sprintf("https://%s:%d", property(n, "host"), number(n, "port")),
			"existingSecretAdminPassword": "helmsman-harbor-admin", "existingSecretAdminPasswordKey": "HARBOR_ADMIN_PASSWORD", "persistence": persistence,
		}
		return append(commands, b.helmFiles(n, prefix, "harbor", "harbor", "https://helm.goharbor.io", "harbor", harborVersion, namespace, values)...)
	}
	commands = append(commands, "need_commands htpasswd", "install -d -m 0700 \"$BUNDLE/state\"", "htpasswd -Bni admin < \"$BUNDLE/secrets/registry/admin-password\" > \"$BUNDLE/state/registry.htpasswd\"", "kubectl -n registry create secret generic helmsman-registry-auth --from-file=htpasswd=\"$BUNDLE/state/registry.htpasswd\" --dry-run=client -o yaml | kubectl apply -f -")
	image := registryImage
	config := yamlText(map[string]any{"version": "0.1", "storage": map[string]any{"filesystem": map[string]string{"rootdirectory": "/var/lib/registry"}}, "http": map[string]any{"addr": ":5000", "tls": map[string]string{"certificate": "/tls/tls.crt", "key": "/tls/tls.key"}}, "auth": map[string]any{"htpasswd": map[string]string{"realm": "Helmsman registry", "path": "/auth/htpasswd"}}})
	filename := "config.yml"
	mountPath := "/etc/distribution/config.yml"
	args := []string{"serve", mountPath}
	if property(n, "backend") == "zot" {
		image = zotImage
		filename = "config.json"
		mountPath = "/etc/zot/config.json"
		args = []string{"serve", mountPath}
		body, _ := json.MarshalIndent(map[string]any{"distSpecVersion": "1.1.1", "storage": map[string]string{"rootDirectory": "/var/lib/registry"}, "http": map[string]any{"address": "0.0.0.0", "port": "5000", "tls": map[string]string{"cert": "/tls/tls.crt", "key": "/tls/tls.key"}, "auth": map[string]any{"htpasswd": map[string]string{"path": "/auth/htpasswd"}}}}, "", "  ")
		config = string(body)
	}
	selector := map[string]string{"app": "helmsman-registry"}
	configmap := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]string{"name": "helmsman-registry", "namespace": namespace}, "data": map[string]string{filename: config}}
	volume := map[string]any{"name": "data", "emptyDir": map[string]any{}}
	manifests := yamlText(configmap)
	if persistent {
		volume = map[string]any{"name": "data", "persistentVolumeClaim": map[string]string{"claimName": "helmsman-registry"}}
		pvc := map[string]any{"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": map[string]string{"name": "helmsman-registry", "namespace": namespace}, "spec": map[string]any{"accessModes": []string{"ReadWriteOnce"}, "storageClassName": "helmsman-longhorn", "resources": map[string]any{"requests": map[string]string{"storage": "20Gi"}}}}
		manifests += "---\n" + yamlText(pvc)
	}
	pod := map[string]any{"containers": []any{map[string]any{
		"name": "registry", "image": image, "args": args, "ports": []any{map[string]any{"name": "https", "containerPort": 5000}},
		"volumeMounts": []any{map[string]any{"name": "data", "mountPath": "/var/lib/registry"}, map[string]any{"name": "tls", "mountPath": "/tls", "readOnly": true}, map[string]any{"name": "auth", "mountPath": "/auth", "readOnly": true}, map[string]any{"name": "config", "mountPath": mountPath, "subPath": filename, "readOnly": true}},
	}}, "volumes": []any{volume, map[string]any{"name": "tls", "secret": map[string]string{"secretName": "helmsman-registry-tls"}}, map[string]any{"name": "auth", "secret": map[string]string{"secretName": "helmsman-registry-auth"}}, map[string]any{"name": "config", "configMap": map[string]string{"name": "helmsman-registry"}}}}
	deployment := map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]string{"name": "helmsman-registry", "namespace": namespace}, "spec": map[string]any{"replicas": 1, "strategy": map[string]string{"type": "Recreate"}, "selector": map[string]any{"matchLabels": selector}, "template": map[string]any{"metadata": map[string]any{"labels": selector}, "spec": pod}}}
	service := map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": map[string]string{"name": "helmsman-registry", "namespace": namespace}, "spec": map[string]any{"type": "NodePort", "selector": selector, "ports": []any{map[string]any{"name": "https", "port": 443, "targetPort": 5000, "nodePort": number(n, "port")}}}}
	manifests += "---\n" + yamlText(deployment) + "---\n" + yamlText(service)
	b.add(prefix+"registry.yaml", "manifest", n.ID, "0644", manifests)
	return append(commands, "kubectl apply -f \"$SCRIPT_DIR/registry.yaml\"", "kubectl -n registry rollout status deployment/helmsman-registry --timeout=10m")
}
func (b *bundle) monitoringCommands(n api.Node, prefix string) []string {
	commands := []string{"kubectl create namespace monitoring --dry-run=client -o yaml | kubectl apply -f -"}
	stack := property(n, "stack")
	values := map[string]any{}
	repo, url, chart, version, release := "prometheus-community", "https://prometheus-community.github.io/helm-charts", "kube-prometheus-stack", prometheusVersion, "monitoring"
	admin := map[string]string{"existingSecret": "helmsman-monitoring-admin", "userKey": "admin-user", "passwordKey": "admin-password"}
	if stack == "kube-prometheus" {
		values["grafana"] = map[string]any{"admin": admin}
		spec := map[string]any{"retention": fmt.Sprintf("%dd", number(n, "retention"))}
		if b.find("storage") != nil {
			spec["storageSpec"] = map[string]any{"volumeClaimTemplate": map[string]any{"spec": map[string]any{"storageClassName": "helmsman-longhorn", "accessModes": []string{"ReadWriteOnce"}, "resources": map[string]any{"requests": map[string]string{"storage": "20Gi"}}}}}
		}
		values["prometheus"] = map[string]any{"prometheusSpec": spec}
	} else if stack == "victoria-metrics" {
		repo, url, chart, version = "victoriametrics", "https://victoriametrics.github.io/helm-charts", "victoria-metrics-k8s-stack", victoriaMetricsVersion
		spec := map[string]any{"retentionPeriod": fmt.Sprintf("%dd", number(n, "retention"))}
		if b.find("storage") != nil {
			spec["storage"] = map[string]any{"storageClassName": "helmsman-longhorn", "accessModes": []string{"ReadWriteOnce"}, "resources": map[string]any{"requests": map[string]string{"storage": "20Gi"}}}
		}
		values["vmsingle"] = map[string]any{"spec": spec}
		values["grafana"] = map[string]any{"admin": admin}
	} else {
		return b.lokiCommands(n, prefix, commands, admin)
	}
	commands = append(commands,
		"kubectl -n monitoring create secret generic helmsman-monitoring-admin --from-literal=admin-user=admin --from-file=admin-password=\"$BUNDLE/secrets/monitoring/admin-password\" --dry-run=client -o yaml | kubectl apply -f -",
	)
	return append(commands, b.helmFiles(n, prefix, release, repo, url, chart, version, "monitoring", values)...)
}
func (b *bundle) lokiCommands(n api.Node, prefix string, commands []string, admin map[string]string) []string {
	persistence := map[string]any{"enabled": b.find("storage") != nil, "storageClass": "helmsman-longhorn", "size": "20Gi"}
	values := map[string]any{
		"deploymentMode": "SingleBinary", "singleBinary": map[string]any{"replicas": 1, "persistence": persistence},
		"read": map[string]int{"replicas": 0}, "write": map[string]int{"replicas": 0}, "backend": map[string]int{"replicas": 0},
		"loki": map[string]any{
			"auth_enabled": false, "commonConfig": map[string]int{"replication_factor": 1},
			"storage":       map[string]string{"type": "filesystem"},
			"schemaConfig":  map[string]any{"configs": []any{map[string]any{"from": "2024-04-01", "store": "tsdb", "object_store": "filesystem", "schema": "v13", "index": map[string]string{"prefix": "loki_index_", "period": "24h"}}}},
			"limits_config": map[string]string{"retention_period": fmt.Sprintf("%dh", number(n, "retention")*24)},
			"compactor":     map[string]any{"retention_enabled": true, "delete_request_store": "filesystem", "working_directory": "/var/loki/compactor"},
		},
	}
	commands = append(commands, b.helmFiles(n, prefix, "loki", "grafana", "https://grafana.github.io/helm-charts", "loki", lokiVersion, "monitoring", values)...)
	datasource := map[string]any{"apiVersion": 1, "datasources": []any{map[string]any{"name": "Loki", "type": "loki", "access": "proxy", "url": "http://loki-gateway.monitoring.svc." + b.clusterDomain(), "isDefault": true}}}
	b.add(prefix+"grafana-values.yaml", "config", n.ID, "0644", yamlText(map[string]any{"admin": admin, "datasources": map[string]any{"datasources.yaml": datasource}}))
	commands = append(commands,
		"kubectl -n monitoring create secret generic helmsman-monitoring-admin --from-literal=admin-user=admin --from-file=admin-password=\"$BUNDLE/secrets/monitoring/admin-password\" --dry-run=client -o yaml | kubectl apply -f -",
		"helm repo add grafana-community https://grafana-community.github.io/helm-charts --force-update", "helm repo update grafana-community",
		"helm upgrade --install grafana grafana-community/grafana --version "+quote(grafanaVersion)+" --namespace monitoring -f \"$SCRIPT_DIR/grafana-values.yaml\" --wait --timeout 10m --atomic",
	)
	alloy := fmt.Sprintf(`discovery.kubernetes "pods" {
  role = "pod"
  selectors {
    role = "pod"
    field = "spec.nodeName=" + sys.env("HOSTNAME")
  }
}
loki.source.kubernetes "pods" {
  targets = discovery.kubernetes.pods.targets
  forward_to = [loki.write.default.receiver]
}
loki.write "default" {
  endpoint {
    url = "http://loki-gateway.monitoring.svc.%s/loki/api/v1/push"
  }
}
`, b.clusterDomain())
	b.add(prefix+"alloy-values.yaml", "config", n.ID, "0644", yamlText(map[string]any{"controller": map[string]string{"type": "daemonset"}, "alloy": map[string]any{"configMap": map[string]any{"content": alloy}, "extraEnv": []any{map[string]any{"name": "HOSTNAME", "valueFrom": map[string]any{"fieldRef": map[string]string{"fieldPath": "spec.nodeName"}}}}}}))
	commands = append(commands, "helm upgrade --install alloy grafana/alloy --version "+quote(alloyVersion)+" --namespace monitoring -f \"$SCRIPT_DIR/alloy-values.yaml\" --wait --timeout 10m --atomic")
	return commands
}
