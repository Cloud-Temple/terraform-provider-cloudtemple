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
)

func resourceOpenIaasVirtualMachine() *schema.Resource {
	return &schema.Resource{
		Description: "Create and manage virtual machines over an Open IaaS infrastructure.\n\n" +
			"CPU and memory must be positive. Known, explicitly declared `cpu` and `num_cores_per_socket` values are validated before `lifecycle.ignore_changes`. The `cpu` value must be a multiple of `num_cores_per_socket`. " +
			"Resolved creation topology is also validated, including replacements requested with `-replace` or `replace_triggered_by`. Existing-VM plans defer effective topology checks to the API because they may be intermediate replacement plans. " +
			"Omitted or unknown topology is left to the API. The backend also enforces cpuMax (not exposed separately by this resource) and the CPU limit based on the smallest core count among enabled hosts in the pool. " +
			"These backend checks remain authoritative at apply time; a deferred rejection may occur after earlier apply actions, including powering off a VM for a sizing update.",

		ValidateRawResourceConfigFuncs: []schema.ValidateRawResourceConfigFunc{validateOpenIaasSizingConfig},

		CreateContext: openIaasVirtualMachineCreate,
		ReadContext:   openIaasVirtualMachineRead,
		UpdateContext: openIaasVirtualMachineUpdate,
		DeleteContext: openIaasVirtualMachineDelete,

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: map[string]*schema.Schema{
			//In
			"name": {
				Type:        schema.TypeString,
				Description: "The name of the virtual machine.",
				Required:    true,
			},
			"template_id": {
				Type:          schema.TypeString,
				Description:   "The template identifier.",
				Optional:      true,
				ForceNew:      true,
				ValidateFunc:  validation.IsUUID,
				ConflictsWith: []string{"marketplace_item_id"},
				AtLeastOneOf:  []string{"template_id", "marketplace_item_id"},
			},
			"marketplace_item_id": {
				Type:          schema.TypeString,
				Description:   "The marketplace item identifier to deploy the virtual machine from.",
				Optional:      true,
				ForceNew:      true,
				ValidateFunc:  validation.IsUUID,
				ConflictsWith: []string{"template_id"},
				AtLeastOneOf:  []string{"template_id", "marketplace_item_id"},
			},
			"storage_repository_id": {
				Type:          schema.TypeString,
				Description:   "The storage repository identifier where the virtual machine will be created. Required when `marketplace_item_id` is set.",
				Optional:      true,
				ForceNew:      true,
				ValidateFunc:  validation.IsUUID,
				ConflictsWith: []string{"template_id"},
				RequiredWith:  []string{"marketplace_item_id"},
			},
			"cpu": {
				Type:         schema.TypeInt,
				Description:  "The number of virtual CPUs (at least 1). Must be a multiple of `num_cores_per_socket` when that argument is configured. The backend validates the host capacity limit. Note: Changing this value for a running VM will cause it to be powered off and back on.",
				Required:     true,
				ValidateFunc: validation.IntAtLeast(1),
			},
			"num_cores_per_socket": {
				Type:         schema.TypeInt,
				Description:  "The number of cores per socket (at least 1). When configured, must divide cpu evenly. When omitted, the API manages the topology. Note: Changing this value for a running VM will cause it to be powered off and back on.",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IntAtLeast(1),
			},
			"memory": {
				Type:         schema.TypeInt,
				Description:  "The amount of memory in Bytes (must be greater than 0). Note: Changing this value for a running VM will cause it to be powered off and back on.",
				Required:     true,
				ValidateFunc: validation.IntAtLeast(1),
			},
			"power_state": {
				Type:         schema.TypeString,
				Description:  "The desired power state of the virtual machine. Available values are 'on' and 'off'.",
				Required:     true,
				ValidateFunc: validation.StringInSlice([]string{"on", "off"}, false),
			},
			"host_id": {
				Type:         schema.TypeString,
				Description:  "The host identifier.",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IsUUID,
			},
			"boot_order": {
				Type: schema.TypeList,
				Description: `The boot order of the virtual machine.
Available values are 'Hard-Drive', 'DVD-Drive', and 'Network'.
Order of the elements in the list is the boot order.`,
				Optional: true,
				Computed: true,
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validation.StringInSlice([]string{"Hard-Drive", "DVD-Drive", "Network"}, false),
				},
			},
			"mount_iso": {
				Type:         schema.TypeString,
				Description:  "An ISO disk to mount to on the virtual machine DVD Drive.",
				Optional:     true,
				ValidateFunc: validation.IsUUID,
			},
			"secure_boot": {
				Type:        schema.TypeBool,
				Description: "Whether to enable secure boot. Only available with UEFI boot firmware.",
				Optional:    true,
				Computed:    true,
			},
			"boot_firmware": {
				Type:        schema.TypeString,
				Description: "The boot firmware to use. Available values are 'bios' and 'uefi'.",
				Optional:    true,
				// Computed: marketplace images set it (uefi). Without it the
				// plan never converges (permanent "uefi" -> null drift).
				Computed:     true,
				ValidateFunc: validation.StringInSlice([]string{"bios", "uefi"}, false),
			},
			"auto_power_on": {
				Type:        schema.TypeBool,
				Description: "Whether to automatically start the virtual machine when the host boots.",
				Optional:    true,
			},
			"high_availability": {
				Type:         schema.TypeString,
				Description:  "High Availability configuration for the virtual machine (Default: disabled). Possible values are: 'disabled', 'restart' and 'best-effort'. For more informations, refer to the documentation : https://docs.cloud-temple.com/iaas_opensource/concepts#haute-disponibilit%C3%A9",
				Optional:     true,
				ValidateFunc: validation.StringInSlice([]string{"disabled", "best-effort", "restart"}, false),
				Default:      "disabled",
			},
			"replication_policy_id": {
				Type:         schema.TypeString,
				Description:  "The ID of the replication policy to associate with the virtual machine.",
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.IsUUID,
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
			"wait_for_drivers_timeout": {
				Type:         schema.TypeInt,
				Description:  "The maximum time in seconds to wait for PV drivers to be detected after starting the VM. Set to 0 to skip waiting. Default is 30 seconds.",
				Optional:     true,
				Default:      30,
				ValidateFunc: validation.IntBetween(0, 900),
			},
			"allow_vm_restart": {
				Type: schema.TypeBool,
				Description: `Whether the user allows the povider to restart the VM if necessary operations require it. Default is true.
	The virtual machine will need to be restart when at least one of these properties are modified :
		- "cpu", "ram" or "num_cores_per_socket"
		- "os_disk.size" or "os_disk.name"
		- "os_network_adapter.mac_address"`,
				Optional: true,
				Default:  true,
			},
			"tags": {
				Type:        schema.TypeMap,
				Description: "The tags to attach to the virtual machine.",
				Optional:    true,

				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"cloud_init": {
				Type:     schema.TypeMap,
				Optional: true,
				ForceNew: true,
				Description: `A set of cloud-init compatible key/value used to configure the virtual machine.
					
	List of cloud-init compatible keys :
	- ` + "`cloud_config`" + `
	- ` + "`network_config`" + `

	When using cloud-init, provide ` + "`cloud_config`" + `. ` + "`network_config`" + ` is optional.
	Pass each configured value as plain YAML. Use ` + "`file(...)`" + ` to read configuration files,
	not ` + "`filebase64(...)`" + `: the provider sends these values to the platform unchanged.

	Cloud-init is applied only at creation. Changing this attribute, including replacing
	` + "`filebase64(...)`" + ` with ` + "`file(...)`" + ` in an existing configuration,
	plans a replacement of the virtual machine; it does not update the existing guest in place.
	To avoid replacement for this change, leave the current value unchanged or add
	` + "`lifecycle { ignore_changes = [cloud_init] }`" + ` to the resource.
	Ignoring changes preserves the existing guest configuration; it does not apply the corrected
	YAML to that guest. Terraform still uses the declared value when creating a new VM,
	including a replacement triggered by another change. Review the plan before applying.

	Please note that the virtual machine must have a disk in order to use Cloud-Init.
	
	If you need more informations, please refer to the cloud-init documentation about the NoCloud datasource.

	NB : The cloud-init configuration is only triggered at virtual machine first startup and requires a cloud-init compatible NoCloud.
	For exemple, you can use this [Ubuntu Cloud Image](https://cloud-images.ubuntu.com/) and convert it to an NoCloud.
				`,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				ValidateDiagFunc: validation.MapKeyMatch(regexp.MustCompile(strings.Join([]string{
					"^cloud_config$",
					"^network_config$"},
					"|")), `The following key is not allowed for cloud-init`),
			},
			"os_disk": {
				Type:        schema.TypeList,
				Optional:    true,
				Computed:    true,
				Description: "The operating system disk of the virtual machine.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The name of the operating system disk. (Updating this property implies a disk disconnect-reconnect) The name \"XO CloudConfigDrive\" is reserved by the platform for the cloud-init config drive and cannot be used.",
							// #488: the platform names its cloud-init config drive
							// exactly like this; a user disk declared under the
							// reserved name would be indistinguishable from it.
							// Config-only validation: captured drives living in the
							// STATE (Computed values) are not validated, so polluted
							// states keep planning and self-heal normally.
							ValidateDiagFunc: func(v any, p cty.Path) diag.Diagnostics {
								if v.(string) == helpers.CloudConfigDriveName {
									return diag.Diagnostics{{
										Severity:      diag.Error,
										Summary:       "Reserved os_disk name",
										Detail:        fmt.Sprintf("%q is the name the platform gives to the cloud-init config drive it attaches at deploy time; it cannot be used as an os_disk name.", helpers.CloudConfigDriveName),
										AttributePath: p,
									}}
								}
								return nil
							},
						},
						"size": {
							Type:        schema.TypeInt,
							Optional:    true,
							Computed:    true,
							Description: "The size of the operating system disk in bytes. (Updating this property implies a disk disconnect-reconnect)",
						},
						"connected": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Description: "Whether the disk is connected or not.",
							Deprecated:  "This property is deprecated and will be definitly removed in a future version.",
						},
						"storage_repository_id": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The storage repository where the operating system disk is located.",
						},

						// Out
						"id": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The unique identifier of the virtual disk.",
						},
						"description": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The description of the operating system disk.",
						},
					},
				},
			},
			"os_network_adapter": {
				Type:        schema.TypeList,
				Optional:    true,
				Computed:    true,
				Description: "The network adapters of the virtual machine.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"mac_address": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The MAC address of the network adapter. If not provided, the MAC address will be sourced from the template used.",
						},
						"network_id": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The identifier of the network to which the adapter is connected.  If not provided, the network will be sourced from the template used.",
						},
						"ip_address": {
							Type:         schema.TypeString,
							Optional:     true,
							ValidateFunc: validation.IsIPv4Address,
							Description:  inlineAdapterIPDescription,
						},
						"attached": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Deprecated:  "This property is deprecated and will be definitly removed in a future version.",
							Description: "Whether the network adapter is attached.",
						},
						"tx_checksumming": {
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
							Description: "Whether TX checksumming is enabled on the network adapter.",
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
						"mtu": {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "The maximum transmission unit (MTU) of the network adapter.",
						},
					},
				},
			},

			//Out
			"machine_manager_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The identifier of the machine manager (availability zone).",
			},
			"internal_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The internal identifier of the virtual machine.",
			},
			"dvd_drive": {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The DVD drive of the virtual machine.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The name of the ISO mounted in the DVD drive.",
						},
						"attached": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the DVD drive is attached.",
						},
					},
				},
			},
			// Deprecated: Use pv_drivers and management_agent instead. This field will be removed in a future version.
			"tools": {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The tools installed on the virtual machine. Please note that the tools are only available when the virtual machine is powered on.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"detected": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the tools are detected.",
						},
						"version": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The version of the tools.",
						},
					},
				},
			},
			"pv_drivers": {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The paravirtual (PV) drivers installed on the virtual machine.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"detected": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the PV drivers are detected.",
						},
						"version": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The version of the PV drivers.",
						},
						"are_up_to_date": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the PV drivers are up to date.",
						},
					},
				},
			},
			"management_agent": {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The management agent installed on the virtual machine.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"detected": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the management agent is detected.",
						},
					},
				},
			},
			"operating_system_name": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The name of the operating system installed on the virtual machine.",
			},
			"addresses": {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The addresses of the virtual machine.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"ipv6": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"ipv4": {
							Type:     schema.TypeString,
							Computed: true,
						},
					},
				},
			},
			"pool_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The identifier of the pool to which the virtual machine belongs.",
			},
		},
		CustomizeDiff: customdiff.All(
			openIaasSizingDiff,
			// Plan-time IPAM collision check. Advisory: it skips unresolved
			// network ids, and the create/update preconditions remain the gate.
			func(ctx context.Context, diff *schema.ResourceDiff, meta any) error {
				return inlineAdapterIPCollisionDiff(inlineIPConflictOrNil(meta, openIaasInlineIPConflict))(ctx, diff, meta)
			},
			customdiff.ValidateChange("os_disk", func(ctx context.Context, old, new, meta any) error {
				o := len(old.([]interface{}))
				n := len(new.([]interface{}))
				if n > o && o > 0 {
					return fmt.Errorf("new os_disk blocks are not allowed if that exceeds the number of existing OS disks (%d > %d)", n, o)
				}
				return nil
			}),
			customdiff.ValidateChange("os_network_adapter", func(ctx context.Context, old, new, meta any) error {
				o := len(old.([]interface{}))
				n := len(new.([]interface{}))
				if n > o && o > 0 {
					return fmt.Errorf("new os_network_adapter blocks are not allowed if that exceeds the number of existing OS network adapters (%d > %d)", n, o)
				}
				return nil
			}),
		),
	}
}

