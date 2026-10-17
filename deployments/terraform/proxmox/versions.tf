terraform {
  required_version = ">= 1.16.5, < 2.0"
  required_providers {
    proxmox = { source = "bpg/proxmox", version = "= 0.114.0" }
  }
}
provider "proxmox" {
  endpoint = var.endpoint
  insecure = false
  min_tls  = "1.3"
  # Credentials come only from PROXMOX_VE_API_TOKEN. No provider SSH is used.
}
