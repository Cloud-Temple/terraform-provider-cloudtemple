# Deploy and configure a virtual machine using a template.
resource "cloudtemple_compute_iaas_opensource_virtual_machine" "pbt-openiaas-01" {
  name = "OPENIAAS-TERRAFORM-01"

  power_state = "on"
  host_id     = data.cloudtemple_compute_iaas_opensource_host.xcp-na85-ucs15-az05.id
  template_id = data.cloudtemple_compute_iaas_opensource_template.AlmaLinux8.id

  memory               = 8 * 1024 * 1024 * 1024
  cpu                  = 4
  num_cores_per_socket = 2
  allow_vm_restart     = true
  secure_boot          = false
  auto_power_on        = true
  high_availability    = "best-effort"

  # Define an os_network_adapter block for each network adapter in the template 
  os_network_adapter {
    network_id      = data.cloudtemple_compute_iaas_opensource_network.p-vlan-01.id
    mac_address     = "c2:db:4f:15:41:3e"
    tx_checksumming = true

    # On a VPC-backed network, ip_address registers that address as the adapter's
    # VPC static IP at creation. Omit it to let the platform assign one. It is
    # only honoured on a VPC network: setting it on a plain network is rejected
    # before anything is created, because the platform would silently ignore it.
    #
    # ip_address = "10.0.5.10"
  }

  # Define an os_disk block for each virtual disk in the template
  os_disk {
    name                  = "data-disk-01"
    size                  = 14 * 1024 * 1024 * 1024
    storage_repository_id = data.cloudtemple_compute_iaas_opensource_storage_repository.sr011-clu001-t0001-az05-r-flh1-data13.id
  }

  # Set a list of backup policies to apply to the virtual machine. Defining at least one backup policy is mandatory to power on the VM.
  backup_sla_policies = [
    data.cloudtemple_backup_iaas_opensource_policy.nobackup.id
  ]

  # Define the boot order of the virtual machine. The boot order is a list of strings that represent the boot devices.
  boot_order = [
    "Hard-Drive",
    "DVD-Drive",
    # "Network"
  ]

  # Mount an ISO file to the virtual machine, such as guest tools to install it if needed.
  mount_iso = data.cloudtemple_compute_iaas_opensource_virtual_disk.guest-tools.id

  # Add key-value tags to the virtual machine.
  tags = {
    environment = "development"
  }

  # Pass cloud-init configuration as plain YAML using file().
  # Changing cloud_init replaces the virtual machine.
  cloud_init = {
    cloud_config   = file("${path.module}/cloud-init/cloud-config.yml")
    network_config = file("${path.module}/cloud-init/network-config.yml")
  }
}

# Deploy and configure a virtual machine from a marketplace item
resource "cloudtemple_compute_iaas_opensource_virtual_machine" "pbt-openiaas-01" {
  name        = "terraform-marketplace-openiaas-01"
  power_state = "on"

  marketplace_item_id   = data.cloudtemple_marketplace_item.ubuntu-2404.id
  storage_repository_id = data.cloudtemple_compute_iaas_opensource_storage_repository.sr011-clu001-t0001-az05-r-flh1-data13.id

  memory               = 6 * 1024 * 1024 * 1024
  cpu                  = 4
  num_cores_per_socket = 4
  boot_firmware        = "uefi"
  secure_boot          = false

  auto_power_on     = true
  high_availability = "best-effort"

  # Number of network adapters will depend on the marketplace item selected
  os_network_adapter {
    network_id      = data.cloudtemple_compute_iaas_opensource_network.PBT-VLAN-01.id
    tx_checksumming = true

    # On a VPC-backed network, ip_address registers that address as the adapter's
    # VPC static IP at deploy time, exactly as on the template path. Omit it to let
    # the platform assign one. It is only honoured on a VPC network: setting it on a
    # plain network is rejected before anything is deployed.
    #
    # ip_address = "10.0.5.10"
  }

  os_disk {
    storage_repository_id = data.cloudtemple_compute_iaas_opensource_storage_repository.sr011-clu001-t0001-az05-r-flh1-data13.id
  }

  backup_sla_policies = [
    data.cloudtemple_backup_iaas_opensource_policy.nobackup.id
  ]

  cloud_init = {
    cloud_config   = file("${path.module}/cloud-init/cloud-config.yml")
    network_config = file("${path.module}/cloud-init/network-config.yml")
  }

  boot_order = [
    "Hard-Drive",
    "DVD-Drive",
  ]

  tags = {
    created_by  = "pbt"
    environment = "development"
  }
}

# Avoid the virtual machine to be restarted if user changes a property that need to be done when the virtual machine is Halted.
resource "cloudtemple_compute_iaas_opensource_virtual_machine" "pbt-openiaas-01" {
  name        = "terraform-marketplace-openiaas-01"
  power_state = "on"

  // ...

  allow_vm_restart = false

  // ...

  tags = {
    created_by  = "pbt"
    environment = "development"
  }
}