// buildOpenIaasCloudInit maps the optional cloud_init schema attribute to the
// client payload. It returns:
//   - nil when cloud_init is absent, empty, or only carries empty values, so the
//     "cloudInit" field is OMITTED from the request (the API rejects an empty
//     cloudInit object with "cloudConfig is required");
//   - an error when cloud_init is set with a network_config but no cloud_config —
//     the API requires cloud_config whenever cloudInit is present, so we fail
//     closed with a clear message instead of forwarding a doomed request;
//   - a populated *client.CloudInit when cloud_config is set (network_config
//     optional).
func buildOpenIaasCloudInit(raw map[string]interface{}) (*client.CloudInit, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	cloudConfig, _ := raw["cloud_config"].(string)
	networkConfig, _ := raw["network_config"].(string)
	if cloudConfig == "" {
		if networkConfig != "" {
			return nil, fmt.Errorf("cloud_init requires cloud_config: set cloud_config (the API rejects a cloud-init without it)")
		}
		return nil, nil
	}
	return &client.CloudInit{CloudConfig: cloudConfig, NetworkConfig: networkConfig}, nil
}

// openIaasCloudInitProvisioned reports whether the resource's cloud_init
// actually provisions a platform config drive, with the exact semantics of
// what Create sends (buildOpenIaasCloudInit: non-empty cloud_config). An
// empty map is omitted from the deploy and creates no drive; a
// network_config-only map fails the Create itself, so on the Read path it
// simply means no drive was ever provisioned (flag false). cloud_init is
// ForceNew, so the answer cannot diverge on a live resource between the
// Create that deployed it and any later Read (#488).
func openIaasCloudInitProvisioned(d *schema.ResourceData) bool {
	raw, _ := d.Get("cloud_init").(map[string]interface{})
	cloudInit, err := buildOpenIaasCloudInit(raw)
	return err == nil && cloudInit != nil
}

// openIaasReservedSourceDiskError fails a create BEFORE anything is deployed
// when the source image (template or marketplace item) carries a disk named
// like the platform's cloud-init config drive while cloud_init is provisioned:
// after the deploy that disk would be indistinguishable from the platform
// drive (#488). Evidence-only rejection: absent or empty source-disk metadata
// passes (incomplete catalogs must not be blocked), the post-deploy ambiguity
// guard remains the net.
func openIaasReservedSourceDiskError(sourceDiskNames []string, cloudInitProvisioned bool) error {
	if !cloudInitProvisioned {
		return nil
	}
	for _, name := range sourceDiskNames {
		if name == helpers.CloudConfigDriveName {
			return fmt.Errorf("the source image carries a disk named %q, which is reserved for the platform's cloud-init config drive: with cloud_init set, that disk could not be told apart from the platform drive after the deploy. Rename the source image disk or remove cloud_init", helpers.CloudConfigDriveName)
		}
	}
	return nil
}

