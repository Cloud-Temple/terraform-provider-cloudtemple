package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/provider/helpers"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/sethvargo/go-retry"
)

func resourceVirtualMachine() *schema.Resource {
	return &schema.Resource{
		Description: `Provision a virtual machine. This allows instances to be created, updated, and deleted.

 Virtual machines can be created using three different methods:

  - by creating a new instance with ` + "`guest_operating_system_moref`" + `
  - by cloning an existing virtual machine with ` + "`clone_virtual_machine_id`" + `
  - by deploying a content library item with ` + "`content_library_id` and `content_library_item_id`",

		CreateWithoutTimeout: computeVirtualMachineCreate,
		ReadContext:          computeVirtualMachineReadRefresh,
		UpdateContext:        computeVirtualMachineUpdate,
		DeleteContext:        computeVirtualMachineDelete,

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    resourceVirtualMachineResourceV0().CoreConfigSchema().ImpliedType(),
				Upgrade: migrateVirtualMachineStateV0toV1,
				Version: 0,
			},
		},

		Schema: map[string]*schema.Schema{
			// In
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"content_library_id": {
				Type:          schema.TypeString,
				Description:   "The ID of the content library to clone from. Conflict with `clone_virtual_machine_id`.",
				Optional:      true,
				ForceNew:      true,
				RequiredWith:  []string{"content_library_item_id"},
				ConflictsWith: []string{"clone_virtual_machine_id", "marketplace_item_id"},
				ValidateFunc:  validation.IsUUID,
			},
			"content_library_item_id": {
				Type:          schema.TypeString,
				Description:   "The ID of the content library item to clone. Conflict with `clone_virtual_machine_id`.",
				Optional:      true,
				ForceNew:      true,
				RequiredWith:  []string{"content_library_id"},
				ConflictsWith: []string{"clone_virtual_machine_id", "marketplace_item_id"},
				AtLeastOneOf:  []string{"clone_virtual_machine_id", "guest_operating_system_moref", "content_library_item_id", "marketplace_item_id"},
				ValidateFunc:  validation.IsUUID,
			},
			"marketplace_item_id": {
				Type:          schema.TypeString,
				Description:   "The ID of the marketplace item to deploy. Conflict with `clone_virtual_machine_id` and `content_library_item_id`.",
				Optional:      true,
				ForceNew:      true,
				ConflictsWith: []string{"clone_virtual_machine_id", "content_library_item_id"},
				AtLeastOneOf:  []string{"clone_virtual_machine_id", "guest_operating_system_moref", "content_library_item_id", "marketplace_item_id"},
			},
			"deploy_options": {
				Type:          schema.TypeMap,
				ForceNew:      true,
				Optional:      true,
				ConflictsWith: []string{"clone_virtual_machine_id"},

				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"cloud_init": {
				Type:     schema.TypeMap,
				Optional: true,
				Description: `A set of cloud-init compatible key/value used to configure the virtual machine.

	For virtual machines protected by High Availability (HA), we recommend using ` + "`guestinfo` through `extra_config`" + ` for cloud-init. Using this ` + "`cloud_init`" + ` attribute or vApp Properties carries a risk of reinitialising the VM's guest configuration when HA restarts it after a host crash. See the [VMware cloud-init guide](../guides/vmware-cloud-init-updates.md#virtual-machines-protected-by-high-availability-ha).
					
	List of cloud-init compatible keys :
	- ` + "`user-data` (This value should be base64 encoded)" + `
	- ` + "`network-config` (This value should be base64 encoded)" + `
	- ` + "`public-keys` Indicates that the instance should populate the default user's 'authorized_keys' with this value" + `
	- ` + "`instance-id`" + `
	- ` + "`password` If set, the default user's password will be set to this value to allow password based login.  The password will be good for only a single login.  If set to the string 'RANDOM' then a random password will be generated, and written to the console." + `
	- ` + "`hostname` Specifies the hostname for the appliance" + `
	- ` + "`seedfrom`" + `
	
	If you need more informations, please refer to the cloud-init documentation about the OVF datasource.

	Cloud-init normally applies per-instance configuration on first startup; per-boot modules can run on subsequent boots. A cloud-init compatible OVF is required.

	When using this ` + "`cloud_init`" + ` attribute or vApp Properties, an HA restart after a host crash can cause cloud-init to reapply its initial configuration and reinitialise the VM's guest configuration. For HA-protected VMs, we recommend using ` + "`guestinfo` through `extra_config`" + `.
	For exemple, you can use this [Ubuntu Cloud Image](https://cloud-images.ubuntu.com/) and convert it to an OVF.
				`,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				// Keys AND values. The value rule is the one the update path
				// applies, enforced here so a value the platform would deform is
				// refused at plan time rather than silently mangled on the machine.
				ValidateDiagFunc: validateCloudInitMap(),
			},
			"customize": {
				Type:        schema.TypeList,
				MaxItems:    1,
				Optional:    true,
				Description: "Customizes the guest operating system using VMware Tools. Applying a change to this block, even just the Windows administrator password, powers off a running VM and reruns guest customization regardless of `allow_vm_restart`. Schedule downtime. To keep the current guest settings on an existing VM, use `lifecycle { ignore_changes = [customize] }` and check the plan. This ignores all updates to the block, including password changes. A valid configuration is still required and is used on creation.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"network_config": {
							Type:        schema.TypeList,
							Required:    true,
							Description: "A collection of global network settings.",
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"hostname": {
										Type:        schema.TypeString,
										Required:    true,
										Description: "The network host name of the virtual machine.",
									},
									"domain": {
										Type:        schema.TypeString,
										Required:    true,
										Description: "The fully qualified domain name.",
									},
									"dns_server_list": {
										Type:        schema.TypeSet,
										Optional:    true,
										Description: "List of DNS servers",
										Elem: &schema.Schema{
											Type:         schema.TypeString,
											ValidateFunc: validation.IsIPAddress,
										},
									},
									"dns_suffix_list": {
										Type:        schema.TypeSet,
										Optional:    true,
										Description: "List of name resolution suffixes for the virtual network adapter. This list applies to both Windows and Linux guest customization.",
										Elem: &schema.Schema{
											Type: schema.TypeString,
										},
									},
									"adapters": {
										Type:        schema.TypeList,
										Optional:    true,
										Description: "The IP settings for the associated virtual network adapter.",
										Elem: &schema.Resource{
											Schema: map[string]*schema.Schema{
												"mac_address": {
													Type:         schema.TypeString,
													Optional:     true,
													ValidateFunc: validation.IsMACAddress,
													Description:  "The MAC address of a network adapter being customized.",
												},
												"ip_address": {
													Type:         schema.TypeString,
													Required:     true,
													ValidateFunc: validation.IsIPAddress,
													Description:  "Static IP Address for the virtual network adapter.",
												},
												"subnet_mask": {
													Type:         schema.TypeString,
													Required:     true,
													ValidateFunc: validation.IsIPAddress,
													Description:  "Subnet mask for this virtual network adapter.",
												},
												"gateway": {
													Type:         schema.TypeString,
													Required:     true,
													ValidateFunc: validation.IsIPAddress,
													Description:  "Gateway address for this virtual network adapter.",
												},
											},
										},
									},
								},
							},
						},
						"windows_config": {
							Type:        schema.TypeList,
							MaxItems:    1,
							Optional:    true,
							Description: "A set of Windows specific configurations.",
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"auto_logon": {
										Type:        schema.TypeBool,
										Required:    true,
										Description: "Flag to determine whether or not the machine automatically logs on as Administrator.",
									},
									"auto_logon_count": {
										Type:        schema.TypeInt,
										Required:    true,
										Description: "If the AutoLogon flag is set, then the AutoLogonCount property specifies the number of times the machine should automatically log on as Administrator. Generally it should be 1, but if your setup requires a number of reboots, you may want to increase it.",
									},
									"timezone": {
										Type:        schema.TypeInt,
										Required:    true,
										Description: "The time zone index for the virtual machine. Numbers correspond to time zones listed at [ Microsoft Time Zone Index Values](https://learn.microsoft.com/en-us/previous-versions/windows/embedded/ms912391(v=winembedded.11)).",
									},
									"password": {
										Type:         schema.TypeString,
										Required:     true,
										Description:  "The required Windows administrator password. Must contain at least 8 characters and characters from at least 3 of these 5 categories: uppercase letters, lowercase letters, digits 0-9, special characters (`` " + windowsPasswordSpecialCharacters + " ``), and letters without case. Currency symbols other than the explicitly listed dollar sign do not count as special characters. Must not contain administrator or administrateur (case-insensitive). A template with a stricter local password policy can still refuse a password accepted by the API.",
										Sensitive:    true,
										ValidateFunc: validateWindowsPassword,
									},
									"domain": {
										Type:          schema.TypeList,
										MaxItems:      1,
										Optional:      true,
										Description:   "The domain identification informations to provide to the Windows guest os.",
										ConflictsWith: []string{"customize.0.windows_config.0.workgroup"},
										Elem: &schema.Resource{
											Schema: map[string]*schema.Schema{
												"name": {
													Type:        schema.TypeString,
													Optional:    true,
													Description: "The domain that the virtual machine should join. If this value is supplied, then admin_username and admin_password must also be supplied, and the workgroup name must be empty.",
													RequiredWith: []string{
														"customize.0.windows_config.0.domain.0.admin_username",
														"customize.0.windows_config.0.domain.0.admin_password",
													},
												},
												"admin_username": {
													Type:        schema.TypeString,
													Optional:    true,
													Description: "This is the domain user account used for authentication if the virtual machine is joining a domain. The user does not need to be a domain administrator, but the account must have the privileges required to add computers to the domain.",
													RequiredWith: []string{
														"customize.0.windows_config.0.domain.0.name",
														"customize.0.windows_config.0.domain.0.admin_password",
													},
												},
												"admin_password": {
													Type:        schema.TypeString,
													Optional:    true,
													Description: "This is the password for the domain user account used for authentication if the virtual machine is joining a domain.",
													Sensitive:   true,
													RequiredWith: []string{
														"customize.0.windows_config.0.domain.0.admin_username",
														"customize.0.windows_config.0.domain.0.name",
													},
												},
											},
										},
									},
									"workgroup": {
										Type:          schema.TypeString,
										Optional:      true,
										Description:   "The workgroup that the virtual machine should join. If this value is supplied, then the domain name and authentication fields must be empty.",
										ConflictsWith: []string{"customize.0.windows_config.0.domain"},
										AtLeastOneOf:  []string{"customize.0.windows_config.0.domain", "customize.0.windows_config.0.workgroup"},
									},
								},
							},
						},
					},
				},
			},
			"clone_virtual_machine_id": {
				Type:          schema.TypeString,
				Description:   "The ID of the virtual machine to clone. Conflict with `content_library_item_id`, `marketplace_item_id` and `guest_operating_system_moref`.",
				Optional:      true,
				ForceNew:      true,
				ConflictsWith: []string{"content_library_item_id", "marketplace_item_id"},
				AtLeastOneOf:  []string{"clone_virtual_machine_id", "guest_operating_system_moref", "content_library_item_id", "marketplace_item_id"},
				ValidateFunc:  validation.IsUUID,
			},
			"guest_operating_system_moref": {
				Type:         schema.TypeString,
				Description:  "The operating system to launch the virtual machine with.",
				Optional:     true,
				Computed:     true,
				AtLeastOneOf: []string{"clone_virtual_machine_id", "guest_operating_system_moref", "content_library_item_id", "marketplace_item_id"},
			},
			"datacenter_id": {
				Type:         schema.TypeString,
				Description:  "The datacenter to start the virtual machine in.",
				Required:     true,
				ValidateFunc: validation.IsUUID,
			},
			"host_id": {
				Type:         schema.TypeString,
				Description:  "The host to start the virtual machine on.",
				Optional:     true,
				ValidateFunc: validation.IsUUID,
			},
			"host_cluster_id": {
				Type:         schema.TypeString,
				Description:  "The host cluster to start the virtual machine on.",
				Required:     true,
				ValidateFunc: validation.IsUUID,
			},
			"datastore_id": {
				Type:         schema.TypeString,
				Description:  "The datastore to store the virtual machine data on. (Required when using " + "`marketplace_item_id`)",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IsUUID,
			},
			"datastore_cluster_id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IsUUID,
			},
			"memory": {
				Type:         schema.TypeInt,
				Description:  "In bytes. The quantity of memory to start the virtual machine with. Required when deploying from scratch (`guest_operating_system_moref`); inherited from the source and read back from the platform when omitted on clone / content library / marketplace deployments.",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IntAtLeast(1),
			},
			"memory_limit": {
				Type:         schema.TypeInt,
				Description:  "Memory limit in bytes, or -1 for unlimited memory. Finite limits must be positive multiples of 1048576 (one MiB) and at least the memory reservation. When omitted, the provider reads the platform limit and leaves it out of sizing requests. If refresh cannot verify the limit, check the warning and the actual VM settings before relying on the previous value. This does not change the configured RAM (memory) or guaranteed RAM (memory_reservation).",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validateVMwareMemoryLimit,
			},
			"memory_reservation": {
				Type:        schema.TypeInt,
				Description: "In bytes. Amount of resource that is guaranteed available to the virtual machine. Reserved resources are not wasted if they are not used. If the utilization is less than the reservation, the resources can be utilized by other running virtual machines. If omitted, the sizing request leaves out the reservation, including when deploying from a clone, content library or marketplace image. A source reservation may carry over. Every sizing request includes the configured reservation, even when unchanged. If the API has never reported a limit and `memory_limit` is omitted, the API validates the reservation. Contradictory limit data or a missing previously observed limit blocks reservation changes. Terraform does not refresh this value. To clear a reservation, set `0` explicitly and verify the result on the platform. Terraform may plan no change when switching from an omitted value to zero.",
				Optional:    true,
			},
			"cpu": {
				Type:         schema.TypeInt,
				Description:  "The number of CPUs to start the virtual machine with. Required when deploying from scratch (`guest_operating_system_moref`); inherited from the source and read back from the platform when omitted on clone / content library / marketplace deployments.",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IntAtLeast(1),
			},
			"num_cores_per_socket": {
				Type:         schema.TypeInt,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IntAtLeast(1),
				Description:  "Number of cores per socket. Read back from the platform when omitted.",
			},
			"cpu_hot_add_enabled": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Flag that indicate if hot add of CPU is enabled or not.",
			},
			"cpu_hot_remove_enabled": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Flag that indicate if hot remove of CPU is enabled or not.",
			},
			"memory_hot_add_enabled": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Flag that indicate if hot add of memory is enabled or not.",
			},
			"expose_hardware_virtualization": {
				Type:        schema.TypeBool,
				Description: "Enable nested hardware virtualization on the virtual machine, facilitating nested virtualization in the guest operating system (Default: false)",
				Optional:    true,
				Default:     false,
			},
			"power_state": {
				Type:         schema.TypeString,
				Description:  "Whether to start the virtual machine.",
				Optional:     true,
				Default:      "off",
				ValidateFunc: validation.StringInSlice([]string{"on", "off"}, false),
			},
			"allow_vm_restart": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Allow the provider to power-cycle the virtual machine when a change requires it — changing `memory`, `cpu` or `num_cores_per_socket`, or toggling `memory_hot_add_enabled` / `cpu_hot_add_enabled`, while the VM is powered on and the change cannot be applied hot; or changing `cloud_init`, which is always applied to a stopped machine. When false (the default), such a change is refused at plan time instead of restarting the VM. It is not needed when `power_state = \"off\"` is applied at the same time, nor to start a machine that is already stopped. For `cloud_init` it authorises the power cycle only: see the cloud-init update guide for what a restart does and does not apply inside the guest.",
			},
			"tags": {
				Type:        schema.TypeMap,
				Description: "The tags to attach to the virtual machine.",
				Optional:    true,

				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"backup_sla_policies": {
				Type:        schema.TypeSet,
				Optional:    true,
				Description: "The IDs of the SLA policies to assign to the virtual machine.",
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validation.IsUUID,
				},
			},
			"disks_provisioning_type": {
				Type:         schema.TypeString,
				Description:  "Overrides the provisioning type for the os_disks of an OVF. Possible values are: `dynamic`, `staticImmediate`, `staticDiffered`.",
				Optional:     true,
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice([]string{"dynamic", "staticImmediate", "staticDiffered"}, false),
			},
			"os_disk": {
				Type:        schema.TypeList,
				Description: "OS disks created from content lib item deployment or virtual machine clone.",
				Optional:    true,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						// In
						"capacity": {
							Type:         schema.TypeInt,
							Optional:     true,
							Computed:     true,
							ValidateFunc: validation.IntAtLeast(1),
							Description:  "The size of the disk in bytes. The size must be greater than or equal to the size of the virtual machine's operating system disk (vSphere cannot shrink a virtual disk).",
						},
						"disk_mode": {
							Type:     schema.TypeString,
							Optional: true,
							Computed: true,
							Description: `Possible values are: persistent, independent_nonpersistent, independent_persistent.
Persistent: Changes are immediately and permanently written to the virtual disk
Independent non persistent: Changes to virtual disk are made to a redo log and discarded at power off. Not affected by snapshots
Independent persistent: Changes are immediately and permanently written to the virtual disk. Not affected by snapshots`,
						},

						// Out
						"id": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The unique identifier of the virtual disk.",
						},
						"name": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The name of the virtual disk.",
						},
						"machine_manager_id": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The ID of the machine manager that manages the virtual disk.",
						},
						"disk_unit_number": {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "The disk unit number of the virtual disk.",
						},
						"controller_bus_number": {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "The bus number of the controller to which the virtual disk is attached.",
						},
						"datastore_id": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The ID of the datastore where the virtual disk is stored.",
						},
						"datastore_name": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The name of the datastore where the virtual disk is stored.",
						},
						"instant_access": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the disk is an instant access disk.",
						},
						"native_id": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The native ID of the disk in the hypervisor.",
						},
						"disk_path": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The path to the disk file in the datastore.",
						},
						"provisioning_type": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The provisioning type of the virtual disk. Possible values are: `dynamic`, `staticImmediate`, `staticDiffered`.",
						},
						"editable": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the virtual disk is editable.",
						},
					},
				},
			},
			"os_network_adapter": {
				Type:        schema.TypeList,
				Description: "OS network adapters created from content lib item deployment or virtual machine clone.",
				Optional:    true,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						// In
						"network_id": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The ID of the network to which the virtual machine is connected.",
						},
						"ip_address": {
							Type:         schema.TypeString,
							Optional:     true,
							ValidateFunc: validation.IsIPv4Address,
							Description:  inlineAdapterIPDescription,
						},
						"mac_address": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The MAC address of the network adapter. If not specified, a random MAC address will be generated.",
						},
						"auto_connect": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Description: "Whether the network adapter should be automatically connected when the virtual machine is powered on.",
						},
						"connected": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Description: "Whether the network adapter is connected to the network.",
						},

						// Out
						"id": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The unique identifier of the network adapter.",
						},
						"name": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The name of the network adapter.",
						},
						"type": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The type of the network adapter (e.g., VMXNET3, E1000).",
						},
						"mac_type": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The type of MAC address assignment (e.g., MANUAL, GENERATED).",
						},
					},
				},
			},
			"boot_options": {
				Type:     schema.TypeList,
				MaxItems: 1,
				Optional: true,
				Computed: true,

				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"firmware": {
							Type:         schema.TypeString,
							Optional:     true,
							Computed:     true,
							ValidateFunc: validation.StringInSlice([]string{"bios", "efi"}, true),
							Description:  "Firmware type. (BIOS or EFI)",
						},
						"boot_delay": {
							Type:        schema.TypeInt,
							Optional:    true,
							Computed:    true,
							Description: "Delay in milliseconds before starting the boot sequence. The boot delay specifies a time interval between virtual machine power on or restart and the beginning of the boot sequence.",
						},
						"enter_bios_setup": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Description: "If set to true, the virtual machine automatically enters BIOS setup the next time it boots. The virtual machine resets this flag to false so that subsequent boots proceed normally.",
						},
						"boot_retry_enabled": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Description: "If set to true, a virtual machine that fails to boot will try again after the bootRetryDelay time period has expired. When false, the virtual machine waits indefinitely for you to initiate boot retry.",
						},
						"boot_retry_delay": {
							Type:        schema.TypeInt,
							Optional:    true,
							Computed:    true,
							Description: "Delay in milliseconds before a boot retry. The boot retry delay specifies a time interval between virtual machine boot failure and the subsequent attempt to boot again. The virtual machine uses this value only if bootRetryEnabled is true.",
						},
						"efi_secure_boot_enabled": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Description: "If set to true, the virtual machine's firmware will perform signature checks of any EFI images loaded during startup, and will refuse to start any images which do not pass those signature checks.",
						},
					},
				},
			},
			"extra_config": {
				Type:             schema.TypeMap,
				Optional:         true,
				Computed:         true,
				DiffSuppressFunc: suppressUnmanagedExtraConfigDiff,
				Description: `Extra configuration parameters for the virtual machine. These are advanced VMware vSphere settings that can be used to configure specialized operating systems like CoreOS with Ignition.

Supported configurations include:
- Ignition for CoreOS: 'guestinfo.ignition.config.data', 'guestinfo.ignition.config.data.encoding', 'guestinfo.afterburn.initrd.network-kargs'
- Performance optimization: 'stealclock.enable'
- Disk configuration: 'disk.enableUUID'
- PCI Passthrough: 'pciPassthru.use64BitMMIO', 'pciPassthru.64bitMMioSizeGB'
- Guest info for cloud-init: 'guestinfo.userdata', 'guestinfo.userdata.encoding', 'guestinfo.metadata', 'guestinfo.metadata.encoding'

For virtual machines protected by High Availability (HA), guestinfo is the recommended method for cloud-init. Using the cloud_init attribute or vApp Properties carries a risk of reinitialising the VM's guest configuration when HA restarts it after a host crash.

Note: Changes to extra_config may require a virtual machine restart to take effect.`,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				ValidateDiagFunc: validation.MapKeyMatch(regexp.MustCompile(strings.Join([]string{
					"^guestinfo\\.ignition\\.config\\.data$",
					"^guestinfo\\.ignition\\.config\\.data\\.encoding$",
					"^guestinfo\\.afterburn\\.initrd\\.network-kargs$",
					"^stealclock\\.enable$",
					"^disk\\.enableUUID$",
					"^pciPassthru\\.use64BitMMIO$",
					"^pciPassthru\\.64bitMMioSizeGB$",
					"^guestinfo\\.userdata$",
					"^guestinfo\\.userdata\\.encoding$",
					"^guestinfo\\.metadata$",
					"^guestinfo\\.metadata\\.encoding$",
				}, "|")), "The following key is not allowed for extra_config"),
			},

			// Out
			"moref": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Virtual machine vSphere identifier.",
			},
			"machine_manager_type": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"machine_manager_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"machine_manager_name": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"datastore_name": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"datastore_cluster_name": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"host_cluster_name": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"datacenter_name": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"consolidation_needed": {
				Type:     schema.TypeBool,
				Computed: true,
				Description: `The most typical causes for VMs to shows ‘Virtual Machine disks consolidation is needed’ Alert:

-Snapshots cannot be deleted/consolidated after completing backups.

-There is not enough space on the Datastore to perform consolidation. VM disk/disks would be residing on the datastore which has less than 1 GB available space.

-Third-party backup application (Veeam, Unitrends, Dataprotect) has locked snapshot files, and failed to remove the snapshot after completing backups or failed to initiate backups. vCenter server and the ESXi host connectivity issues.

-When there are more than the VMware recommended number of snapshots, consolidation may fail. (VMware recommends only 32 as the maximum number of snapshots under best practices).

-When large snapshots are undergoing consolidation, VM may show unresponsive/frozen but the alert continues to show up.`,
			},
			"template": {
				Type:        schema.TypeBool,
				Computed:    true,
				Description: "Flag that indicate whether the VM is a template or not.",
			},
			"hardware_version": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"operating_system_name": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"cpu_usage": {
				Type:     schema.TypeInt,
				Computed: true,
			},
			"memory_usage": {
				Type:     schema.TypeInt,
				Computed: true,
			},
			"tools": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"tools_version": {
				Type:     schema.TypeInt,
				Computed: true,
			},
			"distributed_virtual_port_group_ids": {
				Type:     schema.TypeList,
				Computed: true,

				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"spp_mode": {
				Type:     schema.TypeString,
				Computed: true,
				Description: `Clone mode creates copies of virtual machines for use cases that require permanent or long-running copies for data mining or duplication of a test environment in a fenced network. Virtual machines created in clone mode are also given unique names and identifiers to avoid conflicts within your production environment. With clone mode, you must be sensitive to resource consumption because clone mode creates permanent or long-term virtual machines.

Test mode creates temporary virtual machines for development or testing, snapshot verification, and disaster recovery verification on a scheduled, repeatable basis without affecting production environments. Test machines are kept running as long as needed to complete testing and verification and are then cleaned up. Through fenced networking, you can establish a safe environment to test your jobs without interfering with virtual machines used for production. Virtual machines that are created in test mode are also given unique names and identifiers to avoid conflicts within your production environment.`,
			},
			"snapshoted": {
				Type:     schema.TypeBool,
				Computed: true,
			},
			"triggered_alarms": {
				Type:     schema.TypeList,
				Computed: true,

				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"status": {
							Type:     schema.TypeString,
							Computed: true,
						},
					},
				},
			},
			"replication_config": {
				Type:     schema.TypeList,
				Computed: true,

				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"generation": {
							Type:     schema.TypeInt,
							Computed: true,
						},
						"vm_replication_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"rpo": {
							Type:     schema.TypeInt,
							Computed: true,
						},
						"quiesce_guest_enabled": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"paused": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"opp_updates_enabled": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"net_compression_enabled": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"net_encryption_enabled": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"encryption_destination": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"disk": {
							Type:     schema.TypeList,
							Computed: true,

							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"key": {
										Type:     schema.TypeInt,
										Computed: true,
									},
									"disk_replication_id": {
										Type:     schema.TypeString,
										Computed: true,
									},
								},
							},
						},
					},
				},
			},
			"storage": {
				Type:     schema.TypeList,
				Computed: true,

				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"committed": {
							Type:     schema.TypeInt,
							Computed: true,
						},
						"uncommitted": {
							Type:     schema.TypeInt,
							Computed: true,
						},
					},
				},
			},
		},
		CustomizeDiff: customdiff.All(
			vmwareMemoryLimitDiff,
			// Plan-time IPAM collision check. Advisory: it skips unresolved
			// network ids, and the create/update preconditions remain the gate.
			func(ctx context.Context, diff *schema.ResourceDiff, meta any) error {
				return inlineAdapterIPCollisionDiff(inlineIPConflictOrNil(meta, vmwareInlineIPConflict))(ctx, diff, meta)
			},
			customdiff.ValidateChange("os_disk", func(ctx context.Context, old, new, meta any) error {
				o := len(old.([]interface{}))
				n := len(new.([]interface{}))
				if n > o && o > 0 {
					return fmt.Errorf("new os_disk blocks are not allowed if that exceeds the number of existing OS disks (%d > %d)", n, o)
				}
				return nil
			}),
			// #394: refuse at plan time an explicit os_disk capacity shrink — vSphere
			// cannot shrink a virtual disk, so the API rejects it with an opaque
			// "Invalid operation" and the impossible diff re-triggers on every apply.
			// capacity is Optional+Computed, so an omitted value adopts the live size;
			// only an explicit value smaller than the live one is a shrink. Fail-open
			// when the planned capacity is unknown at plan time.
			func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
				for i := range d.Get("os_disk").([]interface{}) {
					key := fmt.Sprintf("os_disk.%d.capacity", i)
					if !d.NewValueKnown(key) {
						continue
					}
					oldCap, newCap := d.GetChange(key)
					if osDiskCapacityShrink(oldCap.(int), newCap.(int)) {
						return fmt.Errorf("cannot shrink os_disk[%d] capacity from %d to %d bytes: vSphere refuses shrinking a virtual disk; set `capacity` to at least %d or omit it to keep the current size", i, oldCap.(int), newCap.(int), oldCap.(int))
					}
				}
				return nil
			},
			customdiff.ValidateChange("os_network_adapter", func(ctx context.Context, old, new, meta any) error {
				o := len(old.([]interface{}))
				n := len(new.([]interface{}))
				if n > o && o > 0 {
					return fmt.Errorf("new os_network_adapter blocks are not allowed if that exceeds the number of existing OS network adapters (%d > %d)", n, o)
				}
				return nil
			}),
			// Ensure that datastore_id is set when marketplace_item_id is used
			func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
				datastoreId := d.Get("datastore_id").(string)
				marketplaceItemId := d.Get("marketplace_item_id").(string)
				if marketplaceItemId != "" && datastoreId == "" {
					return fmt.Errorf("'datastore_id' is required when 'marketplace_item_id' is used")
				}
				return nil
			},
			// #395: memory and cpu have no schema Default (which would silently
			// shrink a VM to 32 MiB / 1 vCPU). For a from-scratch deployment they are
			// sent verbatim to the create API, so they must be declared explicitly.
			// Detected from the raw config; FAIL-OPEN when the deployment mode or an
			// attribute is unknown at plan time (the create-time guard is the backstop).
			func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
				raw := d.GetRawConfig()
				if raw.IsNull() || !raw.IsKnown() {
					return nil
				}
				knownAbsent := func(attr string) bool {
					v := raw.GetAttr(attr)
					if !v.IsKnown() {
						return false
					}
					if v.IsNull() {
						return true
					}
					return v.Type() == cty.String && v.AsString() == ""
				}
				missing := vmFromScratchMissingRequired(
					d.Id() == "",
					knownAbsent("clone_virtual_machine_id"),
					knownAbsent("content_library_item_id"),
					knownAbsent("marketplace_item_id"),
					knownAbsent("memory"),
					knownAbsent("cpu"),
				)
				if len(missing) > 0 {
					return fmt.Errorf("%s must be set when deploying a virtual machine from scratch (`guest_operating_system_moref`)", strings.Join(missing, " and "))
				}
				return nil
			},
			// #397: refuse at plan time a sizing/hot-flag change that would require
			// powering the VM off, unless allow_vm_restart is set or the VM is being
			// powered off anyway. The prior state is the proxy for the live VM here;
			// the apply re-decides against the actual live state. Fail-open on unknowns.
			func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
				if d.Id() == "" {
					return nil // create: no running VM to restart
				}
				if d.Get("allow_vm_restart").(bool) {
					return nil
				}
				oldPS, newPS := d.GetChange("power_state")
				if oldPS.(string) != "on" || newPS.(string) == "off" {
					return nil // not currently running, or being powered off anyway
				}
				planInt := func(key string) (int, int) {
					o, n := d.GetChange(key)
					ov, nv := o.(int), n.(int)
					if nv == 0 {
						nv = ov // omitted/computed -> treated as unchanged (mirrors the apply resolver)
					}
					return ov, nv
				}
				oldMem, newMem := planInt("memory")
				oldCPU, newCPU := planInt("cpu")
				oldCores, newCores := planInt("num_cores_per_socket")
				oMemHA, nMemHA := d.GetChange("memory_hot_add_enabled")
				oCPUHA, nCPUHA := d.GetChange("cpu_hot_add_enabled")
				oCPUHR, _ := d.GetChange("cpu_hot_remove_enabled")
				raw := d.GetRawConfig()
				_, memHotAddChanged := resolveVMwareBoolFromConfig(raw, "memory_hot_add_enabled", nMemHA.(bool), oMemHA.(bool))
				_, cpuHotAddChanged := resolveVMwareBoolFromConfig(raw, "cpu_hot_add_enabled", nCPUHA.(bool), oCPUHA.(bool))
				if vmwareNeedsPowerCycle(vmwareSizingChange{
					running:          true,
					curMem:           oldMem,
					newMem:           newMem,
					curCPU:           oldCPU,
					newCPU:           newCPU,
					curCores:         oldCores,
					newCores:         newCores,
					curMemHotAdd:     oMemHA.(bool),
					curCPUHotAdd:     oCPUHA.(bool),
					curCPUHotRemove:  oCPUHR.(bool),
					memHotAddChanged: memHotAddChanged,
					cpuHotAddChanged: cpuHotAddChanged,
				}) {
					return fmt.Errorf("changing memory, cpu or num_cores_per_socket (or toggling memory_hot_add_enabled / cpu_hot_add_enabled) on a powered-on virtual machine that does not support the change while running requires a restart; set `allow_vm_restart = true` to let the provider power-cycle it, or set `power_state = \"off\"`")
				}
				return nil
			},
			// #549: a key declared in BOTH cloud_init and deploy_options is
			// refused at plan time, on create as well as on update.
			//
			// Creation merges the two maps into a single deploy request and gives
			// deploy_options precedence, so the cloud_init value for a shared key
			// is silently dropped and never reaches the machine — while state
			// records it as if it had been applied. Nothing tells the operator.
			// The update path refuses a shared key too, but only once the apply
			// has begun and only for a key that CHANGES, so an unchanging
			// collision is never reported at all.
			//
			// Refusing the whole overlap here makes the ambiguity impossible to
			// express. Keys that do not overlap are untouched: declaring
			// unrelated deploy_options alongside a cloud_init is the ordinary
			// case and stays valid. cloud_init's own key validation restricts it
			// to the seven cloud-init keys, so an overlap is by construction a
			// cloud-init key claimed by deploy_options.
			//
			// This check FAILS OPEN on an unresolved map, which reads as empty
			// through d.Get. On update that is covered: planCloudInitEdits
			// refuses a shared key again at apply time, on resolved values and
			// before any write. Creation has no such copy in this resource, so
			// cloudInitCreateBackstop re-applies this rule — and the key and
			// value rules, which the SDK also skips on an unknown — at the top
			// of computeVirtualMachineCreate.
			func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
				cloudInit, _ := d.Get("cloud_init").(map[string]interface{})
				deploy, _ := d.Get("deploy_options").(map[string]interface{})
				if shared := cloudInitDeployOptionsOverlap(cloudInit, deploy); len(shared) > 0 {
					return cloudInitCollisionError(shared)
				}
				return nil
			},
			// #549: refuse at plan time a cloud_init change that would require
			// powering a running virtual machine off, unless allow_vm_restart is
			// set or the machine is being powered off anyway. The prior state is
			// the proxy for the live machine; the apply re-decides against the
			// real one. Fails OPEN on anything unknown, so a legitimate plan is
			// never blocked by a value Terraform has not resolved yet.
			func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
				if d.Id() == "" {
					return nil // create: cloud_init is carried by the deploy itself
				}
				if !d.HasChange("cloud_init") {
					return nil
				}
				// A ForceNew change asks for a REPLACEMENT, and this in-place
				// restart policy has nothing to say about one: the new machine
				// receives cloud_init through its own deployment. CustomizeDiff
				// runs with the EXISTING id, before the SDK resolves the
				// replacement, so the empty-id check above cannot recognise this
				// on its own — without this, changing cloud_init alongside a
				// ForceNew attribute would demand a restart opt-in for a machine
				// that is about to be replaced rather than restarted.
				for name, sch := range resourceVirtualMachine().Schema {
					if sch.ForceNew && (sch.Optional || sch.Required) && d.HasChange(name) {
						return nil
					}
				}
				// The sole-change rule, brought forward from the apply so the
				// operator learns before anything begins rather than after the
				// update path has already been entered. It is reported here only
				// when the other attribute's new value is RESOLVED: an unknown
				// one reports as changed whether or not it will be, and refusing
				// on that would block a legitimate plan. The apply-time copy sees
				// the resolved value and remains the authoritative one.
				if name := cloudInitOtherChangedAttribute(cloudInitKnownChanges{d}); name != "" {
					return fmt.Errorf("cannot change %q in the same apply as cloud_init: apply the cloud_init change on its own", name)
				}
				// Fail OPEN on anything Terraform has not resolved yet.
				//
				// This used to consult the raw configuration object as well, on
				// the stated grounds that NewValueKnown cannot see an unknown
				// ELEMENT inside the cloud_init map. That was not true: exercised
				// against a real cty configuration — not the legacy shim, which
				// leaves the raw object null and so could never have shown this —
				// NewValueKnown catches the unknown element, the partially
				// unknown map and the wholly unknown map alike. The branch was
				// unreachable belt and braces behind a claim that did not hold,
				// which is worse than no branch at all. It is gone, and
				// TestVMwareCloudInitPlanGuardRawConfig is what now proves the
				// guard fails open through a real configuration object.
				//
				// "cloud_init.%" is checked as well, and not as belt and braces:
				// the SDK's map diff reader does not propagate Computed up to the
				// map itself, so an unknown map reports as known at "cloud_init"
				// while its element-count key does not.
				attrs := []string{"cloud_init", "power_state", "allow_vm_restart"}
				for _, attr := range append([]string{"cloud_init.%"}, attrs...) {
					if !d.NewValueKnown(attr) {
						return nil
					}
				}
				// A change confined to keys deploy_options owns plans no vApp
				// write at all, so it interrupts nothing and needs no opt-in.
				if cloudInitChangeIsOwnedByDeployOptions(d) {
					return nil
				}
				if d.Get("allow_vm_restart").(bool) {
					return nil // the operator authorised the power cycle
				}
				oldPS, newPS := d.GetChange("power_state")
				if oldPS.(string) != "on" || newPS.(string) == "off" {
					return nil // not running, or being powered off anyway
				}
				return fmt.Errorf("%s", cloudInitStoppedOnly)
			},
		),
	}
}

