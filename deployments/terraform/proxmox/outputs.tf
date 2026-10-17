output "cloud_init_documents" {
  value       = local.cloud_init
  description = "Public-key-only snippets. Upload to each node's trusted console before apply."
}
output "inventory_draft" {
  description = "Incomplete: add console-verified SSH fingerprints and explicit user/team grants."
  value = {
    known_hosts_file = "/run/helmsman/inventory/known_hosts"
    hosts = [for name, h in var.hosts : {
      id              = "proxmox-${h.node}-${h.vm_id}"
      graph_ip        = split("/", h.cidr)[0]
      address         = split("/", h.cidr)[0]
      port            = 22
      user            = "helmsman"
      key_file        = "/run/helmsman/inventory/client-key"
      host_key_sha256 = ""
      failure_domain  = h.node
      allowed_users   = []
      allowed_teams   = []
      timeout_seconds = 1800
    }]
  }
}