func openIaasVirtualMachineCreate(ctx context.Context, d *schema.ResourceData, meta any) (diags diag.Diagnostics) {
	// Same structural guarantee as the update: a create that fails after the virtual
	// machine exists must not leave an unapplied address recorded either.
	defer rollbackInlineAdapterIPsOnAnyError(d, &diags)
	c := getClient(meta)

	// Fail fast, before creating anything, if an explicit host_id is requested
	// while the VM ends powered off (#355): host placement cannot be stably
	// represented for a powered-off VM.
	if diags := preflightOpenIaaSHostPlacement(d); diags != nil {
		return diags
	}

	// Cloud-Init to configure the virtual machine. A nil result omits the
	// "cloudInit" field entirely — the API rejects an empty cloudInit object.
	cloudInitRaw, _ := d.Get("cloud_init").(map[string]interface{})
	cloudInit, err := buildOpenIaasCloudInit(cloudInitRaw)
	if err != nil {
		return diag.FromErr(err)
	}

	osNetworkAdapters := d.Get("os_network_adapter").([]interface{})

	// Deploy from template
	if d.Get("template_id").(string) != "" {
		template, err := c.Compute().OpenIaaS().Template().Read(ctx, d.Get("template_id").(string))
		if err != nil {
			return diag.Errorf("Could not read the template : %s", err)
		}
		if template == nil {
			return diag.Errorf("Could not find template with id : %s", d.Get("template_id").(string))
		}

		// #488 preflight: fail before creating anything if a template disk
		// carries the reserved cloud-init config drive name.
		templateDiskNames := make([]string, 0, len(template.Disks))
		for _, disk := range template.Disks {
			templateDiskNames = append(templateDiskNames, disk.Name)
		}
		if err := openIaasReservedSourceDiskError(templateDiskNames, cloudInit != nil); err != nil {
			return diag.FromErr(err)
		}

		if osNetworkAdapters != nil && len(osNetworkAdapters) != len(template.NetworkAdapters) {
			return diag.Errorf("the number of os_network_adapter (%d) must match the number of network adapters in the template (%d)", len(osNetworkAdapters), len(template.NetworkAdapters))
		}

		// A configured ip_address is a VPC static IP: it is only honoured on a
		// VPC-backed network (the platform silently discards it elsewhere), so the
		// target network is resolved and validated BEFORE the create POST. Only
		// blocks that explicitly set it are read, from the raw config — the merged
		// map cannot tell an explicit value from a Computed one.
		configuredIPs := osAdapterIPConfigured(d.GetRawConfig())
		networkIDAt := func(index int) string {
			if index >= len(osNetworkAdapters) {
				return ""
			}
			block, ok := osNetworkAdapters[index].(map[string]interface{})
			if !ok {
				return ""
			}
			id, _ := block["network_id"].(string)
			return id
		}
		if diags := rejectInlineAdapterIPSharedNetwork(configuredIPs, networkIDAt, len(osNetworkAdapters)); diags != nil {
			return diags
		}
		if diags := validateInlineAdapterIPsTargetVPC(ctx, configuredIPs, networkIDAt, openIaasNetworkVPCBacked(c)); diags != nil {
			return diags
		}
		// Nothing is ours yet on a create, so any existing registration conflicts.
		if diags := rejectInlineAdapterIPAlreadyRegistered(ctx, configuredIPs, networkIDAt, openIaasInlineIPConflict(c), "", nil); diags != nil {
			return diags
		}

		templateNetworkAdapters := make([]client.OSNetworkAdapter, len(template.NetworkAdapters))
		for i := range template.NetworkAdapters {
			osNetworkAdapter := osNetworkAdapters[i].(map[string]interface{})
			templateNetworkAdapters[i] = client.OSNetworkAdapter{
				NetworkID: osNetworkAdapter["network_id"].(string),
				MAC:       osNetworkAdapter["mac_address"].(string),
				IPAddress: configuredIPs[i],
			}
		}

		activityId, err := c.Compute().OpenIaaS().VirtualMachine().Create(ctx, &client.CreateOpenIaasVirtualMachineRequest{
			Name:            d.Get("name").(string),
			TemplateID:      d.Get("template_id").(string),
			CPU:             d.Get("cpu").(int),
			Memory:          d.Get("memory").(int),
			CloudInit:       cloudInit,
			NetworkAdapters: templateNetworkAdapters,
		})
		if err != nil {
			return diag.Errorf("the virtual machine could not be created: %s", err)
		}
		activity, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		setIdFromActivityState(d, activity)
		if err != nil {
			return diag.Errorf("failed to create virtual machine, %s", err)
		}

		// Deploy from marketplace item
	} else if d.Get("marketplace_item_id").(string) != "" {
		openIaasItemInfo, _, err := c.Marketplace().Item().ReadInfo(ctx, d.Get("marketplace_item_id").(string), "open_iaas")
		if err != nil {
			return diag.Errorf("Could not read the marketplace item : %s", err)
		}
		if openIaasItemInfo == nil {
			return diag.Errorf("Could not find marketplace item info with id : %s", d.Get("marketplace_item_id").(string))
		}

		// #488 preflight: fail before deploying anything if a marketplace item
		// disk carries the reserved cloud-init config drive name.
		itemDiskNames := make([]string, 0, len(openIaasItemInfo.Disks))
		for _, disk := range openIaasItemInfo.Disks {
			itemDiskNames = append(itemDiskNames, disk.Name)
		}
		if err := openIaasReservedSourceDiskError(itemDiskNames, cloudInit != nil); err != nil {
			return diag.FromErr(err)
		}

		if osNetworkAdapters != nil && len(osNetworkAdapters) != len(openIaasItemInfo.NetworkAdapters) {
			return diag.Errorf("the number of os_network_adapter (%d) must match the number of network adapters in the marketplace item (%d)", len(osNetworkAdapters), len(openIaasItemInfo.NetworkAdapters))
		}

		// A configured ip_address is a VPC static IP. The marketplace deploy DOES
		// carry it (networkData[].ipAddress) even though the published swagger omits
		// the field — same discrepancy as the VM-create route in #376. It is only
		// honoured on a VPC-backed network, so the same two preconditions as the
		// template path run BEFORE the deploy POST: the platform silently discards
		// the value on a plain network, and it assigns one explicit address per
		// (virtual machine, network) pair, so two blocks on the same network cannot
		// both carry one. Only blocks that explicitly set it are read, from the raw
		// config — the merged map cannot tell an explicit value from a Computed one.
		marketplaceConfiguredIPs := osAdapterIPConfigured(d.GetRawConfig())
		marketplaceNetworkIDAt := func(index int) string {
			if index >= len(osNetworkAdapters) {
				return ""
			}
			block, ok := osNetworkAdapters[index].(map[string]interface{})
			if !ok {
				return ""
			}
			id, _ := block["network_id"].(string)
			return id
		}
		if diags := rejectInlineAdapterIPSharedNetwork(marketplaceConfiguredIPs, marketplaceNetworkIDAt, len(osNetworkAdapters)); diags != nil {
			return diags
		}
		if diags := validateInlineAdapterIPsTargetVPC(ctx, marketplaceConfiguredIPs, marketplaceNetworkIDAt, openIaasNetworkVPCBacked(c)); diags != nil {
			return diags
		}
		if diags := rejectInlineAdapterIPAlreadyRegistered(ctx, marketplaceConfiguredIPs, marketplaceNetworkIDAt, openIaasInlineIPConflict(c), "", nil); diags != nil {
			return diags
		}

		networkData := []client.NetworkDataMapping{}
		for i, networkAdapter := range openIaasItemInfo.NetworkAdapters {
			osNetworkAdapter := osNetworkAdapters[i].(map[string]interface{})
			networkData = append(networkData, client.NetworkDataMapping{
				// networkAdapterName is the field recommended by the
				// marketplace API (sourceNetworkName is deprecated); both are
				// sent for backward compatibility, the name takes priority.
				NetworkAdapterName:   networkAdapter.Name,
				SourceNetworkName:    networkAdapter.NetworkName,
				DestinationNetworkId: osNetworkAdapter["network_id"].(string),
				IPAddress:            marketplaceConfiguredIPs[i],
			})
		}

		activityId, err := c.Marketplace().Item().DeployOpenIaasItem(ctx, &client.MarketplaceOpenIaasDeployementRequest{
			ID:                  d.Get("marketplace_item_id").(string),
			Name:                d.Get("name").(string),
			StorageRepositoryID: d.Get("storage_repository_id").(string),
			NetworkData:         networkData,
			CloudInit:           cloudInit,
		})
		if err != nil {
			return diag.Errorf("the virtual machine could not be created from marketplace item: %s", err)
		}
		activity, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		setIdFromActivityState(d, activity)
		if err != nil {
			return diag.Errorf("failed to create virtual machine from marketplace item, %s", err)
		}
	}

	disks, err := c.Compute().OpenIaaS().VirtualDisk().List(ctx, &client.OpenIaaSVirtualDiskFilter{
		VirtualMachineID: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to read os_disks, %s", err)
	}
	if disks == nil {
		return diag.Errorf("could not list disks of virtual machine, %s", err)
	}

	// #488: with cloud_init provisioned, the platform attached its config drive
	// (read-write VBD, live-verified) before the deploy activity completed; the
	// flatten below skips it so it is never captured as a managed os_disk.
	// Exactly one disk may match the platform discriminator — the preflight
	// rejected source images carrying the reserved name, so two or more matches
	// mean the platform contract is broken: fail closed, never guess.
	cloudInitProvisioned := cloudInit != nil
	if cloudInitProvisioned {
		if ambiguous := openIaasAmbiguousConfigDriveIDs(disks, d.Id()); len(ambiguous) > 1 {
			return diag.Errorf("found %d disks matching the platform cloud-init config drive discriminator (%s): cannot tell the platform drive apart from a same-named disk; refusing to shape os_disk from an ambiguous listing", len(ambiguous), strings.Join(ambiguous, ", "))
		}
	}
	osDisks := helpers.UpdateNestedMapItems(d, helpers.FlattenOpenIaaSOSDisksData(disks, d.Id(), cloudInitProvisioned), "os_disk")
	if err := d.Set("os_disk", osDisks); err != nil {
		return diag.FromErr(err)
	}

	networkAdapters, err := c.Compute().OpenIaaS().NetworkAdapter().List(ctx, &client.OpenIaaSNetworkAdapterFilter{
		VirtualMachineID: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to read os_network_adapters, %s", err)
	}
	if networkAdapters == nil {
		return diag.Errorf("could not list network adapters of virtual machine, %s", err)
	}

	// UpdateNestedMapItems sizes the state it writes from the LIVE adapters, so a
	// configured block beyond that count never reaches the state and no API call is
	// ever made for it. Silently discarding a deliberately chosen static IP is not
	// acceptable: surface it instead.
	if diags := rejectInlineAdapterIPWithoutLiveAdapter(osAdapterIPConfigured(d.GetRawConfig()), len(networkAdapters), d.Id()); diags != nil {
		return diags
	}

	osNetworkAdapters = helpers.UpdateNestedMapItems(d, helpers.FlattenOpenIaaSOSNetworkAdaptersData(networkAdapters), "os_network_adapter")
	if err := d.Set("os_network_adapter", osNetworkAdapters); err != nil {
		return diag.FromErr(err)
	}

	// Assign the requested SLA policies. Skipped entirely when none are
	// requested: a freshly created VM has nothing to assign or clear, and an
	// empty-list assign creates a backup "assign job" activity that the
	// platform can leave stuck in "Waiting" indefinitely, hanging the Create
	// until timeout (live-confirmed on the recette tenant, #306). The VM id is
	// already committed via setIdFromActivityState above, before this step.
	slaPolicies := []string{}
	for _, policy := range d.Get("backup_sla_policies").(*schema.Set).List() {
		slaPolicies = append(slaPolicies, policy.(string))
	}
	if err := assignBackupSLAPoliciesIfAny(ctx, c, d.Id(), slaPolicies); err != nil {
		return diag.Errorf("failed to assign policies to virtual machine, %s", err)
	}

	return openIaasVirtualMachineUpdate(ctx, d, meta)
}

// assignBackupSLAPoliciesIfAny assigns the given backup SLA policies to the
// virtual machine and waits for the assign activity to complete. It is a NO-OP
// when policies is empty: assigning an empty list to a freshly created VM has
// no effect, and the platform can leave such an activity stuck in "Waiting",
// which previously hung the Create until timeout — and, if hard-cancelled,
// could leave a VM created platform-side but absent from the Terraform state
// (#306). Callers must commit the VM id before invoking it.
func assignBackupSLAPoliciesIfAny(ctx context.Context, c *client.Client, virtualMachineID string, policies []string) error {
	if len(policies) == 0 {
		return nil
	}
	activityId, err := c.Backup().OpenIaaS().Policy().Assign(ctx, &client.BackupOpenIaasAssignPolicyRequest{
		VirtualMachineId: virtualMachineID,
		PolicyIds:        policies,
	})
	if err != nil {
		return err
	}
	_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
	return err
}

func openIaasVirtualMachineRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)
	var diags diag.Diagnostics

	// Get the virtual machine by its ID
	vm, err := c.Compute().OpenIaaS().VirtualMachine().Read(ctx, d.Id())
	if err != nil {
		return diag.Errorf("the virtual machine could not be read: %s", err)
	}
	if vm == nil {
		// Since #384 a per-id 403 surfaces as an access-denied error and only a
		// definitive 404 maps to nil; the VM deletion is still confirmed by the
		// strict tenant listing (complete 200 required) before the absence
		// is accepted (#275 doctrine, FF-5).
		vms, err := c.Compute().OpenIaaS().VirtualMachine().ListStrict(ctx, &client.OpenIaaSVirtualMachineFilter{})
		if err != nil {
			return diag.Errorf("virtual machine %s could not be read and its deletion could not be confirmed: %s", d.Id(), err)
		}
		for _, listed := range vms {
			if listed != nil && listed.ID == d.Id() {
				return diag.Errorf("virtual machine %s could not be read but is still listed: refusing to drop it from the state (possible access restriction)", d.Id())
			}
		}
		// Deletion confirmed by independent strict reads.
		d.SetId("")
		return nil
	}

	// Normalize the power state to be consistent with the input
	switch vm.PowerState {
	case "Running":
		vm.PowerState = "on"
	case "Halted":
		vm.PowerState = "off"
	case "Paused":
		vm.PowerState = "off"
	default:
		return diag.Errorf("unknown power state %q", vm.PowerState)
	}

	// Map the data using the helper function
	vmData := helpers.FlattenOpenIaaSVirtualMachine(vm)

	// Lazy, single fetch of the VM-scoped device lists: a nil per-id
	// answer is only treated as a deletion after a second independent
	// evidence. Since #384 a per-id 403 surfaces as an access-denied error
	// (so a nil answer now means a definitive 404, not a masked 403), but the
	// second-evidence guard is retained — a permission hiccup must never
	// silently shrink the state (#273).
	var listedDiskIDs map[string]bool
	confirmDiskGone := func(id string) (bool, error) {
		if listedDiskIDs == nil {
			// ListStrict: an access-denied listing must fail closed, not
			// masquerade as an empty list (the regular List maps a 404 to an
			// empty result, and pre-#384 also masked a 403 the same way).
			diskList, err := c.Compute().OpenIaaS().VirtualDisk().ListStrict(ctx, &client.OpenIaaSVirtualDiskFilter{
				VirtualMachineID: d.Id(),
			})
			if err != nil {
				return false, err
			}
			listedDiskIDs = map[string]bool{}
			for _, disk := range diskList {
				listedDiskIDs[disk.ID] = true
			}
		}
		return deviceConfirmedGone(listedDiskIDs, id), nil
	}

	// Get the OS disks
	cloudInitProvisioned := openIaasCloudInitProvisioned(d)
	osDisks := []interface{}{}
	for _, osDisk := range d.Get("os_disk").([]interface{}) {
		if osDisk == nil {
			continue
		}
		osDiskId := osDisk.(map[string]interface{})["id"].(string)
		if osDiskId == "" {
			continue
		}
		// The state entry's own name is provenance evidence for the
		// guidance-only classification (#488): it distinguishes an entry
		// CAPTURED as the config drive from a managed disk renamed to the
		// reserved name out-of-band.
		stateName, _ := osDisk.(map[string]interface{})["name"].(string)
		disk, err := c.Compute().OpenIaaS().VirtualDisk().Read(ctx, osDiskId)
		if err != nil {
			return diag.Errorf("failed to read os disk: %s", err)
		}
		switch classifyOSDiskOnRead(disk, stateName, d.Id(), cloudInitProvisioned) {
		case osDiskReadKeep:
			osDisks = append(osDisks, helpers.FlattenOpenIaaSOSDiskData(disk, d.Id()))
		case osDiskReadKeepWarnConfigDrive:
			// KEPT like osDiskReadKeep — never auto-drop on this weaker
			// evidence (#488) — plus a warning that walks the user through
			// the state-only purge.
			osDisks = append(osDisks, helpers.FlattenOpenIaaSOSDiskData(disk, d.Id()))
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Captured cloud-init config drive present in os_disk",
				Detail: fmt.Sprintf("The disk %s (%q) matches the cloud-init config drive the platform attaches at deploy time; it was captured into the Terraform state as an os_disk by an earlier provider version. If you did not create this disk yourself, apply the plan that removes this os_disk block: the apply only cleans the Terraform state — the provider will not detach, rename, resize or otherwise modify the disk on the platform.",
					osDiskId, disk.Name),
			})
		case osDiskReadDropGone:
			gone, err := confirmDiskGone(osDiskId)
			if err != nil {
				return diag.Errorf("failed to confirm the deletion of os disk %s: %s", osDiskId, err)
			}
			if !gone {
				return diag.Errorf("os disk %s could not be read but is still attached to virtual machine %s: refusing to drop it from the state (possible access restriction)", osDiskId, d.Id())
			}
			// Deletion confirmed by two independent reads: reflect reality
			// in the state instead of crashing on the stale entry (#234
			// class).
		case osDiskReadDropPlatformManaged:
			// Legacy state pollution (#255): pre-1.8.0 creations could
			// capture the cloud-init config drive as a managed os_disk,
			// leaving a permanent removal drift. The strict live evidence
			// (exact XO name AND read-only VBD on this VM) allows the
			// cleanup; ambiguous disks stay in the state and require the
			// documented manual remediation. No platform-side change is
			// ever made: this is a state-shape correction only.
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Platform-managed cloud-init config drive removed from os_disk",
				Detail: fmt.Sprintf("The disk %s (%q) is the XO cloud-init config drive, attached read-only by the platform at deploy time. It was captured in the Terraform state by a pre-1.8.0 creation and is now dropped from os_disk to stop the permanent removal drift. No platform-side change was made.",
					osDiskId, disk.Name),
			})
		}
	}
	vmData["os_disk"] = osDisks

	// Get the OS network adapters
	var listedAdapterIDs map[string]bool
	osNetworkAdapters := []interface{}{}
	for _, osNetworkAdapter := range d.Get("os_network_adapter").([]interface{}) {
		if osNetworkAdapter == nil {
			continue
		}
		osNetworkAdapterId := osNetworkAdapter.(map[string]interface{})["id"].(string)
		if osNetworkAdapterId == "" {
			continue
		}
		networkAdapter, err := c.Compute().OpenIaaS().NetworkAdapter().Read(ctx, osNetworkAdapterId)
		if err != nil {
			return diag.Errorf("failed to read os network adapter: %s", err)
		}
		if networkAdapter == nil {
			if listedAdapterIDs == nil {
				// ListStrict: an access-denied listing must fail closed,
				// not masquerade as an empty list.
				adapterList, err := c.Compute().OpenIaaS().NetworkAdapter().ListStrict(ctx, &client.OpenIaaSNetworkAdapterFilter{
					VirtualMachineID: d.Id(),
				})
				if err != nil {
					return diag.Errorf("failed to confirm the deletion of os network adapter %s: %s", osNetworkAdapterId, err)
				}
				listedAdapterIDs = map[string]bool{}
				for _, adapter := range adapterList {
					listedAdapterIDs[adapter.ID] = true
				}
			}
			if !deviceConfirmedGone(listedAdapterIDs, osNetworkAdapterId) {
				return diag.Errorf("os network adapter %s could not be read but is still attached to virtual machine %s: refusing to drop it from the state (possible access restriction)", osNetworkAdapterId, d.Id())
			}
			// Deletion confirmed by two independent reads: reflect reality
			// instead of crashing on the stale entry (#234 class).
			continue
		}
		// ip_address is write-only (the platform never echoes the registered VPC
		// static IP on the adapter object), so the flatten cannot re-derive it.
		// Carry the previous state value across, or every refresh blanks the
		// attribute and leaves a permanent diff.
		osNetworkAdapters = append(osNetworkAdapters,
			preserveInlineAdapterIP(osNetworkAdapter, helpers.FlattenOpenIaaSOSNetworkAdapterData(networkAdapter)))
	}
	vmData["os_network_adapter"] = osNetworkAdapters

	tags, err := c.Tag().Resource().Read(ctx, d.Id())
	if err != nil {
		return diag.Errorf("failed to get tags: %s", err)
	}

	tagsMap := make(map[string]interface{})
	for _, tag := range tags {
		tagsMap[tag.Key] = tag.Value
	}
	d.Set("tags", tagsMap)

	// Get the SLA policies
	slaPolicies, err := c.Backup().OpenIaaS().Policy().List(ctx, &client.BackupOpenIaasPolicyFilter{
		VirtualMachineId: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to get sla policies: %s", err)
	}

	slaPoliciesIds := []string{}
	for _, slaPolicy := range slaPolicies {
		slaPoliciesIds = append(slaPoliciesIds, slaPolicy.ID)
	}

	// Get the replication information
	replicationPolicyId := ""
	replicationPolicy, err := c.Compute().OpenIaaS().Replication().Policy().VirtualMachine().Read(ctx, d.Id())
	if err != nil {
		return diag.Errorf("failed to get replication policy for virtual machine: %s", err)
	}
	if replicationPolicy != nil {
		replicationPolicyId = replicationPolicy.ID
	}

	vmData["backup_sla_policies"] = slaPoliciesIds
	vmData["replication_policy_id"] = replicationPolicyId

	// Set the data in the state
	for k, v := range vmData {
		if err := d.Set(k, v); err != nil {
			return diag.FromErr(err)
		}
	}

	return diags
}