// vmFromScratchMissingRequired returns the sizing attributes that must be set
// for a from-scratch VMware deployment but are missing. A from-scratch
// deployment has no clone / content-library / marketplace source; on those
// source-based paths `memory` and `cpu` are inherited from the source and stay
// optional (#395). It fails OPEN (returns nil) when the change is not a create,
// or when a source selector is not known to be absent (unknown at plan time),
// so a legitimate create is never blocked — the create-time guard is the
// runtime backstop.
func vmFromScratchMissingRequired(isCreate, cloneAbsent, clAbsent, mktAbsent, memoryAbsent, cpuAbsent bool) []string {
	if !isCreate {
		return nil
	}
	if !(cloneAbsent && clAbsent && mktAbsent) {
		return nil
	}
	var missing []string
	if memoryAbsent {
		missing = append(missing, "`memory`")
	}
	if cpuAbsent {
		missing = append(missing, "`cpu`")
	}
	return missing
}

// resolveVMwareUpdateSizing returns the memory, cpu and cores-per-socket to send
// in a VMware update. The update API always carries these three fields (no
// omitempty); since #395 removed the schema Defaults, an omitted attribute
// resolves to 0. A configured value (>0) is used as-is; a 0 is replaced by the
// live value so an update never shrinks an unspecified field to 0. It FAILS
// CLOSED: if a 0 must be resolved but the live VM is nil or also reports 0, it
// returns an error rather than pushing a 0 to the platform.
func resolveVMwareUpdateSizing(dMemory, dCPU, dCores int, live *client.VirtualMachine) (memory, cpu, cores int, err error) {
	memory, cpu, cores = dMemory, dCPU, dCores
	if memory > 0 && cpu > 0 && cores > 0 {
		return memory, cpu, cores, nil
	}
	if live == nil {
		return 0, 0, 0, fmt.Errorf("cannot resolve unspecified memory/cpu/num_cores_per_socket: the virtual machine could not be read back from the platform")
	}
	if memory == 0 {
		memory = live.Memory
	}
	if cpu == 0 {
		cpu = live.Cpu
	}
	if cores == 0 {
		cores = live.NumCoresPerSocket
	}
	if memory <= 0 || cpu <= 0 || cores <= 0 {
		return 0, 0, 0, fmt.Errorf("refusing to update virtual machine with a zero memory/cpu/num_cores_per_socket (memory=%d cpu=%d num_cores_per_socket=%d): set the values explicitly or run `terraform refresh`", memory, cpu, cores)
	}
	return memory, cpu, cores, nil
}

