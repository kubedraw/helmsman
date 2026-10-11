mock_provider "proxmox" {}
variables {
  endpoint       = "https://pve.example.test:8006/"
  ssh_public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA fixture"
  hosts = {
    cp-01     = { vm_id = 9101, node = "pve1", cidr = "192.168.50.10/24", gateway = "192.168.50.1", cores = 2, memory_mib = 4096, disk_gib = 32, role = "control-plane" }
    worker-01 = { vm_id = 9102, node = "pve1", cidr = "192.168.50.11/24", gateway = "192.168.50.1", cores = 2, memory_mib = 2048, disk_gib = 32, role = "worker" }
  }
}
run "valid_lab" {
  command = plan
  assert {
    condition     = length(output.inventory_draft.hosts) == 2 && alltrue([for h in output.inventory_draft.hosts : h.failure_domain == "pve1"])
    error_message = "Same physical node must have the same failure domain."
  }
  assert {
    condition     = alltrue([for doc in output.cloud_init_documents : strcontains(doc, "ssh_pwauth") && strcontains(doc, "qemu-guest-agent") && !strcontains(doc, "PRIVATE KEY")])
    error_message = "Cloud-init needs guest agent and public-key-only access."
  }
}
run "duplicate_addresses" {
  command = plan
  variables {
    hosts = {
      cp-01     = { vm_id = 9101, node = "pve1", cidr = "192.168.50.10/24", gateway = "192.168.50.1", cores = 2, memory_mib = 4096, disk_gib = 32, role = "control-plane" }
      worker-01 = { vm_id = 9102, node = "pve1", cidr = "192.168.50.10/24", gateway = "192.168.50.1", cores = 2, memory_mib = 2048, disk_gib = 32, role = "worker" }
    }
  }
  expect_failures = [var.hosts]
}
run "foreign_gateway" {
  command = plan
  variables {
    hosts = {
      cp-01     = { vm_id = 9101, node = "pve1", cidr = "192.168.50.10/24", gateway = "192.168.51.1", cores = 2, memory_mib = 4096, disk_gib = 32, role = "control-plane" }
      worker-01 = { vm_id = 9102, node = "pve1", cidr = "192.168.50.11/24", gateway = "192.168.50.1", cores = 2, memory_mib = 2048, disk_gib = 32, role = "worker" }
    }
  }
  expect_failures = [var.hosts]
}
run "http_endpoint" {
  command = plan
  variables { endpoint = "http://pve.example.test:8006/" }
  expect_failures = [var.endpoint]
}