func openIaasVirtualMachineUpdate(ctx context.Context, d *schema.ResourceData, meta any) (diags diag.Diagnostics) {
	c := getClient(meta)

	// Structural state-safety guarantee: ANY error from this function rolls the
	// unapplied inline VPC static IPs back, so no error return can record an address
	// that was never applied. See rollbackInlineAdapterIPsOnAnyError.
	defer rollbackInlineAdapterIPsOnAnyError(d, &diags)

	// Capture the host-placement intent once, before any mutation or read
	// (#355): GetChange/GetRawConfig reflect the plan, not the live mutations
	// performed below. Fail fast if an explicit host_id change would leave the
	// VM powered off.
	placementInputs := openIaaSHostPlacementInputs(d)
	// Wrapped like the inline-IP preflight below: this refusal also precedes every
	// mutation, so none of the planned values must reach the state. It matters
	// beyond tidiness — an apply that trips this check while ALSO setting a
	// write-only os_network_adapter.ip_address would otherwise record that address
	// permanently, since a refresh cannot correct a value the platform never echoes.
	if diags := hostPlacementPreflightError(placementInputs); diags != nil {
		return refuseBeforeAnyMutation(d, diags)
	}

	// The two ip_address preconditions the CREATE path enforces must hold on UPDATE
	// too, or they are trivially bypassed: adding ip_address to an adapter that
	// already sits on a non-VPC network would otherwise apply cleanly, push nothing
	// (a non-VPC adapter is never marked pending), and then have the read preserve
	// the planned value — recording dead configuration as if it had taken effect.
	//
	// This runs HERE, before ANY mutation, and not next to the adapter reconciliation
	// further down: an apply that changes `name` as well would otherwise patch the
	// name first and only then refuse, leaving the platform partially mutated by a
	// configuration the provider was always going to reject.
	//
	// Skipped while the resource is new, because Create validated the very same
	// blocks before its POST and tail-calls this function.
	if diags := validateInlineAdapterIPPreconditions(ctx, d, openIaasNetworkVPCBacked(c), openIaasInlineIPConflict(c)); diags != nil {
		return diags
	}

	// Associate a replication policy if provided
	if d.HasChange("replication_policy_id") {
		oldPolicyId, newPolicyId := d.GetChange("replication_policy_id")

		// Dissociate old policy if it exists
		if oldPolicyId.(string) != "" {
			activityId, err := c.Compute().OpenIaaS().Replication().Policy().VirtualMachine().Dissociate(ctx, d.Id())
			if err != nil {
				return diag.Errorf("failed to dissociate replication policy from virtual machine: %s", err)
			}
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to dissociate replication policy from virtual machine: %s", err)
			}
		}

		// Associate new policy if provided
		if newPolicyId.(string) != "" {
			activityId, err := c.Compute().OpenIaaS().Replication().Policy().VirtualMachine().Associate(ctx, d.Id(), &client.AssociateReplicationPolicyToVirtualMachineRequest{
				ConfigurationID: newPolicyId.(string),
			})
			if err != nil {
				return diag.Errorf("failed to associate replication policy to virtual machine: %s", err)
			}
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to associate replication policy to virtual machine: %s", err)
			}
		}
	}

	// PATCH only the properties that actually diverge from the live API
	// state (#267): during the create→update chaining every HasChange is
	// true while the deploy already applied the configuration, and values
	// merged through Computed are not write intent (#246 class).
	vm, err := c.Compute().OpenIaaS().VirtualMachine().Read(ctx, d.Id())
	if err != nil {
		return diag.Errorf("failed to read virtual machine state: %s", err)
	}
	if vm == nil {
		return diag.Errorf("failed to find virtual machine: %s", d.Id())
	}

	desiredProps := openIaasVMDesiredPropertiesFromResourceData(d)
	patch, changed, needsReboot := buildOpenIaasVMPropertiesPatch(vm, desiredProps)
	// #396: re-assert a sizing field the user explicitly changed even if the live API
	// already reports the desired value (a prior apply may have been acknowledged
	// without materialising). openIaasVMForcedFields returns nothing on create, so this
	// never reintroduces the #267 redundant PATCH + reboot on the create->update chain.
	changed, needsReboot = forceOpenIaasSizingReassert(patch, desiredProps, openIaasVMForcedFields(d), changed, needsReboot)
	wasRunning := false

	if changed {
		// The cpu/memory/cores divergences require a power cycle first
		if needsReboot && vm.PowerState == "Running" {
			wasRunning = true

			if d.Get("allow_vm_restart").(bool) {
				// Power off the VM
				activityId, err := c.Compute().OpenIaaS().VirtualMachine().Power(ctx, d.Id(), &client.UpdateOpenIaasVirtualMachinePowerRequest{
					PowerState: "off",
					Force:      !vm.PVDrivers.Detected,
				})
				if err == nil {
					_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
				}
				if err != nil {
					// The power-off outcome is uncertain: try to restore
					// (the helper reads the live state first).
					if restoreErr := powerOnBestEffort(ctx, c, d.Id(), vm.Host.ID); restoreErr != nil {
						return diag.Errorf("failed to power off virtual machine: %s (WARNING: its power state could not be restored: %s)", err, restoreErr)
					}
					return diag.Errorf("failed to power off virtual machine: %s (the virtual machine is running)", err)
				}
			} else {
				return diag.Errorf("The virtual machine %s (%s) needs to be powered off to apply changes to cpu, memory or num_cores_per_socket. Please set allow_vm_restart to true to allow the provider to power off and on the VM if necessary.", vm.Name, d.Id())
			}
		}

		// Update the VM properties
		activityId, err := c.Compute().OpenIaaS().VirtualMachine().Update(ctx, d.Id(), patch)
		if err == nil {
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		}
		if err != nil {
			// The power-off was provider-initiated: never leave the VM
			// halted because the PATCH failed (FF-2).
			if wasRunning {
				if restoreErr := powerOnBestEffort(ctx, c, d.Id(), vm.Host.ID); restoreErr != nil {
					return diag.Errorf("failed to update virtual machine: %s (WARNING: the virtual machine was powered off for this update and could not be powered back on: %s)", err, restoreErr)
				}
				return diag.Errorf("failed to update virtual machine: %s (the virtual machine was powered back on)", err)
			}
			return diag.Errorf("failed to update virtual machine: %s", err)
		}
	}

	// If VM was running before and we powered it off, power it back on
	if needsReboot && wasRunning {
		activityId, err := c.Compute().OpenIaaS().VirtualMachine().Power(ctx, d.Id(), &client.UpdateOpenIaasVirtualMachinePowerRequest{
			PowerState: "on",
			Force:      false,
		})
		if err != nil {
			return diag.Errorf("failed to power on virtual machine: %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to power on virtual machine: %s", err)
		}

		// Wait for PV drivers to be available
		timeout := time.Duration(d.Get("wait_for_drivers_timeout").(int)) * time.Second
		if timeout > 0 {
			_, err = c.Compute().OpenIaaS().VirtualMachine().WaitForDrivers(ctx, d.Id(), timeout, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to get PV drivers on virtual machine after power on, %s", err)
			}
		}
	}

	// #396 read-back: a "completed" update activity is not proof the change
	// materialised — a lagging or silently-failed XCP-ng apply can leave the VM on
	// the old sizing. Re-read the live VM and fail closed when a patched
	// cpu/memory/num_cores_per_socket value did not take effect, instead of trusting
	// the platform's acknowledgement and drifting silently. (Limit: a platform that
	// reports the desired value while the guest still runs the old one is not
	// detectable here.)
	if needsReboot {
		fresh, err := c.Compute().OpenIaaS().VirtualMachine().Read(ctx, d.Id())
		if err != nil {
			return diag.Errorf("failed to read virtual machine to confirm the update materialised: %s", err)
		}
		if fresh == nil {
			return diag.Errorf("the virtual machine %s could not be read back after an acknowledged update; cannot confirm the sizing change materialised", d.Id())
		}
		if mismatches := openIaasPatchNotMaterialised(patch, fresh); len(mismatches) > 0 {
			return diag.Errorf("the platform acknowledged the update but the virtual machine still reports %s; the change did not materialise — re-run `terraform apply`", strings.Join(mismatches, ", "))
		}
	}

	if d.HasChange("mount_iso") {
		old, new := d.GetChange("mount_iso")

		if old != "" {
			activityId, err := c.Compute().OpenIaaS().VirtualMachine().UnmountISO(ctx, d.Id())
			if err != nil {
				return diag.Errorf("failed to unmount DVD drive: %s", err)
			}
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to unmount DVD drive, %s", err)
			}
		}

		if new != "" {
			virtualDiskId := d.Get("mount_iso").(string)
			activityId, err := c.Compute().OpenIaaS().VirtualMachine().MountISO(ctx, d.Id(), virtualDiskId)
			if err != nil {
				return diag.Errorf("failed to mount DVD drive: %s", err)
			}
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
			if err != nil {
				return diag.Errorf("failed to mount DVD drive, %s", err)
			}
		}
	}

	if d.HasChange("boot_order") {
		bootOrder := d.Get("boot_order").([]interface{})
		bootOrderStr := make([]string, len(bootOrder))
		for i, v := range bootOrder {
			bootOrderStr[i] = v.(string)
		}
		activityId, err := c.Compute().OpenIaaS().VirtualMachine().UpdateBootOrder(ctx, d.Id(), bootOrderStr)
		if err != nil {
			return diag.Errorf("failed to update boot order: %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to update boot order, %s", err)
		}
	}

	// Handle os_disk and os_network_adapter updates
	// We don't handle adding/removing disks/vifs here, only updating existing ones
	// New disks should be added via a separate resource
	disks := []map[string]interface{}{}
	networkAdapters := []map[string]interface{}{}

	if d.HasChange("os_disk") {
		for _, disk := range d.Get("os_disk").([]interface{}) {
			if disk == nil {
				continue
			}
			disks = append(disks, disk.(map[string]interface{}))
		}
	}

	if inlineAdaptersNeedCollection(d.HasChange("os_network_adapter"), osAdapterIPConfigured(d.GetRawConfig())) {
		for _, networkAdapter := range d.Get("os_network_adapter").([]interface{}) {
			if networkAdapter == nil {
				continue
			}
			networkAdapters = append(networkAdapters, networkAdapter.(map[string]interface{}))
		}
	}

	if diags := handleUpdateOSDevices(ctx, c, d, disks, networkAdapters, placementInputs.hostConfigured); diags != nil {
		return diags
	}

	// Host placement (#355): relocate a running VM whose host_id genuinely
	// changed BEFORE the power block, run the power block, then assert the VM
	// actually converged onto the requested host. powerBlock wraps the
	// pre-existing power_state handling so the whole flow is unit-testable.
	powerBlock := func() error {
		if !d.HasChange("power_state") {
			return nil
		}
		powerState := d.Get("power_state").(string)
		// Avoid trying to power off a halted (never-started) VM
		if powerState != "on" && d.IsNewResource() {
			return nil
		}
		// Resolve the power-on host (#356): only on power-on (HostId is ignored
		// on power-off), honoring a configured host_id and otherwise the LIVE
		// current host — never the possibly-stale Terraform state value.
		hostID := ""
		if powerState == "on" {
			resolved, err := resolveOpenIaaSPowerOnHostID(placementInputs.hostConfigured, d.Get("host_id").(string),
				func() (string, error) { return openIaaSLiveHostID(ctx, c, d.Id()) })
			if err != nil {
				return fmt.Errorf("failed to resolve the power-on host for virtual machine %s: %w", d.Id(), err)
			}
			hostID = resolved
		}
		activityId, err := c.Compute().OpenIaaS().VirtualMachine().Power(ctx, d.Id(), &client.UpdateOpenIaasVirtualMachinePowerRequest{
			HostId:                  hostID,
			PowerState:              powerState,
			Force:                   false,
			BypassMacAddressesCheck: false,
			BypassBlockedOperation:  false,
			ForceShutdownDelay:      0,
		})
		if err != nil {
			return fmt.Errorf("failed to power %s virtual machine: %s", powerState, err)
		}
		if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
			return fmt.Errorf("failed to power %s virtual machine, %s", powerState, err)
		}
		// Avoid trying to wait for the drivers on a halted virtual machine
		if powerState != "off" {
			// Wait for the PV drivers to be detected, otherwise operations like creating new network adapters will fail.
			timeout := time.Duration(d.Get("wait_for_drivers_timeout").(int)) * time.Second
			if timeout > 0 {
				if _, err := c.Compute().OpenIaaS().VirtualMachine().WaitForDrivers(ctx, d.Id(), timeout, getWaiterOptions(ctx)); err != nil {
					return fmt.Errorf("failed to get PV drivers on virtual machine, %s", err)
				}
			}
		}
		return nil
	}

	if err := applyOpenIaaSHostPlacement(ctx, d.Id(), placementInputs, newOpenIaaSHostPlacementFuncs(c, powerBlock)); err != nil {
		return diag.FromErr(err)
	}

	if diags := updateTags(ctx, c, d, d.Id(), "iaas_opensource_virtual_machine", "iaas_opensource"); diags != nil {
		return diags
	}

	return openIaasVirtualMachineRead(ctx, d, meta)
}

func openIaasVirtualMachineDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)

	activityId, err := c.Compute().OpenIaaS().VirtualMachine().Delete(ctx, d.Id())
	if err != nil {
		return diag.Errorf("failed to delete virtual machine: %s", err)
	}
	if _, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
		return diag.Errorf("failed to delete virtual machine, %s", err)
	}
	return nil
}

// osDiskPendingChanges describes the operations actually required to bring a
// disk in line with the desired configuration, based on the LIVE API state.
type osDiskPendingChanges struct {
	update   bool // size and/or name differ
	relocate bool // storage repository differs
}

// diskPendingChanges compares the desired os_disk block against the actual
// disk returned by the API. A nil actual disk conservatively requests both
// operations.
func diskPendingChanges(desired map[string]interface{}, actual *client.OpenIaaSVirtualDisk) osDiskPendingChanges {
	if actual == nil {
		return osDiskPendingChanges{update: true, relocate: true}
	}
	changes := osDiskPendingChanges{}
	if size, ok := desired["size"].(int); ok && size != actual.Size {
		changes.update = true
	}
	if name, ok := desired["name"].(string); ok && name != "" && name != actual.Name {
		changes.update = true
	}
	if srID, ok := desired["storage_repository_id"].(string); ok && srID != "" && srID != actual.StorageRepository.ID {
		changes.relocate = true
	}
	return changes
}