func computeVirtualMachineCreate(ctx context.Context, d *schema.ResourceData, meta any) (diags diag.Diagnostics) {
	c := getClient(meta)
	ctx, recoverMemoryAllocation := vmwareTrackMemoryAllocation(ctx, d, c)
	defer recoverMemoryAllocation(&diags)

	// Same structural guarantee as the update: a create that fails after the virtual
	// machine exists must not leave an unapplied address recorded either.
	defer rollbackInlineAdapterIPsOnAnyError(d, &diags)
	if err := vmwareMemoryLimitConfigCheck(d); err != nil {
		return refuseBeforeAnyMutation(d, diag.FromErr(err))
	}

	// #549 runtime backstop, in the spirit of the #395 one further down: the
	// plan-time cloud_init rules all fail open on an unresolved value, and
	// creation — unlike the update — has no apply-time copy of them. Refuse here,
	// on the resolved configuration, before anything is deployed or cloned.
	//
	// refuseBeforeAnyMutation is inert at this point, because the SDK discards
	// the state of a resource whose id was never set; it is kept so that every
	// refusal that precedes a mutation reads and greps the same way, and so that
	// moving this block below a platform call could not silently lose the
	// guarantee.
	if diags := cloudInitCreateBackstop(d); diags.HasError() {
		return refuseBeforeAnyMutation(d, diags)
	}

	name := d.Get("name").(string)

	// A configured ip_address is a VPC static IP, and it is only honoured on a
	// VPC-backed network — the platform silently discards it elsewhere. Resolve and
	// validate the target networks BEFORE anything is deployed, cloned or created.
	// The platform also assigns an explicit address per (virtual machine, network)
	// pair, so two blocks cannot share a network when one carries an address.
	// A from-scratch create (guest_operating_system_moref, i.e. no clone, no content
	// library item, no marketplace item) produces NO network adapter at all — the
	// create request carries no network field. An inline block setting ip_address on
	// that path could never take effect, and that is knowable BEFORE creating
	// anything, so it is refused here rather than after a virtual machine exists.
	fromScratch := d.Get("clone_virtual_machine_id").(string) == "" &&
		d.Get("content_library_item_id").(string) == "" &&
		d.Get("marketplace_item_id").(string) == ""
	if diags := validateInlineAdapterIPPreconditionsOnCreate(ctx, d, vmwareNetworkVPCBacked(c), vmwareInlineIPConflict(c), fromScratch, "from scratch (`guest_operating_system_moref`)"); diags != nil {
		return diags
	}

	var activityId string
	var err error
	cloneVirtualMachineId := d.Get("clone_virtual_machine_id").(string)
	contentLibraryItemId := d.Get("content_library_item_id").(string)
	marketplaceItemId := d.Get("marketplace_item_id").(string)

	var deployOptions []*client.DeployOption
	for k, v := range d.Get("deploy_options").(map[string]interface{}) {
		deployOptions = append(deployOptions, &client.DeployOption{
			ID:    k,
			Value: v.(string),
		})
	}

	for k, v := range d.Get("cloud_init").(map[string]interface{}) {
		if !helpers.Exists(deployOptions, func(i *client.DeployOption) bool {
			return i.ID == k
		}) {
			deployOptions = append(deployOptions, &client.DeployOption{
				ID:    k,
				Value: v.(string),
			})
		}
	}

	if cloneVirtualMachineId != "" {
		activityId, err = c.Compute().VirtualMachine().Clone(ctx, &client.CloneVirtualMachineRequest{
			Name:              name,
			VirtualMachineId:  cloneVirtualMachineId,
			DatacenterId:      d.Get("datacenter_id").(string),
			HostClusterId:     d.Get("host_cluster_id").(string),
			HostId:            d.Get("host_id").(string),
			DatatoreClusterId: d.Get("datastore_cluster_id").(string),
			DatastoreId:       d.Get("datastore_id").(string),
		})
		if err != nil {
			return diag.Errorf("failed to clone virtual machine: %s. If the clone was started platform-side the virtual machine may exist outside the Terraform state — audit the one named %q before re-applying.", err, name)
		}

		activity, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		setIdFromActivityState(d, activity)
		if err != nil {
			// The clone source is a virtual machine too: exclude it so it can
			// never be adopted as the resource id (adopting it would taint, and
			// then destroy, the source).
			return recoverVMCreateFailure(ctx, d, c.Compute().VirtualMachine().Read, activity, activityId, name,
				"failed to clone virtual machine", err, cloneVirtualMachineId)
		}

	} else if contentLibraryItemId != "" {
		datastoreId := d.Get("datastore_id").(string)
		if datastoreId == "" {
			return diag.Errorf("'datastore_id' is required when 'content_library_item_id' is used.")
		}

		activityId, err = c.Compute().ContentLibrary().Deploy(ctx, &client.ComputeContentLibraryItemDeployRequest{
			Name:                  name,
			ContentLibraryId:      d.Get("content_library_id").(string),
			ContentLibraryItemId:  d.Get("content_library_item_id").(string),
			HostClusterId:         d.Get("host_cluster_id").(string),
			HostId:                d.Get("host_id").(string),
			DatastoreId:           d.Get("datastore_id").(string),
			DatacenterId:          d.Get("datacenter_id").(string),
			DisksProvisioningType: d.Get("disks_provisioning_type").(string),
			DeployOptions:         deployOptions,
		})
		if err != nil {
			return diag.Errorf("failed to deploy content library item: %s. If the deployment was started platform-side the virtual machine may exist outside the Terraform state — audit the one named %q before re-applying.", err, name)
		}

		activity, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		setIdFromActivityState(d, activity)
		if err != nil {
			return recoverVMCreateFailure(ctx, d, c.Compute().VirtualMachine().Read, activity, activityId, name,
				"failed to deploy content library item", err)
		}

	} else if marketplaceItemId != "" {
		_, vmwareItemInfo, err := c.Marketplace().Item().ReadInfo(ctx, d.Get("marketplace_item_id").(string), "vmware")
		if err != nil {
			return diag.Errorf("Could not read the marketplace item : %s", err)
		}
		if vmwareItemInfo == nil {
			return diag.Errorf("Could not find marketplace item info with id : %s", d.Get("marketplace_item_id").(string))
		}

		osNetworkAdapters := d.Get("os_network_adapter").([]interface{})
		if osNetworkAdapters != nil && len(osNetworkAdapters) != len(vmwareItemInfo.NetworkAdapters) {
			return diag.Errorf("the number of os_network_adapter (%d) must match the number of network adapters in the marketplace item (%d)", len(osNetworkAdapters), len(vmwareItemInfo.NetworkAdapters))
		}

		networkData := []client.NetworkDataMapping{}
		for i, networkAdapter := range vmwareItemInfo.NetworkAdapters {
			osNetworkAdapter := osNetworkAdapters[i].(map[string]interface{})
			networkData = append(networkData, client.NetworkDataMapping{
				SourceNetworkName:    networkAdapter.NetworkName,
				DestinationNetworkId: osNetworkAdapter["network_id"].(string),
			})
		}

		activityId, err = c.Marketplace().Item().DeployVMWareItem(ctx, &client.MarketplaceVMWareDeployementRequest{
			Name:          name,
			ID:            d.Get("marketplace_item_id").(string),
			DatacenterID:  d.Get("datacenter_id").(string),
			HostClusterID: d.Get("host_cluster_id").(string),
			HostID:        d.Get("host_id").(string),
			DatastoreID:   d.Get("datastore_id").(string),
			NetworkData:   networkData,
			DeployOptions: deployOptions,
		})
		if err != nil {
			return diag.Errorf("failed to deploy marketplace item: %s. If the deployment was started platform-side the virtual machine may exist outside the Terraform state — audit the one named %q before re-applying.", err, name)
		}

		activity, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		setIdFromActivityState(d, activity)
		if err != nil {
			return recoverVMCreateFailure(ctx, d, c.Compute().VirtualMachine().Read, activity, activityId, name,
				"failed to deploy marketplace item", err)
		}
	} else {
		// #395 runtime backstop: the from-scratch create sends memory and cpu
		// verbatim. The plan-time guard fails open when the deployment mode is
		// unknown, so reject a zero (omitted/uninitialised) value here too.
		if d.Get("memory").(int) <= 0 || d.Get("cpu").(int) <= 0 {
			return diag.Errorf("`memory` and `cpu` must be set (>= 1) when deploying a virtual machine from scratch (`guest_operating_system_moref`)")
		}
		activityId, err = c.Compute().VirtualMachine().Create(ctx, &client.CreateVirtualMachineRequest{
			Name:                      name,
			DatacenterId:              d.Get("datacenter_id").(string),
			HostId:                    d.Get("host_id").(string),
			HostClusterId:             d.Get("host_cluster_id").(string),
			DatastoreId:               d.Get("datastore_id").(string),
			DatastoreClusterId:        d.Get("datastore_cluster_id").(string),
			Memory:                    d.Get("memory").(int),
			CPU:                       d.Get("cpu").(int),
			GuestOperatingSystemMoref: d.Get("guest_operating_system_moref").(string),
		})
		if err != nil {
			return diag.Errorf("failed to create virtual machine: %s. If the creation was started platform-side the virtual machine may exist outside the Terraform state — audit the one named %q before re-applying.", err, name)
		}

		activity, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		setIdFromActivityConcernedItems(d, activity, "virtual_machine")
		if err != nil {
			return recoverVMCreateFailure(ctx, d, c.Compute().VirtualMachine().Read, activity, activityId, name,
				"failed to create virtual machine", err)
		}
	}

	disks, err := c.Compute().VirtualDisk().List(ctx, &client.VirtualDiskFilter{
		VirtualMachineID: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to retrieve OS disks: %s", err)
	}

	// Overwrite with the desired config
	osDisks := helpers.UpdateNestedMapItems(d, helpers.FlattenOSDisksData(disks), "os_disk")

	if err := d.Set("os_disk", osDisks); err != nil {
		return diag.FromErr(err)
	}

	networkAdapters, err := c.Compute().NetworkAdapter().List(ctx, &client.NetworkAdapterFilter{
		VirtualMachineID: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to retrieve OS network adapters: %s", err)
	}

	// Overwrite with the desired config
	// UpdateNestedMapItems sizes the state it writes from the LIVE adapters, so a
	// configured block beyond that count never reaches the state and no API call is
	// ever made for it. Silently discarding a deliberately chosen static IP is not
	// acceptable: surface it instead.
	if diags := rejectInlineAdapterIPWithoutLiveAdapter(osAdapterIPConfigured(d.GetRawConfig()), len(networkAdapters), d.Id()); diags != nil {
		return diags
	}

	osNetworkAdapters := helpers.UpdateNestedMapItems(d, helpers.FlattenOSNetworkAdaptersData(networkAdapters), "os_network_adapter")

	if err := d.Set("os_network_adapter", osNetworkAdapters); err != nil {
		return diag.FromErr(err)
	}

	if len(d.Get("customize").([]interface{})) > 0 {
		customizationRequest := helpers.BuildGuestOSCustomizationRequest(ctx, d)
		activityId, err = c.Compute().VirtualMachine().CustomizeGuestOS(ctx, d.Id(), customizationRequest)
		if err != nil {
			return diag.Errorf("failed to customize virtual machine guest os: %s", err)
		}

		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("an error has occured while customizing virtual machine guest os, %s", err)
		}
	}

	if len(d.Get("backup_sla_policies").(*schema.Set).List()) > 0 {
		// First we need to update the catalog
		jobs, err := c.Backup().Job().List(ctx, &client.BackupJobFilter{
			Type: "catalog",
		})
		if err != nil {
			return diag.Errorf("failed to find catalog job: %s", err)
		}

		var job = &client.BackupJob{}
		for _, currJob := range jobs {
			if currJob.Name == "Hypervisor Inventory" {
				job = currJob
			}
		}

		activityId, err := c.Backup().Job().Run(ctx, &client.BackupJobRunRequest{
			JobId: job.ID,
		})
		if err != nil {
			return diag.Errorf("failed to update catalog: %s", err)
		}

		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to update catalog, %s", err)
		}

		_, err = c.Backup().VirtualMachine().WaitForInventory(ctx, d.Id(), getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to find virtual machine in backup inventory : %s", err)
		}

		slaPolicies := []string{}
		for _, policy := range d.Get("backup_sla_policies").(*schema.Set).List() {
			slaPolicies = append(slaPolicies, policy.(string))
		}
		activityId, err = c.Backup().SLAPolicy().AssignVirtualMachine(ctx, &client.BackupAssignVirtualMachineRequest{
			VirtualMachineIds: []string{d.Id()},
			SLAPolicies:       slaPolicies,
		})
		if err != nil {
			return diag.Errorf("failed to assign policies to virtual machine, %s", err)
		}

		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to assign policies to virtual machine, %s", err)
		}
	}

	return updateVirtualMachine(ctx, d, meta, d.Get("power_state").(string) == "on", true)
}

