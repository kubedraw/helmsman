locals {
  nodes = toset([for host in var.hosts : host.node])
  cloud_init = { for name, host in var.hosts : name => "#cloud-config\n${yamlencode({
    hostname         = name
    manage_etc_hosts = true
    disable_root     = true
    ssh_pwauth       = false
    ssh_deletekeys   = true
    ssh_genkeytypes  = ["ed25519"]
    users = [{
      name                = "helmsman"
      groups              = ["sudo"]
      shell               = "/bin/bash"
      lock_passwd         = true
      sudo                = "ALL=(ALL) NOPASSWD:ALL"
      ssh_authorized_keys = [trimspace(var.ssh_public_key)]
    }]
    package_update = true
    packages       = ["qemu-guest-agent", "sudo", "procps", "iproute2", "util-linux", "curl", "ca-certificates"]
    runcmd         = [["systemctl", "enable", "--now", "qemu-guest-agent"]]
  })}" }
}
resource "proxmox_download_file" "ubuntu" {
  for_each            = local.nodes
  node_name           = each.value
  datastore_id        = var.image_datastore
  content_type        = "import"
  file_name           = "helmsman-noble-20260926-amd64.qcow2"
  url                 = "https://cloud-images.ubuntu.com/noble/20260926/noble-server-cloudimg-amd64.img"
  checksum_algorithm  = "sha256"
  checksum            = "6a81c37564db9b1ee84e141922625e1d7c5b389b99bb3c572e0243607d5bb4d2"
  verify              = true
  overwrite           = false
  overwrite_unmanaged = false
}
resource "proxmox_virtual_environment_vm" "host" {
  for_each            = var.hosts
  name                = each.key
  node_name           = each.value.node
  vm_id               = each.value.vm_id
  description         = "Dedicated Helmsman lab host; role: ${each.value.role}"
  tags                = ["helmsman", "terraform", each.value.role]
  on_boot             = true
  started             = true
  stop_on_destroy     = false
  timeout_create      = 900
  timeout_shutdown_vm = 180
  scsi_hardware       = "virtio-scsi-single"
  cpu {
    cores = each.value.cores
    type  = "x86-64-v2-AES"
  }
  memory { dedicated = each.value.memory_mib }
  agent {
    enabled = true
    timeout = "15m"
    wait_for_ip { ipv4 = true }
  }
  disk {
    datastore_id = var.disk_datastore
    import_from  = proxmox_download_file.ubuntu[each.value.node].id
    interface    = "scsi0"
    size         = each.value.disk_gib
    iothread     = true
    discard      = "on"
  }
  network_device {
    bridge = var.bridge
    model  = "virtio"
  }
  initialization {
    datastore_id      = var.disk_datastore
    user_data_file_id = "${var.snippet_datastore}:snippets/helmsman-${each.key}.yaml"
    dns { servers = var.dns_servers }
    ip_config {
      ipv4 {
        address = each.value.cidr
        gateway = each.value.gateway
      }
    }
  }
  operating_system { type = "l26" }
  serial_device {}
  lifecycle { prevent_destroy = true }
}