// osDiskReadAction is the decision of classifyOSDiskOnRead for one os_disk
// entry of the state during a refresh.
type osDiskReadAction int

const (
	// osDiskReadKeep: the disk exists and is user-managed — keep it.
	osDiskReadKeep osDiskReadAction = iota
	// osDiskReadKeepWarnConfigDrive: the entry is almost certainly the
	// platform cloud-init config drive captured by an earlier provider
	// version (state AND live carry the reserved name, the VBD of this VM
	// is read-write, and the resource provisions cloud-init) — but that
	// evidence is weaker than the read-only VBD, so the entry is KEPT and
	// a warning guides the user through the one-apply state purge (#488).
	// A state entry is never auto-dropped on this weaker evidence: a
	// pre-#488 state could equally hold a real source disk that carried
	// the reserved name.
	osDiskReadKeepWarnConfigDrive
	// osDiskReadDropGone: the disk no longer exists platform-side — drop
	// the stale entry instead of crashing on the nil API answer.
	osDiskReadDropGone
	// osDiskReadDropPlatformManaged: the disk is the XO cloud-init config
	// drive (strict live evidence: exact name AND read-only VBD on this
	// VM) captured by a pre-1.8.0 creation — drop it with a warning.
	osDiskReadDropPlatformManaged
)

// classifyOSDiskOnRead decides what the refresh does with an os_disk entry
// of the state, based on the live API answer plus, for the guidance-only
// outcome, the state entry's own name (provenance) and the resource's
// cloud-init intent. Ambiguity is conservative: a disk that merely shares
// the XO config drive name (writable, read-only on another VM, without a
// VBD on this VM, or renamed out-of-band so the STATE name differs) stays
// plainly managed. The only destructive outcome, osDiskReadDropPlatformManaged,
// still requires the strict #255 evidence (exact name AND read-only VBD).
func classifyOSDiskOnRead(disk *client.OpenIaaSVirtualDisk, stateName string, virtualMachineID string, cloudInitProvisioned bool) osDiskReadAction {
	if disk == nil {
		return osDiskReadDropGone
	}
	if helpers.IsPlatformManagedDisk(disk, virtualMachineID, false) {
		return osDiskReadDropPlatformManaged
	}
	if stateName == helpers.CloudConfigDriveName &&
		helpers.IsPlatformManagedDisk(disk, virtualMachineID, cloudInitProvisioned) {
		return osDiskReadKeepWarnConfigDrive
	}
	return osDiskReadKeep
}

// openIaasAmbiguousConfigDriveIDs lists the ids of the disks matching the
// full platform config-drive discriminator under a provisioned cloud-init.
// The Create fails closed when more than one matches (#488): the preflight
// already rejected source images carrying the reserved name, so a multiple
// match means the listing cannot be shaped safely.
func openIaasAmbiguousConfigDriveIDs(disks []*client.OpenIaaSVirtualDisk, virtualMachineID string) []string {
	ids := []string{}
	for _, disk := range disks {
		if helpers.IsPlatformManagedDisk(disk, virtualMachineID, true) {
			ids = append(ids, disk.ID)
		}
	}
	return ids
}

// powerOnBestEffort powers the VM back on after a failed operation that
// required a provider-initiated power-off: leaving the VM halted because
// the operation failed would turn a failed update into an outage (FF-2).
// It reads the live power state first, so it is safe to call when the
// power-off outcome is uncertain: an already-running VM is a success and
// no second power-on is sent.
func powerOnBestEffort(ctx context.Context, c *client.Client, vmID string, hostID string) error {
	vm, err := c.Compute().OpenIaaS().VirtualMachine().Read(ctx, vmID)
	if err != nil {
		return fmt.Errorf("could not read the power state: %s", err)
	}
	if vm == nil {
		return fmt.Errorf("virtual machine %s not found", vmID)
	}
	if vm.PowerState == "Running" {
		return nil
	}
	activityId, err := c.Compute().OpenIaaS().VirtualMachine().Power(ctx, vmID, &client.UpdateOpenIaasVirtualMachinePowerRequest{
		PowerState: "on",
		HostId:     hostID,
	})
	if err != nil {
		return err
	}
	_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
	return err
}

// deviceConfirmedGone reports whether a device id absent from the per-id
// read is also absent from the VM-scoped listing — the second independent
// evidence required before dropping a state entry (#273).
func deviceConfirmedGone(listedIDs map[string]bool, id string) bool {
	return !listedIDs[id]
}

// openIaasVMDesiredProperties carries the desired VM properties from the
// plan. The Optional+Computed attributes (SecureBoot, NumCoresPerSocket,
// BootFirmware) hold raw-config evidence: the merged plan value is not
// write intent, so nil means "not explicitly configured, never push" —
// even when the state-merged value diverges from the live one (a stale
// state must not overwrite a live setting, #246 class / FF-2). AutoPowerOn
// is a plain Optional boolean: its plan value is authoritative (absent
// means false by the Terraform contract) and it is always set.
type openIaasVMDesiredProperties struct {
	Name              string
	CPU               int
	Memory            int
	HighAvailability  string
	NumCoresPerSocket *int
	BootFirmware      *string
	SecureBoot        *bool
	AutoPowerOn       *bool
}

// openIaasVMDesiredPropertiesFromResourceData extracts the desired VM
// properties and the raw-config evidence for the Optional+Computed
// attributes.
func openIaasVMDesiredPropertiesFromResourceData(d *schema.ResourceData) openIaasVMDesiredProperties {
	desired := openIaasVMDesiredProperties{
		Name:             d.Get("name").(string),
		CPU:              d.Get("cpu").(int),
		Memory:           d.Get("memory").(int),
		HighAvailability: d.Get("high_availability").(string),
	}
	autoPowerOn := d.Get("auto_power_on").(bool)
	desired.AutoPowerOn = &autoPowerOn
	if raw := d.GetRawConfig(); !raw.IsNull() && raw.IsKnown() {
		if v := raw.GetAttr("secure_boot"); !v.IsNull() && v.IsKnown() {
			secureBoot := v.True()
			desired.SecureBoot = &secureBoot
		}
		if v := raw.GetAttr("num_cores_per_socket"); !v.IsNull() && v.IsKnown() {
			// Raw config establishes intent. Only the plan reflects
			// lifecycle.ignore_changes during apply.
			cores := d.Get("num_cores_per_socket").(int)
			desired.NumCoresPerSocket = &cores
		}
		if v := raw.GetAttr("boot_firmware"); !v.IsNull() && v.IsKnown() {
			firmware := v.AsString()
			desired.BootFirmware = &firmware
		}
	}
	return desired
}

// buildOpenIaasVMPropertiesPatch compares the desired properties against
// the live API state and returns the PATCH limited to the real
// divergences. changed reports whether the PATCH carries anything;
// needsReboot reports whether one of the included fields (cpu, memory,
// num_cores_per_socket) requires a power cycle. Zero/empty desired values
// never overwrite live values: a value merged through Computed is not
// write intent (#246 class, #267).
func buildOpenIaasVMPropertiesPatch(live *client.OpenIaaSVirtualMachine, desired openIaasVMDesiredProperties) (*client.UpdateOpenIaasVirtualMachineRequest, bool, bool) {
	req := &client.UpdateOpenIaasVirtualMachineRequest{}
	changed := false
	needsReboot := false

	if desired.Name != "" && desired.Name != live.Name {
		req.Name = desired.Name
		changed = true
	}
	if desired.CPU != 0 && desired.CPU != live.CPU {
		req.CPU = desired.CPU
		changed = true
		needsReboot = true
	}
	if desired.NumCoresPerSocket != nil && *desired.NumCoresPerSocket != 0 && *desired.NumCoresPerSocket != live.NumCoresPerSocket {
		req.NumCoresPerSocket = *desired.NumCoresPerSocket
		changed = true
		needsReboot = true
	}
	if desired.Memory != 0 && desired.Memory != live.Memory {
		req.Memory = desired.Memory
		changed = true
		needsReboot = true
	}
	if desired.BootFirmware != nil && *desired.BootFirmware != "" && *desired.BootFirmware != live.BootFirmware {
		req.BootFirmware = *desired.BootFirmware
		changed = true
	}
	if desired.HighAvailability != "" && desired.HighAvailability != live.HighAvailability {
		req.HighAvailability = desired.HighAvailability
		changed = true
	}
	if desired.SecureBoot != nil && *desired.SecureBoot != live.SecureBoot {
		req.SecureBoot = desired.SecureBoot
		changed = true
	}
	if desired.AutoPowerOn != nil && *desired.AutoPowerOn != live.AutoPowerOn {
		req.AutoPowerOn = desired.AutoPowerOn
		changed = true
	}

	return req, changed, needsReboot
}

// openIaasVMChangedFields reports which #267-governed sizing attributes the user
// explicitly changed in the configuration, used to force a re-PATCH even when the
// live API value already equals the desired one (#396: a prior apply may have been
// acknowledged by the platform without materialising). It is computed only for
// genuine updates (never on create), so re-asserting a value never reintroduces
// the redundant PATCH + reboot that #267 removed.
type openIaasVMChangedFields struct {
	CPU, Memory, NumCoresPerSocket bool
}

// vmChangeReader is the subset of *schema.ResourceData that openIaasVMForcedFields
// needs. It is an interface so the create gate and the attribute-key mapping can be
// unit-tested with a fake, without driving a live update diff.
type vmChangeReader interface {
	IsNewResource() bool
	HasChange(key string) bool
}

// openIaasVMForcedFields reports which #267-governed sizing attributes the user
// explicitly changed (#396). It returns the zero value on create, so re-asserting
// a value never fires on the create->update chain (which would reintroduce the
// redundant PATCH + reboot #267 removed).
func openIaasVMForcedFields(d vmChangeReader) openIaasVMChangedFields {
	if d.IsNewResource() {
		return openIaasVMChangedFields{}
	}
	return openIaasVMChangedFields{
		CPU:               d.HasChange("cpu"),
		Memory:            d.HasChange("memory"),
		NumCoresPerSocket: d.HasChange("num_cores_per_socket"),
	}
}