// vmwareVPCRelocationPatch is the PURE decision of the VPC static-IP reconciliation
// on the VMware surface: the payload to push, or nil when there is nothing to do.
//
// Split out of the update closure so the invariant that matters is unit testable
// without an API client: NOTHING is pushed when the configured address already IS
// the live one. That is not an optimisation. The create tail-calls the update, so
// right after a create the configured address is already registered; re-sending it
// would relocate the static IP onto itself. The payload also carries the adapter's
// LIVE network and MAC rather than the planned ones, because the registration is
// keyed by MAC and the network patch has already run by this point.
//
// A non-VPC adapter never yields a payload: a static IP has no meaning there, and
// the preflight already rejected that configuration.
func vmwareVPCRelocationPatch(configuredIP string, fresh *client.NetworkAdapter, liveIP string) *client.UpdateNetworkAdapterRequest {
	if fresh == nil || fresh.VPC == nil {
		return nil
	}
	ip := vpcStaticIPToPush(configuredIP != "", configuredIP, liveIP, true)
	if ip == "" {
		return nil
	}
	return &client.UpdateNetworkAdapterRequest{
		ID:           fresh.ID,
		NewNetworkId: fresh.Network.ID,
		// The adapter's OWN live autoConnect, not `connected`: the request field is
		// autoConnect and it has no omitempty, so sending the wrong one would flip an
		// unrelated setting as a side effect of relocating an address.
		AutoConnect: fresh.AutoConnect,
		MacAddress:  fresh.MacAddress,
		IPAddress:   ip,
	}
}

func computeVirtualMachineRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)
	var diags diag.Diagnostics

	// Récupérer la machine virtuelle par son ID
	id := d.Id()
	vm, err := c.Compute().VirtualMachine().Read(ctx, id)
	if err != nil {
		return diag.Errorf("the virtual machine could not be read: %s", err)
	}
	if vm == nil {
		// A nil read is NOT auto-treated as a deletion: since #384 it is a
		// definitive 404 (a genuine 403 surfaces as an access-denied error
		// above). We never auto-remove the resource; we confirm liveness against
		// a strict machine-manager-scoped listing and otherwise fail closed (#281).
		mmID := d.Get("machine_manager_id").(string)
		return confirmVMwareDeviceOrKeep(ctx, id, "virtual machine", "machine manager", mmID,
			func(ctx context.Context) ([]string, error) {
				vms, err := c.Compute().VirtualMachine().ListStrict(ctx, &client.VirtualMachineFilter{MachineManagerID: mmID})
				if err != nil {
					return nil, err
				}
				ids := make([]string, 0, len(vms))
				for _, m := range vms {
					if m != nil {
						ids = append(ids, m.ID)
					}
				}
				return ids, nil
			})
	}

	memoryLimit, err := vmwareReadMemoryLimit(ctx, d, vm)
	if err != nil {
		if !vmwareRawAttribute(d.GetRawConfig(), "memory_limit").IsNull() {
			return diag.FromErr(err)
		}
		// Standalone refresh has no configuration. A computed value in
		// prior state does not establish that the operator manages it.
		diags = append(diags, diag.Diagnostic{
			Severity: diag.Warning,
			Summary:  "Unable to refresh memory_limit",
			Detail:   fmt.Sprintf("%s. Terraform kept the previous value, if any. Check the VM memory settings before relying on this plan. Resolve this warning before managing memory_limit or changing the reservation.", err),
		})
	}

	// Normaliser le power state pour qu'il soit cohérent avec l'entrée
	switch vm.PowerState {
	case "running":
		vm.PowerState = "on"
	case "stopped":
		vm.PowerState = "off"
	default:
		return diag.Errorf("unknown power state %q", vm.PowerState)
	}

	// Récupérer les SLA policies
	slaPolicies, err := c.Backup().SLAPolicy().List(ctx, &client.BackupSLAPolicyFilter{
		VirtualMachineId: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to get sla policies: %s", err)
	}

	slaPoliciesIds := []string{}
	for _, slaPolicy := range slaPolicies {
		slaPoliciesIds = append(slaPoliciesIds, slaPolicy.ID)
	}

	// Mapper les données en utilisant la fonction helper
	vmData := helpers.FlattenVirtualMachine(vm)
	if memoryLimit != nil {
		vmData["memory_limit"] = *memoryLimit
	}
	vmData["backup_sla_policies"] = slaPoliciesIds

	// Récupérer les OS disks
	osDisks := []interface{}{}
	for _, osDisk := range d.Get("os_disk").([]interface{}) {
		if osDisk == nil {
			continue
		}
		osDiskId := osDisk.(map[string]interface{})["id"].(string)
		if osDiskId != "" {
			disk, err := c.Compute().VirtualDisk().Read(ctx, osDiskId)
			if err != nil {
				return diag.Errorf("failed to read os disk: %s", err)
			}
			if disk == nil {
				return diag.Errorf("os disk not found: %s for virtual machine: %s", osDiskId, id)
			}
			osDisks = append(osDisks, helpers.FlattenOSDiskData(disk))
		}
	}
	vmData["os_disk"] = osDisks

	// Récupérer les OS network adapters
	osNetworkAdapters := []interface{}{}
	for _, osNetworkAdapter := range d.Get("os_network_adapter").([]interface{}) {
		if osNetworkAdapter == nil {
			continue
		}
		osNetworkAdapterId := osNetworkAdapter.(map[string]interface{})["id"].(string)
		if osNetworkAdapterId != "" {
			networkAdapter, err := c.Compute().NetworkAdapter().Read(ctx, osNetworkAdapterId)
			if err != nil {
				return diag.Errorf("failed to read os network adapter: %s", err)
			}
			if networkAdapter == nil {
				return diag.Errorf("os network adapter not found: %s for virtual machine: %s", osNetworkAdapterId, id)
			}
			// ip_address is write-only (the platform never echoes the registered VPC
			// static IP on the adapter object), so the flatten cannot re-derive it.
			// Carry the previous state value across, or every refresh blanks the
			// attribute and leaves a permanent diff.
			osNetworkAdapters = append(osNetworkAdapters,
				preserveInlineAdapterIP(osNetworkAdapter, helpers.FlattenOSNetworkAdapterData(networkAdapter)))
		}
	}
	vmData["os_network_adapter"] = osNetworkAdapters

	// Récupérer les tags
	tags, err := c.Tag().Resource().Read(ctx, d.Id())
	if err != nil {
		return diag.Errorf("failed to get tags: %s", err)
	}

	tagsMap := make(map[string]interface{})
	for _, tag := range tags {
		tagsMap[tag.Key] = tag.Value
	}
	vmData["tags"] = tagsMap

	// Définir les données dans le state
	for k, v := range vmData {
		if err := d.Set(k, v); err != nil {
			return diag.FromErr(err)
		}
	}

	return diags
}

// buildVMwareBootOptionsFromRaw builds the boot options payload from the
// merged block values and the raw-config block. The three Optional+Computed
// booleans are only carried when the raw configuration explicitly sets
// them: a value merged through Computed is not write intent (#246 class,
// #264 plan Lot D).
func buildVMwareBootOptionsFromRaw(rawBlock cty.Value, block map[string]interface{}) *client.BootOptions {
	opts := &client.BootOptions{}
	setBoolIfConfigured := func(attr string, target **bool) {
		if v := rawBlock.GetAttr(attr); v.IsKnown() && !v.IsNull() {
			b := v.True()
			*target = &b
		}
	}
	setIntIfConfigured := func(attr string, target **int) {
		if v := rawBlock.GetAttr(attr); v.IsKnown() && !v.IsNull() {
			big, _ := v.AsBigFloat().Int64()
			i := int(big)
			*target = &i
		}
	}
	setIntIfConfigured("boot_delay", &opts.BootDelay)
	setIntIfConfigured("boot_retry_delay", &opts.BootRetryDelay)
	setBoolIfConfigured("boot_retry_enabled", &opts.BootRetryEnabled)
	setBoolIfConfigured("enter_bios_setup", &opts.EnterBIOSSetup)
	setBoolIfConfigured("efi_secure_boot_enabled", &opts.EFISecureBootEnabled)
	if v := rawBlock.GetAttr("firmware"); v.IsKnown() && !v.IsNull() {
		opts.Firmware = strings.ToLower(v.AsString())
	}
	if opts.BootDelay == nil && opts.BootRetryDelay == nil && opts.BootRetryEnabled == nil &&
		opts.EnterBIOSSetup == nil && opts.EFISecureBootEnabled == nil && opts.Firmware == "" {
		// A present block with no configured attribute carries no write
		// intent: sending an empty bootOptions object could reset live
		// values platform-side (FF-4).
		return nil
	}
	return opts
}

