variable "endpoint" {
  type        = string
  description = "Trusted HTTPS Proxmox API endpoint."
  validation {
    condition     = can(regex("^https://[^/]+/$", var.endpoint))
    error_message = "Use https://host:8006/ with a trusted certificate."
  }
}
variable "image_datastore" {
  type    = string
  default = "local"
}
variable "disk_datastore" {
  type    = string
  default = "local-lvm"
}
variable "snippet_datastore" {
  type    = string
  default = "local"
}
variable "bridge" {
  type    = string
  default = "vmbr0"
}
variable "dns_servers" {
  type    = list(string)
  default = ["1.1.1.1", "9.9.9.9"]
  validation {
    condition     = length(var.dns_servers) > 0 && alltrue([for ip in var.dns_servers : can(cidrnetmask("${ip}/32"))])
    error_message = "Specify IPv4 DNS servers."
  }
}
variable "ssh_public_key" {
  type        = string
  description = "Operator SSH public key. Private keys are never Terraform inputs."
  validation {
    condition     = can(regex("^ssh-ed25519 [A-Za-z0-9+/=]+( .*)?$", trimspace(var.ssh_public_key)))
    error_message = "Provide an OpenSSH Ed25519 PUBLIC key."
  }
}
variable "hosts" {
  description = "Names match graph host labels; node is the physical failure domain."
  type = map(object({
    vm_id      = number
    node       = string
    cidr       = string
    gateway    = string
    cores      = number
    memory_mib = number
    disk_gib   = number
    role       = string
  }))
  validation {
    condition     = length(var.hosts) >= 2 && length(var.hosts) <= 100 && length(distinct([for h in var.hosts : h.vm_id])) == length(var.hosts) && length(distinct([for h in var.hosts : split("/", h.cidr)[0]])) == length(var.hosts)
    error_message = "Use 2..100 hosts with unique VM IDs and addresses."
  }
  validation {
    condition     = alltrue([for name, h in var.hosts : can(regex("^[a-z][a-z0-9-]{0,61}[a-z0-9]$", name)) && h.vm_id >= 100 && h.vm_id <= 999999999 && floor(h.vm_id) == h.vm_id && h.node != "" && contains(["control-plane", "worker"], h.role) && h.cores >= 2 && floor(h.cores) == h.cores && h.memory_mib >= (h.role == "control-plane" ? 4096 : 2048) && h.disk_gib >= 24 && floor(h.disk_gib) == h.disk_gib])
    error_message = "Check names, integer VM IDs/CPU/disk, roles and CPU/RAM/disk minimums."
  }
  validation {
    condition     = alltrue([for h in var.hosts : try(can(cidrnetmask(h.cidr)) && tonumber(split("/", h.cidr)[1]) >= 8 && tonumber(split("/", h.cidr)[1]) <= 30 && cidrhost(h.cidr, 0) != split("/", h.cidr)[0] && cidrhost(h.cidr, -1) != split("/", h.cidr)[0] && cidrhost("${h.gateway}/${split("/", h.cidr)[1]}", 0) == cidrhost(h.cidr, 0) && h.gateway != split("/", h.cidr)[0] && h.gateway != cidrhost(h.cidr, 0) && h.gateway != cidrhost(h.cidr, -1), false)])
    error_message = "Use usable static IPv4 addresses and gateways in the same /8../30 subnet."
  }
  validation {
    condition     = length([for h in var.hosts : h if h.role == "control-plane"]) > 0 && length([for h in var.hosts : h if h.role == "worker"]) > 0
    error_message = "At least one control-plane and one worker are required."
  }
}