// forceOpenIaasSizingReassert re-asserts a sizing field into the patch when the
// user explicitly changed it (forced) but buildOpenIaasVMPropertiesPatch skipped
// it because the live API value already equalled the desired one. It only adds a
// field the build left out (req.X == 0), so when the live genuinely differs (build
// already set it) nothing changes here. Returns the updated (changed, needsReboot).
//
// Limit (#396): this only helps when Terraform still holds an older value than the
// pre-update API GET; it cannot detect a platform that reports the desired value
// while the running guest keeps the old one and the config has already converged.
func forceOpenIaasSizingReassert(req *client.UpdateOpenIaasVirtualMachineRequest, desired openIaasVMDesiredProperties, forced openIaasVMChangedFields, changed, needsReboot bool) (bool, bool) {
	if forced.Memory && desired.Memory != 0 && req.Memory == 0 {
		req.Memory = desired.Memory
		changed = true
		needsReboot = true
	}
	if forced.CPU && desired.CPU != 0 && req.CPU == 0 {
		req.CPU = desired.CPU
		changed = true
		needsReboot = true
	}
	if forced.NumCoresPerSocket && desired.NumCoresPerSocket != nil && *desired.NumCoresPerSocket != 0 && req.NumCoresPerSocket == 0 {
		req.NumCoresPerSocket = *desired.NumCoresPerSocket
		changed = true
		needsReboot = true
	}
	return changed, needsReboot
}

// openIaasPatchNotMaterialised returns descriptions of the patched sizing fields
// (cpu / memory / num_cores_per_socket) whose value did not take effect on the
// live VM after the update activity completed (#396 read-back). Only fields the
// patch actually carried (non-zero) are checked.
func openIaasPatchNotMaterialised(req *client.UpdateOpenIaasVirtualMachineRequest, live *client.OpenIaaSVirtualMachine) []string {
	var m []string
	if req.Memory != 0 && live.Memory != req.Memory {
		m = append(m, fmt.Sprintf("memory=%d (requested %d)", live.Memory, req.Memory))
	}
	if req.CPU != 0 && live.CPU != req.CPU {
		m = append(m, fmt.Sprintf("cpu=%d (requested %d)", live.CPU, req.CPU))
	}
	if req.NumCoresPerSocket != 0 && live.NumCoresPerSocket != req.NumCoresPerSocket {
		m = append(m, fmt.Sprintf("num_cores_per_socket=%d (requested %d)", live.NumCoresPerSocket, req.NumCoresPerSocket))
	}
	return m
}

// adapterNeedsUpdate compares the desired os_network_adapter block against
// the actual adapter returned by the API. An empty desired value never
// triggers an update (an unset MAC must not be pushed). tx_checksumming is
// Optional+Computed and the post-create state merge does not retain
// explicit false booleans, so the desired map cannot be trusted for it:
// the divergence is evaluated against the explicitly configured raw value
// (txWant, nil when the block does not configure it).
func adapterNeedsUpdate(desired map[string]interface{}, actual *client.OpenIaaSNetworkAdapter, txWant *bool) bool {
	if actual == nil {
		return true
	}
	if networkID, ok := desired["network_id"].(string); ok && networkID != "" && networkID != actual.Network.ID {
		return true
	}
	if mac, ok := desired["mac_address"].(string); ok && mac != "" && !strings.EqualFold(mac, actual.MacAddress) {
		return true
	}
	if txWant != nil && *txWant != actual.TxChecksumming {
		return true
	}
	return false
}

// osAdapterTxConfigured returns, keyed by adapter id, the tx_checksumming
// value explicitly set by the os_network_adapter block at the same index in
// the raw user configuration (raw is d.GetRawConfig()); absent ids mean the
// block does not configure it. The raw value is authoritative: the merged
// desired map seeds tx_checksumming from the live adapter (Computed) and
// the state merge swallows explicit false values, which would either push
// an unrequested VIF PATCH (#246) or skip a requested one on first apply.
// The raw config list is aligned by index with the unfiltered
// d.Get("os_network_adapter") list. An unknown raw value cannot occur
// during apply and has no concrete value to push: it stays unconfigured
// (fail-safe, no PATCH).
func osAdapterTxConfigured(raw cty.Value, adapters []interface{}) map[string]*bool {
	configured := map[string]*bool{}
	if raw.IsNull() || !raw.IsKnown() {
		return configured
	}
	rawAdapters := raw.GetAttr("os_network_adapter")
	if rawAdapters.IsNull() || !rawAdapters.IsKnown() {
		return configured
	}
	rawList := rawAdapters.AsValueSlice()
	for i, adapter := range adapters {
		if i >= len(rawList) {
			break
		}
		desired, ok := adapter.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := desired["id"].(string)
		if id == "" {
			continue
		}
		if v := rawList[i].GetAttr("tx_checksumming"); !v.IsNull() && v.IsKnown() {
			tx := v.True()
			configured[id] = &tx
		}
	}
	return configured
}

func handleUpdateOSDevices(ctx context.Context, c *client.Client, d *schema.ResourceData, disks []map[string]interface{}, networkAdapters []map[string]interface{}, hostConfigured bool) diag.Diagnostics {
	// Nothing to reconcile: do not make an unrelated update (tags, power
	// state, boot order…) depend on the disk/adapter listing endpoints.
	if len(disks) == 0 && len(networkAdapters) == 0 {
		return nil
	}

	needsReboot := false

	// Read the current state of the VM to check its state and disk connections
	vm, err := c.Compute().OpenIaaS().VirtualMachine().Read(ctx, d.Id())
	if err != nil {
		return diag.Errorf("failed to read virtual machine: %s", err)
	} else if vm == nil {
		return diag.Errorf("failed to find virtual machine: %s", d.Id())
	}

	// Compare the desired configuration against the LIVE API state instead of
	// relying on d.HasChange alone: during the create→update chaining every
	// HasChange is true, while the marketplace deploy has already applied the
	// network mapping (networkData). Pushing unconditional VIF updates turned
	// a platform-side incident on that single operation into a full
	// provisioning failure for otherwise healthy VMs (issue #246).
	actualDisks := map[string]*client.OpenIaaSVirtualDisk{}
	diskList, err := c.Compute().OpenIaaS().VirtualDisk().List(ctx, &client.OpenIaaSVirtualDiskFilter{
		VirtualMachineID: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to list virtual disks: %s", err)
	}
	for _, disk := range diskList {
		actualDisks[disk.ID] = disk
	}
	actualAdapters := map[string]*client.OpenIaaSNetworkAdapter{}
	adapterList, err := c.Compute().OpenIaaS().NetworkAdapter().List(ctx, &client.OpenIaaSNetworkAdapterFilter{
		VirtualMachineID: d.Id(),
	})
	if err != nil {
		return diag.Errorf("failed to list network adapters: %s", err)
	}
	for _, adapter := range adapterList {
		actualAdapters[adapter.ID] = adapter
	}

	// Indexes the raw configuration before the nil-filtered adapter slice is
	// walked: the raw config list is aligned with the unfiltered d.Get list.
	txConfigured := osAdapterTxConfigured(d.GetRawConfig(), d.Get("os_network_adapter").([]interface{}))
	// ip_address is read from the raw config too, for the same reason as
	// tx_checksumming: the merged map cannot be trusted for a value the state
	// merge can reintroduce. The raw list is index-aligned with the unfiltered
	// d.Get list, so the index is remapped to the adapter id the loops key on.
	ipConfigured := map[string]string{}
	for index, ip := range osAdapterIPConfigured(d.GetRawConfig()) {
		adapters := d.Get("os_network_adapter").([]interface{})
		if index >= len(adapters) {
			continue
		}
		block, ok := adapters[index].(map[string]interface{})
		if !ok {
			continue
		}
		if id, _ := block["id"].(string); id != "" {
			ipConfigured[id] = ip
		}
	}

	pendingDisks := map[string]osDiskPendingChanges{}
	for _, disk := range disks {
		id, ok := disk["id"].(string)
		if !ok || id == "" {
			return diag.Errorf("os_disk without id in the state of virtual machine %s: cannot reconcile (partial or corrupted state)", d.Id())
		}
		actual, found := actualDisks[id]
		if !found {
			// Never act (let alone power off the VM) on a device the API
			// does not know about: surface the divergence instead.
			return diag.Errorf("os_disk %s is in the Terraform state but not returned by the API for virtual machine %s: refresh the state before updating", id, d.Id())
		}
		if changes := diskPendingChanges(disk, actual); changes.update || changes.relocate {
			pendingDisks[id] = changes
			if changes.update && vm.PowerState == "Running" {
				needsReboot = true
			}
		}
	}

	pendingAdapters := map[string]bool{}
	for _, networkAdapter := range networkAdapters {
		id, ok := networkAdapter["id"].(string)
		if !ok || id == "" {
			return diag.Errorf("os_network_adapter without id in the state of virtual machine %s: cannot reconcile (partial or corrupted state)", d.Id())
		}
		actual, found := actualAdapters[id]
		if !found {
			return diag.Errorf("os_network_adapter %s is in the Terraform state but not returned by the API for virtual machine %s: refresh the state before updating", id, d.Id())
		}
		if adapterNeedsUpdate(networkAdapter, actual, txConfigured[id]) || adapterIPNeedsReconciliation(ipConfigured[id], actual) {
			pendingAdapters[id] = true
			mac, _ := networkAdapter["mac_address"].(string)
			if mac != "" && !strings.EqualFold(mac, actual.MacAddress) && vm.PowerState == "Running" {
				needsReboot = true
			}
		}
	}

	if len(pendingDisks) == 0 && len(pendingAdapters) == 0 {
		return nil
	}

	// If a reboot is necessary, check that the user has allowed the provider to restart the VM
	if needsReboot && !d.Get("allow_vm_restart").(bool) {
		return diag.Errorf("The virtual machine %s (%s) needs to be powered off to apply changes to the os_disks/os_network_adapters. Please set allow_vm_restart to true to allow the provider to power off and on the VM if necessary.", vm.Name, d.Id())
	}

	poweredOff := false
	if needsReboot && d.Get("allow_vm_restart").(bool) {
		// Power off the VM
		activityId, err := c.Compute().OpenIaaS().VirtualMachine().Power(ctx, d.Id(), &client.UpdateOpenIaasVirtualMachinePowerRequest{
			PowerState: "off",
			Force:      !vm.PVDrivers.Detected, // If PV drivers are not detected, force shutdown to avoid communication issues with the VM, otherwise do a soft shutdown.
		})
		if err == nil {
			_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		}
		if err != nil {
			// The power-off outcome is uncertain: try to restore (the
			// helper reads the live state first).
			if restoreErr := powerOnBestEffort(ctx, c, d.Id(), vm.Host.ID); restoreErr != nil {
				return diag.Errorf("failed to power off virtual machine: %s (WARNING: its power state could not be restored: %s)", err, restoreErr)
			}
			return diag.Errorf("failed to power off virtual machine: %s (the virtual machine is running)", err)
		}
		poweredOff = true
	}

	// Apply the divergences; on any failure after a provider-initiated
	// power-off, power the VM back on before surfacing the error (FF-2).
	applyDiags := func() diag.Diagnostics {
		// Apply modifications to the disks that actually diverge from the API
		for _, disk := range disks {
			id, _ := disk["id"].(string)
			changes, pending := pendingDisks[id]
			if !pending {
				continue
			}
			if diags := osDiskUpdate(ctx, c, disk, changes); diags != nil {
				return diags
			}
		}
		return nil
	}()
	if applyDiags != nil {
		if poweredOff {
			if restoreErr := powerOnBestEffort(ctx, c, d.Id(), vm.Host.ID); restoreErr != nil {
				return append(applyDiags, diag.Diagnostic{
					Severity: diag.Error,
					Summary:  "Virtual machine left powered off",
					Detail:   fmt.Sprintf("The virtual machine %s was powered off for this update and could not be powered back on: %s", d.Id(), restoreErr),
				})
			}
			return append(applyDiags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Virtual machine powered back on after a failed update",
			})
		}
		return applyDiags
	}

	// Apply modifications to the network adapters that actually diverge
	adapterDiags := func() diag.Diagnostics {
		for _, networkAdapter := range networkAdapters {
			id, _ := networkAdapter["id"].(string)
			if !pendingAdapters[id] {
				continue
			}
			if diags := osNetworkAdapterUpdate(ctx, c, networkAdapter, actualAdapters[id], txConfigured[id], ipConfigured[id]); diags != nil {
				return diags
			}
		}
		return nil
	}()
	if adapterDiags != nil {
		if poweredOff {
			if restoreErr := powerOnBestEffort(ctx, c, d.Id(), vm.Host.ID); restoreErr != nil {
				return append(adapterDiags, diag.Diagnostic{
					Severity: diag.Error,
					Summary:  "Virtual machine left powered off",
					Detail:   fmt.Sprintf("The virtual machine %s was powered off for this update and could not be powered back on: %s", d.Id(), restoreErr),
				})
			}
			return append(adapterDiags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Virtual machine powered back on after a failed update",
			})
		}
		return adapterDiags
	}

	// Power on the VM if it was powered off for the update
	if needsReboot {
		// Preserve the host the VM was running on before this provider-initiated
		// reboot (#356): honor a configured host_id, otherwise use the live host
		// captured above (vm) — never the possibly-stale Terraform state value.
		hostID, err := resolveOpenIaaSPowerOnHostID(hostConfigured, d.Get("host_id").(string),
			func() (string, error) { return vm.Host.ID, nil })
		if err != nil {
			return diag.Errorf("failed to resolve the power-on host for virtual machine %s: %s", d.Id(), err)
		}
		activityId, err := c.Compute().OpenIaaS().VirtualMachine().Power(ctx, d.Id(), &client.UpdateOpenIaasVirtualMachinePowerRequest{
			PowerState: "on",
			HostId:     hostID,
		})
		if err != nil {
			return diag.Errorf("failed to power on virtual machine: %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to power on virtual machine: %s", err)
		}
	}

	return nil
}