// buildVMwareBootOptions returns the boot options payload only when the
// boot_options block is explicitly present in the raw configuration: the
// block is Optional+Computed, so the merged d.Get value re-pushed live
// values on every update (the create chains into update).
func buildVMwareBootOptions(d *schema.ResourceData) *client.BootOptions {
	raw := d.GetRawConfig()
	if raw.IsNull() || !raw.IsKnown() {
		return nil
	}
	rawList := raw.GetAttr("boot_options")
	if rawList.IsNull() || !rawList.IsKnown() || rawList.LengthInt() == 0 {
		return nil
	}
	merged := d.Get("boot_options").([]interface{})
	if len(merged) == 0 || merged[0] == nil {
		return nil
	}
	return buildVMwareBootOptionsFromRaw(rawList.Index(cty.NumberIntVal(0)), merged[0].(map[string]interface{}))
}

// vmwareSizingChange captures the current (authoritative) and desired sizing /
// hot-flag values used to decide whether a VMware update needs a power cycle
// (#397). "cur*" come from the live VM (apply) or the prior state (plan); "new*"
// are the resolved desired values. *HotAddChanged is true only when the flag is
// explicitly configured to a value different from the current one.
type vmwareSizingChange struct {
	running                                     bool
	curMem, newMem                              int
	curCPU, newCPU                              int
	curCores, newCores                          int
	curMemHotAdd, curCPUHotAdd, curCPUHotRemove bool
	memHotAddChanged, cpuHotAddChanged          bool
}

// vmwareNeedsPowerCycle reports whether applying the change to a VMware VM
// requires powering it off first. Single source of truth shared by the plan-time
// guard and the apply path (#397). A powered-off VM never needs a cycle.
func vmwareNeedsPowerCycle(ch vmwareSizingChange) bool {
	if !ch.running {
		return false
	}
	// memory: a decrease can never be hot-applied (no RAM hot-remove); an increase
	// needs memory hot-add enabled on the live VM.
	if ch.newMem != 0 && ch.newMem != ch.curMem {
		if ch.newMem < ch.curMem || !ch.curMemHotAdd {
			return true
		}
	}
	// cpu: an increase needs cpu hot-add, a decrease needs cpu hot-remove.
	if ch.newCPU != 0 && ch.newCPU != ch.curCPU {
		if ch.newCPU > ch.curCPU && !ch.curCPUHotAdd {
			return true
		}
		if ch.newCPU < ch.curCPU && !ch.curCPUHotRemove {
			return true
		}
	}
	// cores-per-socket is a topology change: always requires a power off.
	if ch.newCores != 0 && ch.newCores != ch.curCores {
		return true
	}
	// toggling a hot-add capability flag itself requires a power off.
	if ch.memHotAddChanged || ch.cpuHotAddChanged {
		return true
	}
	return false
}

// vmwareSizingNeedsPatch reports whether the resolved desired sizing/hardware
// values diverge from the live VM (or a non-live-comparable field changed), i.e.
// whether the update PATCH must be sent at all. When false, the update touches
// none of these fields (e.g. a power_state-only, rename-only or tags-only change)
// and no PATCH — hence no power cycle — must happen (#397).
func vmwareSizingNeedsPatch(memory, cpu, cores int, memHotAdd, cpuHotAdd, cpuHotRemove bool, live *client.VirtualMachine, reservationChanged, exposeChanged, bootChanged bool) bool {
	return memory != live.Memory ||
		cpu != live.Cpu ||
		cores != live.NumCoresPerSocket ||
		memHotAdd != live.MemoryHotAddEnabled ||
		cpuHotAdd != live.CpuHotAddEnabled ||
		cpuHotRemove != live.CpuHotRemoveEnabled ||
		reservationChanged || exposeChanged || bootChanged
}

// Raw config establishes presence. Only the planned value reflects ignore_changes.
// Keep the live value for omitted flags, even on unrelated sizing updates.
func resolveVMwareBoolFromConfig(raw cty.Value, attr string, planned, live bool) (value, changed bool) {
	v := vmwareRawAttribute(raw, attr)
	if !v.IsKnown() || v.IsNull() {
		return live, false
	}
	return planned, planned != live
}

// vmwareBuildSizingRequest assembles the VMware update payload. Sizing and hot
// flags are reasserted from resolved live values; allocation and boot settings
// are included only when explicitly configured.
func vmwareBuildSizingRequest(d *schema.ResourceData, memory, cpu, cores int, memHotAdd, cpuHotAdd, cpuHotRemove bool) *client.UpdateVirtualMachineRequest {
	req := &client.UpdateVirtualMachineRequest{
		Id:                           d.Id(),
		Ram:                          memory,
		Cpu:                          cpu,
		CorePerSocket:                cores,
		HotCpuAdd:                    cpuHotAdd,
		HotCpuRemove:                 cpuHotRemove,
		HotMemAdd:                    memHotAdd,
		ExposeHardwareVirtualization: d.Get("expose_hardware_virtualization").(bool),
	}
	req.BootOptions = buildVMwareBootOptions(d)
	vmwareSetMemoryAllocationRequest(d, req)
	return req
}

// vmwareSendSizingPatch sends the update PATCH and waits for completion.
func vmwareSendSizingPatch(ctx context.Context, c *client.Client, req *client.UpdateVirtualMachineRequest) diag.Diagnostics {
	activityId, err := c.Compute().VirtualMachine().Update(ctx, req)
	if err != nil {
		return diag.Errorf("failed to update virtual machine: %s", err)
	}
	if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
		return diag.Errorf("failed to update virtual machine, %s", err)
	}
	if req.MemoryReservation != nil {
		if observation, ok := ctx.Value(vmwareAllocationContextKey{}).(*vmwareAllocationObservation); ok {
			observation.reservationPending = false
		}
	}
	return nil
}

// vmwarePowerAction powers the VM on/off and waits. For "on" it resolves a host
// placement recommendation, mirroring the rest of the resource.
func vmwarePowerAction(ctx context.Context, c *client.Client, vm *client.VirtualMachine, id, action string) diag.Diagnostics {
	req := &client.PowerRequest{ID: id, DatacenterId: vm.Datacenter.ID, PowerAction: action}
	if action == "on" {
		reco, err := helpers.GetPowerRecommendation(vm, "on", ctx, c)
		if err != nil {
			return diag.Errorf("failed to get power recommendation for virtual machine: %s", err)
		}
		req.Recommendation = reco
	}
	activityId, err := c.Compute().VirtualMachine().Power(ctx, req)
	if err != nil {
		return diag.Errorf("failed to power %s virtual machine: %s", action, err)
	}
	if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
		return diag.Errorf("failed to power %s virtual machine, %s", action, err)
	}
	return nil
}

// vmwareCreateSizingPatch applies the sizing/hardware PATCH on the create path
// (customizing). Unchanged #395 behaviour: resolve an omitted sizing value from
// the live VM and PATCH unconditionally; no power orchestration during create.
func vmwareCreateSizingPatch(ctx context.Context, c *client.Client, d *schema.ResourceData) diag.Diagnostics {
	dMemory := d.Get("memory").(int)
	dCPU := d.Get("cpu").(int)
	dCores := d.Get("num_cores_per_socket").(int)
	var live *client.VirtualMachine
	limitConfigured := !vmwareRawAttribute(d.GetRawConfig(), "memory_limit").IsNull()
	allocationConfigured := limitConfigured || vmwareReservationChange(d) != nil
	if dMemory == 0 || dCPU == 0 || dCores == 0 || allocationConfigured {
		var rerr error
		live, rerr = c.Compute().VirtualMachine().Read(ctx, d.Id())
		if rerr != nil {
			return diag.Errorf("failed to read virtual machine to resolve memory/cpu/num_cores_per_socket: %s", rerr)
		}
	}
	if allocationConfigured {
		if _, err := vmwarePrepareMemoryLimit(ctx, d, live); err != nil {
			return diag.FromErr(err)
		}
	}
	memory, cpu, cores, rerr := resolveVMwareUpdateSizing(dMemory, dCPU, dCores, live)
	if rerr != nil {
		return diag.Errorf("%s", rerr)
	}
	req := vmwareBuildSizingRequest(d, memory, cpu, cores,
		d.Get("memory_hot_add_enabled").(bool), d.Get("cpu_hot_add_enabled").(bool), d.Get("cpu_hot_remove_enabled").(bool))
	return vmwareSendSizingPatch(ctx, c, req)
}

// vmwareUpdateSizing applies the sizing/hardware PATCH on the genuine-update path
// (#397). The live VM is the authority: it never pushes a spurious 0 (#395) nor a
// spurious flag change, skips the PATCH entirely when nothing diverges from live,
// and power-cycles (off -> PATCH -> on) only when the change cannot be applied
// hot — gated by allow_vm_restart, or implied when the VM is being powered off
// anyway. Returns powerSettled=true when it drove the power state so the caller
// skips the trailing updatePower step.
func vmwareUpdateSizing(ctx context.Context, c *client.Client, d *schema.ResourceData) (bool, diag.Diagnostics) {
	live, err := c.Compute().VirtualMachine().Read(ctx, d.Id())
	if err != nil {
		return false, diag.Errorf("failed to read virtual machine before update: %s", err)
	}
	if live == nil {
		return false, diag.Errorf("the virtual machine %s could not be read (it no longer exists or the token is not allowed to read it); refusing to update to avoid acting on unknown live state", d.Id())
	}
	limitChanged, err := vmwarePrepareMemoryLimit(ctx, d, live)
	if err != nil {
		return false, refuseBeforeAnyMutation(d, diag.FromErr(err))
	}

	memory, cpu, cores, rerr := resolveVMwareUpdateSizing(d.Get("memory").(int), d.Get("cpu").(int), d.Get("num_cores_per_socket").(int), live)
	if rerr != nil {
		return false, diag.Errorf("%s", rerr)
	}
	raw := d.GetRawConfig()
	memHotAdd, memHotAddChanged := resolveVMwareBoolFromConfig(raw, "memory_hot_add_enabled", d.Get("memory_hot_add_enabled").(bool), live.MemoryHotAddEnabled)
	cpuHotAdd, cpuHotAddChanged := resolveVMwareBoolFromConfig(raw, "cpu_hot_add_enabled", d.Get("cpu_hot_add_enabled").(bool), live.CpuHotAddEnabled)
	cpuHotRemove, _ := resolveVMwareBoolFromConfig(raw, "cpu_hot_remove_enabled", d.Get("cpu_hot_remove_enabled").(bool), live.CpuHotRemoveEnabled)

	if !limitChanged && !vmwareSizingNeedsPatch(memory, cpu, cores, memHotAdd, cpuHotAdd, cpuHotRemove, live,
		vmwareReservationChange(d) != nil, d.HasChange("expose_hardware_virtualization"), d.HasChange("boot_options")) {
		return false, nil
	}

	req := vmwareBuildSizingRequest(d, memory, cpu, cores, memHotAdd, cpuHotAdd, cpuHotRemove)

	running := live.PowerState == "running"
	needsCycle := vmwareNeedsPowerCycle(vmwareSizingChange{
		running:          running,
		curMem:           live.Memory,
		newMem:           memory,
		curCPU:           live.Cpu,
		newCPU:           cpu,
		curCores:         live.NumCoresPerSocket,
		newCores:         cores,
		curMemHotAdd:     live.MemoryHotAddEnabled,
		curCPUHotAdd:     live.CpuHotAddEnabled,
		curCPUHotRemove:  live.CpuHotRemoveEnabled,
		memHotAddChanged: memHotAddChanged,
		cpuHotAddChanged: cpuHotAddChanged,
	})

	if !needsCycle || !running {
		// Hot-applicable, or the VM is already off: PATCH directly.
		return false, vmwareSendSizingPatch(ctx, c, req)
	}

	// A running VM that must be power-cycled.
	finalOff := d.Get("power_state").(string) == "off"
	if !finalOff && !d.Get("allow_vm_restart").(bool) {
		return false, diag.Errorf("updating memory, cpu or num_cores_per_socket (or toggling memory_hot_add_enabled / cpu_hot_add_enabled) on a powered-on virtual machine that does not support the change while running requires a restart; set `allow_vm_restart = true` to let the provider power-cycle the virtual machine, or power it off (`power_state = \"off\"`)")
	}

	if diags := vmwarePowerAction(ctx, c, live, d.Id(), "off"); diags != nil {
		// The power-off activity may have been accepted (or even completed) before
		// the wait failed; if the VM is meant to end on, make a best-effort attempt
		// to power it back on rather than risk leaving a production VM off.
		return true, vmwareCompensatePowerOn(ctx, c, live, d.Id(), !finalOff, diags)
	}
	if diags := vmwareSendSizingPatch(ctx, c, req); diags != nil {
		return true, vmwareCompensatePowerOn(ctx, c, live, d.Id(), !finalOff, diags)
	}
	if finalOff {
		return true, nil // intentionally left off; skip updatePower.
	}
	if diags := vmwarePowerAction(ctx, c, live, d.Id(), "on"); diags != nil {
		return true, vmwareCompensatePowerOn(ctx, c, live, d.Id(), true, diags)
	}
	return true, nil
}

// vmwareCompensatePowerOn is the failure path after the VM was powered off for a
// #397 resize. It makes a best-effort attempt to power the VM back on (when it is
// meant to end on), reads the live power state for the diagnostic only (never
// mutating the Terraform state), and always returns the original error so the
// apply fails loudly and convergence is left to a subsequent refresh + apply.
func vmwareCompensatePowerOn(ctx context.Context, c *client.Client, vm *client.VirtualMachine, id string, restoreOn bool, cause diag.Diagnostics) diag.Diagnostics {
	if !restoreOn {
		return cause
	}
	base := "the virtual machine was powered off to apply a memory/cpu/num_cores_per_socket change and the operation failed before it was powered back on"
	if diags := vmwarePowerAction(ctx, c, vm, id, "on"); diags != nil {
		state := "unknown"
		if live, rerr := c.Compute().VirtualMachine().Read(ctx, id); rerr == nil && live != nil {
			state = live.PowerState
		}
		return append(cause, diag.Diagnostic{
			Severity: diag.Error,
			Summary:  "virtual machine may have been left powered off",
			Detail:   fmt.Sprintf("%s, and the automatic power-on also failed (live power state: %q). Run `terraform refresh` then `terraform apply` again, and power the VM on manually if needed.", base, state),
		})
	}
	return append(cause, diag.Diagnostic{
		Severity: diag.Warning,
		Summary:  "virtual machine was powered back on after a failed resize",
		Detail:   base + ", but it was successfully powered back on. Re-run `terraform apply` to converge.",
	})
}

// osDiskCapacityShrink reports whether requestedCap is an explicit shrink of a
// live OS disk. vSphere cannot shrink a virtual disk, so this must be refused at
// plan time (and as an apply backstop) rather than failing with an opaque
// "Invalid operation" activity on every apply (#394). An omitted capacity
// (Optional+Computed) resolves to 0 here and is never treated as a shrink; an
// explicit non-positive value is rejected upstream by the schema ValidateFunc.
func osDiskCapacityShrink(liveCap, requestedCap int) bool {
	return requestedCap > 0 && liveCap > 0 && requestedCap < liveCap
}

func computeVirtualMachineUpdate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	return updateVirtualMachine(ctx, d, meta, d.HasChange("power_state"), false)
}

func updateVirtualMachine(ctx context.Context, d *schema.ResourceData, meta any, updatePower bool, customizing bool) (diags diag.Diagnostics) {
	c := getClient(meta)
	ctx, recoverMemoryAllocation := vmwareTrackMemoryAllocation(ctx, d, c)
	defer recoverMemoryAllocation(&diags)

	// Structural state-safety guarantee: ANY error from this function rolls the
	// unapplied inline VPC static IPs back, so no error return can record an address
	// that was never applied. See rollbackInlineAdapterIPsOnAnyError.
	defer rollbackInlineAdapterIPsOnAnyError(d, &diags)
	if err := vmwareMemoryLimitConfigCheck(d); err != nil {
		return refuseBeforeAnyMutation(d, diag.FromErr(err))
	}

	if d.Id() == "" {
		return diag.Errorf("internal error: updateVirtualMachine called without a virtual machine id")
	}

	if !customizing && d.HasChange("cloud_init") {
		// Cloud-init may stop the VM and mutate vApp properties before its
		// final read. Validate configured allocation first.
		if !vmwareRawAttribute(d.GetRawConfig(), "memory_limit").IsNull() ||
			vmwareReservationChange(d) != nil {
			live, err := c.Compute().VirtualMachine().Read(ctx, d.Id())
			if err != nil {
				return refuseBeforeAnyMutation(d, diag.Errorf("failed to read memory allocation before cloud_init update: %s", err))
			}
			if _, err := vmwarePrepareMemoryLimit(ctx, d, live); err != nil {
				return refuseBeforeAnyMutation(d, diag.FromErr(err))
			}
		}
		return updateVMwareCloudInit(ctx, d, c)
	}

	// The same ip_address preconditions the create enforces must hold on UPDATE, or
	// they are trivially bypassed by adding the argument to an existing adapter. This
	// runs before ANY mutation and, on refusal, leaves the previous state untouched —
	// an apply that also changed something else must not be half-applied by a
	// configuration that was always going to be rejected. Skipped while the resource
	// is new, because Create validated the same blocks before its own calls and then
	// tail-calls this function.
	if diags := validateInlineAdapterIPPreconditions(ctx, d, vmwareNetworkVPCBacked(c), vmwareInlineIPConflict(c)); diags != nil {
		return diags
	}

	// Apply the sizing / hardware PATCH (ram/cpu/corePerSocket/reservation/hot
	// flags/expose/boot_options). powerSettled reports that this step already drove
	// the power state via a #397 power-cycle, so the trailing updatePower block
	// must not act again.
	powerSettled := false
	if customizing {
		// Create chains into update to apply the post-creation config: unchanged
		// #395 behaviour, no power orchestration during create.
		if diags := vmwareCreateSizingPatch(ctx, c, d); diags != nil {
			return diags
		}
	} else {
		settled, diags := vmwareUpdateSizing(ctx, c, d)
		if diags != nil {
			return diags
		}
		powerSettled = settled
	}

	// activityId/err are reused (assigned, not declared) by the customize and
	// backup-SLA blocks below; keep them in function scope.
	var activityId string
	var err error

	if diags := updateTags(ctx, c, d, d.Id(), "vcenter_virtual_machine", "vmware"); diags != nil {
		return diags
	}

	if d.HasChange("name") {
		activityId, err := c.Compute().VirtualMachine().Rename(ctx, d.Id(), d.Get("name").(string))
		if err != nil {
			return diag.Errorf("failed to rename virtual machine, %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to rename virtual machine, %s", err)
		}
	}

	if d.HasChange("guest_operating_system_moref") {
		activityId, err := c.Compute().VirtualMachine().Guest(ctx, d.Id(), &client.UpdateGuestRequest{
			GuestOperatingSystemMoref: d.Get("guest_operating_system_moref").(string),
		})
		if err != nil {
			return diag.Errorf("failed to update virtual machine guest operating system, %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to update virtual machine guest operating system, %s", err)
		}
	}

	if d.HasChange("datacenter_id") || d.HasChange("host_id") || d.HasChange("host_cluster_id") || d.HasChange("datastore_id") || d.HasChange("datastore_cluster_id") {
		activityId, err := c.Compute().VirtualMachine().Relocate(ctx, &client.RelocateVirtualMachineRequest{
			VirtualMachines:    []string{d.Id()},
			Priority:           "highPriority",
			DatacenterId:       d.Get("datacenter_id").(string),
			HostId:             d.Get("host_id").(string),
			HostClusterId:      d.Get("host_cluster_id").(string),
			DatastoreId:        d.Get("datastore_id").(string),
			DatastoreClusterId: d.Get("datastore_cluster_id").(string),
		})
		if err != nil {
			return diag.Errorf("failed to relocate virtual machine, %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to relocate virtual machine, %s", err)
		}
	}

	if d.HasChange("customize") && !customizing {
		vm, vmDiags := readVirtualMachineForOp(ctx, c, d.Id(), "update")
		if vmDiags.HasError() {
			return vmDiags
		}
		if vm.PowerState == "running" {
			activityId, err := c.Compute().VirtualMachine().Power(ctx, &client.PowerRequest{
				ID:           d.Id(),
				DatacenterId: vm.Datacenter.ID,
				PowerAction:  "off",
			})
			if err != nil {
				return diag.Errorf("failed to power off virtual machine: %s", err)
			}
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to power off virtual machine, %s", err)
			}
		}

		customizationRequest := helpers.BuildGuestOSCustomizationRequest(ctx, d)
		activityId, err = c.Compute().VirtualMachine().CustomizeGuestOS(ctx, d.Id(), customizationRequest)
		if err != nil {
			return diag.Errorf("failed to customize virtual machine guest os: %s", err)
		}

		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("an error has occured while customizing virtual machine guest os, %s", err)
		}

		if vm.PowerState == "running" {
			recommendation, err := helpers.GetPowerRecommendation(vm, vm.PowerState, ctx, c)
			if err != nil {
				return diag.Errorf("failed to get power recommendation for virtual machine: %s", err)
			}

			activityId, err := c.Compute().VirtualMachine().Power(ctx, &client.PowerRequest{
				ID:             d.Id(),
				DatacenterId:   vm.Datacenter.ID,
				PowerAction:    "on",
				Recommendation: recommendation,
			})
			if err != nil {
				return diag.Errorf("failed to power on virtual machine: %s", err)
			}
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to power on virtual machine, %s", err)
			}
		}
	}

	if d.HasChange("backup_sla_policies") {
		backupVm, err := c.Backup().VirtualMachine().Read(ctx, d.Id())
		if err != nil {
			return diag.Errorf("failed to get sla policies of virtual machine %s, %s", d.Id(), err)
		}
		if backupVm == nil {
			jobs, err := c.Backup().Job().List(ctx, &client.BackupJobFilter{
				Type: "catalog",
			})
			if err != nil {
				return diag.Errorf("failed to find catalog job: %s", err)
			}

			var job = &client.BackupJob{}
			for _, currJob := range jobs {
				if currJob.Name == "Hypervisor Inventory" {
					job = currJob
				}
			}

			activityId, err := c.Backup().Job().Run(ctx, &client.BackupJobRunRequest{
				JobId: job.ID,
			})
			if err != nil {
				return diag.Errorf("failed to update catalog: %s", err)
			}

			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to update catalog, %s", err)
			}

			_, err = c.Backup().Job().WaitForCompletion(ctx, job.ID, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to update catalog, %s", err)
			}
		}

		slaPolicies := []string{}
		for _, policy := range d.Get("backup_sla_policies").(*schema.Set).List() {
			slaPolicies = append(slaPolicies, policy.(string))
		}
		activityId, err = c.Backup().SLAPolicy().AssignVirtualMachine(ctx, &client.BackupAssignVirtualMachineRequest{
			VirtualMachineIds: []string{d.Id()},
			SLAPolicies:       slaPolicies,
		})
		if err != nil {
			return diag.Errorf("failed to assign policies to virtual machine, %s", err)
		}

		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to assign policies to virtual machine, %s", err)
		}
	}

	if d.HasChange("os_disk") {
		for i, osDisk := range d.Get("os_disk").([]interface{}) {
			if osDisk == nil {
				continue
			}
			disk := osDisk.(map[string]interface{})
			if disk["id"].(string) != "" && d.HasChange(fmt.Sprintf("os_disk.%d", i)) {
				// #394 pre-flight backstop: refuse a capacity shrink against the LIVE
				// disk size read right before the call, so a stale/unrefreshed plan or
				// out-of-band drift can never push an impossible shrink that vSphere
				// would reject with an opaque "Invalid operation" activity.
				liveDisk, err := c.Compute().VirtualDisk().Read(ctx, disk["id"].(string))
				if err != nil {
					return diag.Errorf("failed to read os disk %s before update: %s", disk["id"].(string), err)
				}
				if liveDisk == nil {
					// Fail closed: the client maps 403/404 to nil, so an unreadable disk
					// must not slip through to a PATCH we cannot prove is not a shrink.
					return diag.Errorf("os disk %s could not be read before update (it no longer exists or the token is not allowed to read it); refusing to update to avoid an unverifiable capacity change", disk["id"].(string))
				}
				if osDiskCapacityShrink(liveDisk.Capacity, disk["capacity"].(int)) {
					return diag.Errorf("cannot shrink os_disk[%d] capacity from %d to %d bytes: vSphere refuses shrinking a virtual disk; set `capacity` to at least %d or omit it", i, liveDisk.Capacity, disk["capacity"].(int), liveDisk.Capacity)
				}
				activityId, err := c.Compute().VirtualDisk().Update(ctx, &client.UpdateVirtualDiskRequest{
					ID:          disk["id"].(string),
					NewCapacity: disk["capacity"].(int),
					DiskMode:    disk["disk_mode"].(string),
				})
				if err != nil {
					return diag.Errorf("failed to update virtual disk: %s", err)
				}
				_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
				if err != nil {
					return diag.Errorf("failed to update virtual disk, %s", err)
				}
			}
		}
	}

	// The blocks are walked when they changed OR whenever any of them configures an
	// ip_address. A HasChange-only gate is not sufficient: ip_address is write-only,
	// so the read preserves its stored value, and a failure that persisted the planned
	// address would make state == config — killing the diff and leaving the address
	// unapplied for good. See inlineAdaptersNeedCollection.
	configuredInlineIPs := osAdapterIPConfigured(d.GetRawConfig())
	if inlineAdaptersNeedCollection(d.HasChange("os_network_adapter"), configuredInlineIPs) {
		for i, osNetworkAdapter := range d.Get("os_network_adapter").([]interface{}) {
			if osNetworkAdapter == nil {
				continue
			}
			networkAdapter := osNetworkAdapter.(map[string]interface{})

			// VPC static IP reconciliation for this block, AFTER the network/mac patch
			// below and against a FRESH read. Deferred to a closure so it runs whether
			// or not the block itself changed: a configured address must converge even
			// when nothing else about the adapter moved.
			reconcileVPCIP := func(adapterID string) diag.Diagnostics {
				configuredIP := configuredInlineIPs[i]
				if configuredIP == "" || adapterID == "" {
					return nil
				}
				fresh, err := c.Compute().NetworkAdapter().Read(ctx, adapterID)
				if err != nil {
					return diag.Errorf("failed to read network adapter %s before VPC IP reconciliation: %s", adapterID, err)
				}
				if fresh == nil {
					return diag.Errorf("network adapter %s not found", adapterID)
				}
				// A non-VPC target was rejected by the preflight; a non-VPC `fresh`
				// here is rare mid-apply drift, so skip rather than error after the
				// network patch already ran.
				if fresh.VPC == nil {
					return nil
				}
				staticIP, err := c.VPC().StaticIP().ReadByMAC(ctx, fresh.MacAddress)
				if err != nil {
					return diag.Errorf("failed to read the current VPC static IP of network adapter %s: %s", adapterID, err)
				}
				req := vmwareVPCRelocationPatch(configuredIP, fresh, adapterVPCStaticIP(true, staticIP))
				if req == nil {
					return nil
				}
				relocateActivity, err := c.Compute().NetworkAdapter().Update(ctx, req)
				if err != nil {
					return diag.Errorf("the VPC static IP of network adapter %s could not be set: %s", adapterID, err)
				}
				if _, err := c.Activity().WaitForCompletion(ctx, relocateActivity, getWaiterOptions(ctx)); err != nil {
					return diag.Errorf("the VPC static IP of network adapter %s could not be set: %s", adapterID, err)
				}
				return nil
			}

			// Check si le fichier tf a un macAddress ou pas
			if networkAdapter["id"].(string) != "" && !d.HasChange(fmt.Sprintf("os_network_adapter.%d", i)) {
				// Nothing about the adapter changed, but a configured address may
				// still have to converge.
				if diags := reconcileVPCIP(networkAdapter["id"].(string)); diags != nil {
					return diags
				}
			}
			if networkAdapter["id"].(string) != "" && d.HasChange(fmt.Sprintf("os_network_adapter.%d", i)) {
				activityId, err := c.Compute().NetworkAdapter().Update(ctx, &client.UpdateNetworkAdapterRequest{
					ID:           networkAdapter["id"].(string),
					NewNetworkId: networkAdapter["network_id"].(string),
					AutoConnect:  networkAdapter["auto_connect"].(bool),
					MacAddress:   networkAdapter["mac_address"].(string),
				})
				if err != nil {
					return diag.Errorf("failed to update network adapter, %s", err)
				}
				_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
				if err != nil {
					return diag.Errorf("failed to update network adapter, %s", err)
				}

				if d.HasChange(fmt.Sprintf("os_network_adapter.%d.connected", i)) {
					var msg string
					var action func(context.Context, string) (string, error)
					if networkAdapter["connected"].(bool) {
						msg = "connect"
						action = c.Compute().NetworkAdapter().Connect
					} else {
						msg = "disconnect"
						action = c.Compute().NetworkAdapter().Disconnect
					}

					// Connecting a network adapter can fail right after the VM has been powered
					// on so we retry here until we reach the timeout
					b := retry.NewFibonacci(1 * time.Second)
					b = retry.WithCappedDuration(20*time.Second, b)

					err = retry.Do(ctx, b, func(ctx context.Context) error {
						activityId, err = action(ctx, networkAdapter["id"].(string))
						if err != nil {
							return err
						}
						_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
						return err
					})
					if err != nil {
						return diag.Errorf("failed to %s network adapter, %s", msg, err)
					}
				}

				// After the network/mac patch: a same-apply move onto a VPC-backed
				// network only now shows the adapter on the VPC, so the address is
				// reconciled here rather than before.
				if diags := reconcileVPCIP(networkAdapter["id"].(string)); diags != nil {
					return diags
				}
			}
		}
	}

	if d.HasChange("extra_config") {
		// Convert map[string]interface{} to map[string]interface{} with proper types
		extraConfigMap := make(map[string]interface{})
		for key, value := range d.Get("extra_config").(map[string]interface{}) {
			convertedValue, err := helpers.ConvertExtraConfigValue(key, value.(string))
			if err != nil {
				return diag.Errorf("failed to convert extra_config value: %s", err)
			}
			extraConfigMap[key] = convertedValue
		}

		activityId, err := c.Compute().VirtualMachine().UpdateExtraConfig(ctx, d.Id(), extraConfigMap)
		if err != nil {
			return diag.Errorf("failed to update extra config: %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to update extra config: %s", err)
		}
	}

	if updatePower && !powerSettled {
		powerState := d.Get("power_state").(string)

		vm, vmDiags := readVirtualMachineForOp(ctx, c, d.Id(), "power")
		if vmDiags.HasError() {
			return vmDiags
		}

		recommendation, err := helpers.GetPowerRecommendation(vm, powerState, ctx, c)
		if err != nil {
			return diag.Errorf("failed to get power recommendation for virtual machine: %s", err)
		}

		activityId, err = c.Compute().VirtualMachine().Power(ctx, &client.PowerRequest{
			ID:             d.Id(),
			DatacenterId:   vm.Datacenter.ID,
			PowerAction:    powerState,
			Recommendation: recommendation,
		})
		if err != nil {
			return diag.Errorf("failed to power %s virtual machine: %s", powerState, err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to power %s virtual machine, %s", powerState, err)
		}
	}

	return computeVirtualMachineRead(ctx, d, meta)
}