func osDiskUpdate(ctx context.Context, c *client.Client, disk map[string]interface{}, changes osDiskPendingChanges) diag.Diagnostics {
	// Update the disk if necessary
	if changes.update {
		activityId, err := c.Compute().OpenIaaS().VirtualDisk().Update(ctx, disk["id"].(string), &client.OpenIaaSVirtualDiskUpdateRequest{
			Size: disk["size"].(int),
			Name: disk["name"].(string),
		})
		if err != nil {
			return diag.Errorf("failed to update virtual disk: %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to update virtual disk, %s", err)
		}
	}

	// Handle the disk relocation if necessary
	if changes.relocate {
		activityId, err := c.Compute().OpenIaaS().VirtualDisk().Relocate(ctx, disk["id"].(string), &client.OpenIaaSVirtualDiskRelocateRequest{
			StorageRepositoryID: disk["storage_repository_id"].(string),
		})
		if err != nil {
			return diag.Errorf("failed to relocate virtual disk: %s", err)
		}
		_, err = c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
		if err != nil {
			return diag.Errorf("failed to relocate virtual disk, %s", err)
		}
	}

	return nil
}

// buildOpenIaasVIFPatch returns the PATCH limited to the fields that
// actually diverge from the live adapter, or nil when the adapter is
// already converged: re-sending the current networkId/mac is rejected
// platform-side as a VPC Static IP self-conflict (#246). tx_checksumming
// is only sent when explicitly configured in the block, using the raw
// config value (the merged map swallows explicit false on first apply).
func buildOpenIaasVIFPatch(networkAdapter map[string]interface{}, actual *client.OpenIaaSNetworkAdapter, txWant *bool) *client.UpdateOpenIaasNetworkAdapterRequest {
	req := &client.UpdateOpenIaasNetworkAdapterRequest{}
	if networkID, _ := networkAdapter["network_id"].(string); networkID != "" && networkID != actual.Network.ID {
		req.NetworkID = networkID
	}
	if mac, _ := networkAdapter["mac_address"].(string); mac != "" && !strings.EqualFold(mac, actual.MacAddress) {
		req.MAC = mac
	}
	if txWant != nil && *txWant != actual.TxChecksumming {
		req.TxChecksumming = txWant
	}
	if req.NetworkID == "" && req.MAC == "" && req.TxChecksumming == nil {
		return nil
	}
	return req
}

// adapterIPNeedsReconciliation reports whether a configured VPC static IP may
// still have to be pushed on this adapter. It is a CHEAP, over-approximating
// trigger: the authoritative comparison needs the live address, which is only
// readable by MAC on the /vpc/v1 plane, and doing that read here would put a VPC
// call on every update of every adapter. Over-approximating is safe because the
// actual push still goes through vpcStaticIPToPush, which sends nothing when the
// address is already the configured one — so a false trigger costs one read, not
// a redundant PATCH (the #246 self-conflict).
//
// A non-VPC adapter is never a candidate: a static IP has no meaning there, and
// the create/update preflight already rejected that configuration.
func adapterIPNeedsReconciliation(ipWant string, actual *client.OpenIaaSNetworkAdapter) bool {
	return ipWant != "" && actual != nil && actual.VPC != nil
}

// openIaasVPCRelocationPatch is the PURE decision of the VPC static-IP
// reconciliation: the payload to push, or nil when there is nothing to do.
//
// Split out of the retry closure so the two invariants that matter are unit
// testable without an API client:
//
//  1. NOTHING is pushed when the configured address already IS the live one.
//     This is not an optimisation. The create tail-calls the update with every
//     HasChange true, so right after a create the configured address is the live
//     one; re-sending it would relocate the static IP onto itself, which the
//     platform rejects as a VPC Static-IP self-conflict (#246) — the failure mode
//     that once turned a single platform hiccup into a full provisioning failure.
//  2. When something IS pushed, networkId travels WITH ipAddress: the API
//     requires it, and re-sending the same networkId alongside a REAL address
//     change is accepted (verified live) — that is not the redundant patch of
//     #246.
//
// A non-VPC adapter never yields a payload: a static IP has no meaning there.
func openIaasVPCRelocationPatch(ipWant string, actual *client.OpenIaaSNetworkAdapter, liveIP string) *client.UpdateOpenIaasNetworkAdapterRequest {
	if actual == nil || actual.VPC == nil {
		return nil
	}
	ip := vpcStaticIPToPush(ipWant != "", ipWant, liveIP, true)
	if ip == "" {
		return nil
	}
	return &client.UpdateOpenIaasNetworkAdapterRequest{
		NetworkID: actual.Network.ID,
		IPAddress: ip,
	}
}

func osNetworkAdapterUpdate(ctx context.Context, c *client.Client, networkAdapter map[string]interface{}, actual *client.OpenIaaSNetworkAdapter, txWant *bool, ipWant string) diag.Diagnostics {
	adapterID := networkAdapter["id"].(string)

	if buildOpenIaasVIFPatch(networkAdapter, actual, txWant) != nil {
		// Bounded retry on transient platform failures, rebuilding the payload
		// against a freshly read live adapter before every attempt (#251).
		err := runVIFUpdateWithRetry(ctx, adapterID, clientVIFUpdateFuncs(c, adapterID, getWaiterOptions(ctx)), func(actual *client.OpenIaaSNetworkAdapter) *client.UpdateOpenIaasNetworkAdapterRequest {
			return buildOpenIaasVIFPatch(networkAdapter, actual, txWant)
		})
		if err != nil {
			return diag.Errorf("failed to update os network adapter: %s", err)
		}
	}

	// VPC static-IP reconciliation, as a SECOND patch and AFTER the network/mac
	// one, against a FRESH read: a same-apply move onto a VPC-backed network only
	// then shows the adapter on the VPC. Mirrors the standalone adapter resource
	// (resource_compute_iaas_opensource_network_adapter.go) rather than forking the
	// decision: the live address is resolved by MAC INSIDE the builder, so
	// runVIFUpdateWithRetry re-reads it per attempt and a relocation that already
	// landed server-side is recognised as converged (nil payload) instead of being
	// relocated onto itself.
	if ipWant == "" {
		return nil
	}
	// Every failure below leaves the requested address UNAPPLIED, so each one must
	// take the prior value back into the state: the SDK would otherwise persist the
	// planned address, the read would preserve it (write-only), and Terraform would
	// see no diff left to bring Update back — a permanent divergence rather than a
	// retryable failure.
	fresh, err := c.Compute().OpenIaaS().NetworkAdapter().Read(ctx, adapterID)
	if err != nil {
		return diag.Errorf("failed to read network adapter %s before VPC IP reconciliation: %s", adapterID, err)
	}
	if fresh == nil {
		return diag.Errorf("network adapter %s not found", adapterID)
	}
	if fresh.VPC == nil {
		// The preflight rejected a non-VPC target up front, so this is a rare
		// mid-apply drift: skip rather than error after the network patch already ran.
		return nil
	}
	var ipReadErr error
	relocatePatch := func(actual *client.OpenIaaSNetworkAdapter) *client.UpdateOpenIaasNetworkAdapterRequest {
		if actual.VPC == nil {
			return nil
		}
		staticIP, rerr := c.VPC().StaticIP().ReadByMAC(ctx, actual.MacAddress)
		if rerr != nil {
			ipReadErr = rerr
			return nil
		}
		return openIaasVPCRelocationPatch(ipWant, actual, adapterVPCStaticIP(true, staticIP))
	}
	if relocatePatch(fresh) != nil {
		if err := runVIFUpdateWithRetry(ctx, adapterID, clientVIFUpdateFuncs(c, adapterID, getWaiterOptions(ctx)), relocatePatch); err != nil {
			return diag.Errorf("the VPC static IP of network adapter %s could not be set: %s", adapterID, err)
		}
	}
	if ipReadErr != nil {
		return diag.Errorf("failed to read the current VPC static IP of network adapter %s: %s", adapterID, ipReadErr)
	}
	return nil
}