// readVirtualMachineForOp reads a VM by id for a CRUD operation and converts an
// absent (nil, nil) read into an actionable diagnostic instead of a nil-pointer
// panic (#386). Since #384 VirtualMachine().Read maps a definitive 404 to a nil
// read (a genuine 403 surfaces as an access-denied error, returned above), so an
// operation on a VM that no longer exists must fail closed here rather than
// dereference nil.
func readVirtualMachineForOp(ctx context.Context, c *client.Client, id, action string) (*client.VirtualMachine, diag.Diagnostics) {
	vm, err := c.Compute().VirtualMachine().Read(ctx, id)
	if err != nil {
		return nil, diag.Errorf("cannot %s virtual machine %s: %s", action, id, err)
	}
	if vm == nil {
		return nil, diag.Errorf("cannot %s virtual machine %s: it could not be read (it no longer exists or your access may have changed). If it was deleted outside Terraform, remove it from the state with `terraform state rm`.", action, id)
	}
	return vm, nil
}

func computeVirtualMachineDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)

	vm, vmDiags := readVirtualMachineForOp(ctx, c, d.Id(), "delete")
	if vmDiags.HasError() {
		return vmDiags
	}

	if vm.PowerState == "running" {
		activityId, err := c.Compute().VirtualMachine().Power(ctx, &client.PowerRequest{
			ID:           d.Id(),
			DatacenterId: vm.Datacenter.ID,
			PowerAction:  "off",
		})
		if err != nil {
			return diag.Errorf("failed to power off virtual machine: %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to power off virtual machine, %s", err)
		}
	}

	activityId, err := c.Compute().VirtualMachine().Delete(ctx, d.Id())
	if err != nil {
		return diag.Errorf("failed to delete virtual machine: %s", err)
	}
	if _, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
		return diag.Errorf("failed to delete virtual machine, %s", err)
	}
	return nil
}

// resourceVirtualMachineResourceV0 returns the V0 schema for state migration
func resourceVirtualMachineResourceV0() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"extra_config": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"key": {
							Type:     schema.TypeString,
							Required: true,
						},
						"value": {
							Type:     schema.TypeString,
							Required: true,
						},
					},
				},
			},
		},
	}
}

// migrateVirtualMachineStateV0toV1 migrates the state from V0 to V1
func migrateVirtualMachineStateV0toV1(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
	// Check if extra_config exists and is in the old format (array)
	if extraConfigRaw, exists := rawState["extra_config"]; exists && extraConfigRaw != nil {
		// Check if it's a slice (old format)
		if extraConfigSlice, ok := extraConfigRaw.([]interface{}); ok {
			// Convert from array format to map format
			extraConfigMap := make(map[string]interface{})

			for _, item := range extraConfigSlice {
				if itemMap, ok := item.(map[string]interface{}); ok {
					if key, keyExists := itemMap["key"]; keyExists {
						if value, valueExists := itemMap["value"]; valueExists {
							if keyStr, keyOk := key.(string); keyOk {
								if valueStr, valueOk := value.(string); valueOk {
									extraConfigMap[keyStr] = valueStr
								}
							}
						}
					}
				}
			}

			// Replace the old array format with the new map format
			rawState["extra_config"] = extraConfigMap
		}
		// If it's already a map or empty, leave it as is
	}

	return rawState, nil
}

// suppressUnmanagedExtraConfigDiff suppresses diff for extra_config keys that are not managed by the user
func suppressUnmanagedExtraConfigDiff(k, old, new string, d *schema.ResourceData) bool {
	// List of supported/manageable extra_config keys
	supportedKeys := map[string]bool{
		"guestinfo.ignition.config.data":           true,
		"guestinfo.ignition.config.data.encoding":  true,
		"guestinfo.afterburn.initrd.network-kargs": true,
		"stealclock.enable":                        true,
		"disk.enableUUID":                          true,
		"pciPassthru.use64BitMMIO":                 true,
		"pciPassthru.64bitMMioSizeGB":              true,
		"guestinfo.userdata":                       true,
		"guestinfo.userdata.encoding":              true,
		"guestinfo.metadata":                       true,
		"guestinfo.metadata.encoding":              true,
	}

	// Extract the key name from the path (e.g., "extra_config.svga.present" -> "svga.present")
	keyName := strings.TrimPrefix(k, "extra_config.")

	// If this is not a supported key and the new value is empty (indicating removal),
	// suppress this diff to prevent Terraform from trying to remove unmanaged keys
	if !supportedKeys[keyName] && new == "" {
		return true // Suppress this diff
	}

	// Suppress case-insensitive differences for all keys
	if strings.EqualFold(old, new) {
		return true // Suppress case differences
	}

	return false // Keep all other diffs
}
