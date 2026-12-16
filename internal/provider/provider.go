package provider

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/logging"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"golang.org/x/exp/slices"
)

func init() {
	// Set descriptions to support markdown syntax, this will be used in document generation
	// and the language server.
	schema.DescriptionKind = schema.StringMarkdown

	// Customize the content of descriptions when output. For example you can add defaults on
	// to the exported descriptions if present.
	// schema.SchemaDescriptionBuilder = func(s *schema.Schema) string {
	// 	desc := s.Description
	// 	if s.Required {
	// 		desc += " **Required.**"
	// 	} else if s.Default != nil {
	// 		desc += fmt.Sprintf(" Defaults to `%v`.", s.Default)
	// 	}
	// 	return strings.TrimSpace(desc)
	// }
}

func New(version string) func() *schema.Provider {
	return func() *schema.Provider {
		p := &schema.Provider{
			Schema: map[string]*schema.Schema{
				"address": {
					Description: "The HTTP address to connect to the API. Defaults to `shiva.cloud-temple.com`. Can also be specified with the environment variable `CLOUDTEMPLE_HTTP_ADDR`.",
					Type:        schema.TypeString,
					Optional:    true,
					DefaultFunc: schema.EnvDefaultFunc(client.HTTPAddrEnvName, "shiva.cloud-temple.com"),
				},
				"api_suffix": {
					Description: "Specify whether it is necessary to use an /api suffix after the address. (Used for development purpose only)",
					Type:        schema.TypeBool,
					Optional:    true,
					Default:     true,
					DefaultFunc: schema.EnvDefaultFunc(client.HTTPAddrEnvName, "shiva.cloud-temple.com"),
				},
				"scheme": {
					Description: "The URL scheme to used to connect to the API. Default to `https`. Can also be specified with the environment variable `CLOUDTEMPLE_HTTP_SCHEME`.",
					Type:        schema.TypeString,
					Optional:    true,
					DefaultFunc: schema.EnvDefaultFunc(client.HTTPSchemeEnvName, "https"),
				},
				"client_id": {
					Description: "The client ID to login to the API with. Can also be specified with the environment variable `CLOUDTEMPLE_CLIENT_ID`.",
					Type:        schema.TypeString,
					Required:    true,
					DefaultFunc: schema.EnvDefaultFunc(client.HTTPClientIDEnvName, nil),
				},
				"secret_id": {
					Description: "The secret ID to login to the API with. Can also be specified with the environment variable `CLOUDTEMPLE_SECRET_ID`.",
					Type:        schema.TypeString,
					Required:    true,
					Sensitive:   true,
					DefaultFunc: schema.EnvDefaultFunc(client.HTTPClientSecretEnvName, nil),
				},
			},
			DataSourcesMap: map[string]*schema.Resource{
				// Backup - IaaS VMWare
				"cloudtemple_backup_job_sessions": documentDatasource(dataSourceBackupJobSessions(), "backup_iaas_spp_read"),
				"cloudtemple_backup_job":          documentDatasource(dataSourceBackupJob(), "backup_iaas_spp_read"),
				"cloudtemple_backup_jobs":         documentDatasource(dataSourceBackupJobs(), "backup_iaas_spp_read"),
				"cloudtemple_backup_metrics":      documentDatasource(dataSourceBackupMetrics(), "backup_iaas_spp_read"),
				"cloudtemple_backup_sites":        documentDatasource(dataSourceBackupSites(), "backup_iaas_spp_read"),
				"cloudtemple_backup_sla_policies": documentDatasource(dataSourceBackupSLAPolicies(), "backup_iaas_spp_read"),
				"cloudtemple_backup_sla_policy":   documentDatasource(dataSourceBackupSLAPolicy(), "backup_iaas_spp_read"),
				"cloudtemple_backup_spp_server":   documentDatasource(dataSourceBackupSPPServer(), "backup_iaas_spp_read"),
				"cloudtemple_backup_spp_servers":  documentDatasource(dataSourceBackupSPPServers(), "backup_iaas_spp_read"),
				"cloudtemple_backup_storages":     documentDatasource(dataSourceBackupStorages(), "backup_iaas_spp_read"),
				"cloudtemple_backup_vcenters":     documentDatasource(dataSourceBackupVCenters(), "backup_iaas_spp_read"),

				// Compute - IaaS VMWare
				"cloudtemple_compute_content_libraries":       documentDatasource(dataSourceContentLibraries(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_content_library_item":    documentDatasource(dataSourceContentLibraryItem(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_content_library_items":   documentDatasource(dataSourceContentLibraryItems(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_content_library":         documentDatasource(dataSourceContentLibrary(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_datastore_cluster":       documentDatasource(dataSourceDatastoreCluster(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_datastore_clusters":      documentDatasource(dataSourceDatastoreClusters(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_datastore":               documentDatasource(dataSourceDatastore(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_datastores":              documentDatasource(dataSourceDatastores(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_folder":                  documentDatasource(dataSourceFolder(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_folders":                 documentDatasource(dataSourceFolders(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_guest_operating_system":  documentDatasource(dataSourceGuestOperatingSystem(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_guest_operating_systems": documentDatasource(dataSourceGuestOperatingSystems(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_host_cluster":            documentDatasource(dataSourceHostCluster(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_host_clusters":           documentDatasource(dataSourceHostClusters(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_host":                    documentDatasource(dataSourceHost(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_hosts":                   documentDatasource(dataSourceHosts(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_network_adapter":         documentDatasource(dataSourceNetworkAdapter(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_network_adapters":        documentDatasource(dataSourceNetworkAdapters(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_network":                 documentDatasource(dataSourceNetwork(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_networks":                documentDatasource(dataSourceNetworks(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_resource_pool":           documentDatasource(dataSourceResourcePool(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_resource_pools":          documentDatasource(dataSourceResourcePools(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_snapshots":               documentDatasource(dataSourceSnapshots(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_controllers":     documentDatasource(dataSourceVirtualControllers(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_datacenter":      documentDatasource(dataSourceVirtualDatacenter(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_datacenters":     documentDatasource(dataSourceVirtualDatacenters(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_disk":            documentDatasource(dataSourceVirtualDisk(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_disks":           documentDatasource(dataSourceVirtualDisks(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_machine":         documentDatasource(dataSourceVirtualMachine(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_machines":        documentDatasource(dataSourceVirtualMachines(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_switch":          documentDatasource(dataSourceVirtualSwitch(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_virtual_switchs":         documentDatasource(dataSourceVirtualSwitchs(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_machine_manager":         documentDatasource(dataSourceWorker(), "compute_iaas_vmware_read"),
				"cloudtemple_compute_machine_managers":        documentDatasource(dataSourceWorkers(), "compute_iaas_vmware_read"),

				// Backup - Open IaaS
				"cloudtemple_backup_iaas_opensource_policy":   documentDatasource(dataSourceOpenIaasBackupPolicy(), "backup_iaas_opensource_read"),
				"cloudtemple_backup_iaas_opensource_policies": documentDatasource(dataSourceOpenIaasBackupPolicies(), "backup_iaas_opensource_read"),
				"cloudtemple_backup_iaas_opensource_backup":   documentDatasource(dataSourceOpenIaasBackup(), "backup_iaas_opensource_read"),
				"cloudtemple_backup_iaas_opensource_backups":  documentDatasource(dataSourceOpenIaasBackups(), "backup_iaas_opensource_read"),

				// Compute - Open IaaS
				"cloudtemple_compute_iaas_opensource_host":                 documentDatasource(dataSourceOpenIaasHost(), "compute_iaas_opensource_infrastructure_read"),
				"cloudtemple_compute_iaas_opensource_hosts":                documentDatasource(dataSourceOpenIaasHosts(), "compute_iaas_opensource_infrastructure_read"),
				"cloudtemple_compute_iaas_opensource_storage_repository":   documentDatasource(dataSourceOpenIaasStorageRepository(), "compute_iaas_opensource_infrastructure_read"),
				"cloudtemple_compute_iaas_opensource_storage_repositories": documentDatasource(dataSourceOpenIaasStorageRepositories(), "compute_iaas_opensource_infrastructure_read"),
				"cloudtemple_compute_iaas_opensource_pool":                 documentDatasource(dataSourceOpenIaasPool(), "compute_iaas_opensource_infrastructure_read"),
				"cloudtemple_compute_iaas_opensource_pools":                documentDatasource(dataSourceOpenIaasPools(), "compute_iaas_opensource_infrastructure_read"),
				"cloudtemple_compute_iaas_opensource_template":             documentDatasource(dataSourceOpenIaasTemplate(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_templates":            documentDatasource(dataSourceOpenIaasTemplates(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_network":              documentDatasource(dataSourceOpenIaasNetwork(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_networks":             documentDatasource(dataSourceOpenIaasNetworks(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_virtual_machine":      documentDatasource(dataSourceOpenIaasVirtualMachine(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_virtual_machines":     documentDatasource(dataSourceOpenIaasVirtualMachines(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_virtual_disk":         documentDatasource(dataSourceOpenIaasVirtualDisk(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_virtual_disks":        documentDatasource(dataSourceOpenIaasVirtualDisks(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_network_adapter":      documentDatasource(dataSourceOpenIaasNetworkAdapter(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_network_adapters":     documentDatasource(dataSourceOpenIaasNetworkAdapters(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_snapshot":             documentDatasource(dataSourceOpenIaasSnapshot(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_snapshots":            documentDatasource(dataSourceOpenIaasSnapshots(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_availability_zone":    documentDatasource(dataSourceOpenIaasMachineManager(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_availability_zones":   documentDatasource(dataSourceOpenIaasMachineManagers(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_replication_policy":   documentDatasource(dataSourceOpenIaasReplicationPolicy(), "compute_iaas_opensource_read"),
				"cloudtemple_compute_iaas_opensource_replication_policies": documentDatasource(dataSourceOpenIaasReplicationPolicies(), "compute_iaas_opensource_read"),

				// Object Storage
				"cloudtemple_object_storage_bucket":           documentDatasource(dataSourceBucket(), "object-storage_read"),
				"cloudtemple_object_storage_buckets":          documentDatasource(dataSourceBuckets(), "object-storage_read"),
				"cloudtemple_object_storage_bucket_files":     documentDatasource(dataSourceBucketFiles(), "object-storage_read"),
				"cloudtemple_object_storage_storage_account":  documentDatasource(dataSourceStorageAccount(), "object-storage_iam_management"),
				"cloudtemple_object_storage_storage_accounts": documentDatasource(dataSourceStorageAccounts(), "object-storage_iam_management"),
				"cloudtemple_object_storage_acl":              documentDatasource(dataSourceACL(), "object-storage_iam_management"),
				"cloudtemple_object_storage_role":             documentDatasource(dataSourceObjectStorageRole(), "object-storage_read"),
				"cloudtemple_object_storage_roles":            documentDatasource(dataSourceObjectStorageRoles(), "object-storage_read"),

				// IAM
				"cloudtemple_iam_company":                documentDatasource(dataSourceCompany(), "iam_read"),
				"cloudtemple_iam_features":               documentDatasource(dataSourceFeatures(), "iam_read"),
				"cloudtemple_iam_personal_access_token":  documentDatasource(dataSourcePersonalAccessToken(), "iam_read"),
				"cloudtemple_iam_personal_access_tokens": documentDatasource(dataSourcePersonalAccessTokens(), "iam_read"),
				"cloudtemple_iam_role":                   documentDatasource(dataSourceRole(), "iam_read"),
				"cloudtemple_iam_roles":                  documentDatasource(dataSourceRoles(), "iam_read"),
				"cloudtemple_iam_tenants":                documentDatasource(dataSourceTenants(), "iam_read"),
				"cloudtemple_iam_user":                   documentDatasource(dataSourceUser(), "iam_read"),
				"cloudtemple_iam_users":                  documentDatasource(dataSourceUsers(), "iam_read"),

				// Marketplace
				"cloudtemple_marketplace_item":  documentDatasource(dataSourceMarketplaceItem(), ""),
				"cloudtemple_marketplace_items": documentDatasource(dataSourceMarketplaceItems(), ""),

				// VPC
				"cloudtemple_vpc_vpc":              documentDatasource(dataSourceVPCVPC(), "vpc_read"),
				"cloudtemple_vpc_vpcs":             documentDatasource(dataSourceVPCVPCs(), "vpc_read"),
				"cloudtemple_vpc_private_network":  documentDatasource(dataSourceVPCPrivateNetwork(), "vpc_read"),
				"cloudtemple_vpc_private_networks": documentDatasource(dataSourceVPCPrivateNetworks(), "vpc_read"),
				"cloudtemple_vpc_static_ip":        documentDatasource(dataSourceVPCStaticIP(), "vpc_read"),
				"cloudtemple_vpc_static_ips":       documentDatasource(dataSourceVPCStaticIPs(), "vpc_read"),
				"cloudtemple_vpc_floating_ip":      documentDatasource(dataSourceVPCFloatingIP(), "vpc_read"),
				"cloudtemple_vpc_floating_ips":     documentDatasource(dataSourceVPCFloatingIPs(), "vpc_read"),

				// Public Cloud VM Instances
				"cloudtemple_public_cloud_vm_region":             documentDatasource(dataSourcePublicCloudVMRegion(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_regions":            documentDatasource(dataSourcePublicCloudVMRegions(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_availability_zone":  documentDatasource(dataSourcePublicCloudVMAvailabilityZone(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_availability_zones": documentDatasource(dataSourcePublicCloudVMAvailabilityZones(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_flavor":             documentDatasource(dataSourcePublicCloudVMFlavor(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_flavors":            documentDatasource(dataSourcePublicCloudVMFlavors(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_instance_family":    documentDatasource(dataSourcePublicCloudVMInstanceFamily(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_instance_families":  documentDatasource(dataSourcePublicCloudVMInstanceFamilies(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_storage_type":       documentDatasource(dataSourcePublicCloudVMStorageType(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_storage_types":      documentDatasource(dataSourcePublicCloudVMStorageTypes(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_image":              documentDatasource(dataSourcePublicCloudVMImage(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_images":             documentDatasource(dataSourcePublicCloudVMImages(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_backup_policy":      documentDatasource(dataSourcePublicCloudVMBackupPolicy(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_backup_policies":    documentDatasource(dataSourcePublicCloudVMBackupPolicies(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_quota":              documentDatasource(dataSourcePublicCloudVMQuota(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_task":               documentDatasource(dataSourcePublicCloudVMTask(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_tasks":              documentDatasource(dataSourcePublicCloudVMTasks(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_network":            documentDatasource(dataSourcePublicCloudVMNetwork(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_networks":           documentDatasource(dataSourcePublicCloudVMNetworks(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_instance":           documentDatasource(dataSourcePublicCloudVMInstance(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_instances":          documentDatasource(dataSourcePublicCloudVMInstances(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_disks":              documentDatasource(dataSourcePublicCloudVMDisks(), "public_cloud_vm_instances_read"),
				"cloudtemple_public_cloud_vm_snapshots":          documentDatasource(dataSourcePublicCloudVMSnapshots(), "public_cloud_vm_instances_read"),
			},
			ResourcesMap: map[string]*schema.Resource{
				// Compute - IaaS VMWare
				"cloudtemple_compute_network_adapter":    documentResource(resourceNetworkAdapter(), "compute_iaas_vmware_management", "compute_iaas_vmware_read", "activity_read", "vpc_read"),
				"cloudtemple_compute_virtual_controller": documentResource(resourceVirtualController(), "compute_iaas_vmware_management", "compute_iaas_vmware_read", "activity_read"),
				"cloudtemple_compute_virtual_disk":       documentResource(resourceVirtualDisk(), "compute_iaas_vmware_management", "compute_iaas_vmware_read", "activity_read"),
				"cloudtemple_compute_virtual_machine":    documentResource(resourceVirtualMachine(), "compute_iaas_vmware_infrastructure_read", "compute_iaas_vmware_infrastructure_write", "compute_iaas_vmware_management", "compute_iaas_vmware_read", "compute_iaas_vmware_virtual_machine_power", "backup_iaas_spp_read", "backup_iaas_spp_write", "activity_read", "tag_read", "tag_write", "vpc_read"),
				"cloudtemple_iam_personal_access_token":  documentResource(resourcePersonalAccessToken(), "iam_offline_access"),

				// Compute - Open IaaS
				"cloudtemple_compute_iaas_opensource_virtual_machine":    documentResource(resourceOpenIaasVirtualMachine(), "compute_iaas_opensource_management", "compute_iaas_opensource_read", "compute_iaas_opensource_virtual_machine_power", "backup_iaas_opensource_read", "backup_iaas_opensource_write", "activity_read", "tag_read", "tag_write", "vpc_read"),
				"cloudtemple_compute_iaas_opensource_virtual_disk":       documentResource(resourceOpenIaasVirtualDisk(), "compute_iaas_opensource_management", "compute_iaas_opensource_read", "activity_read"),
				"cloudtemple_compute_iaas_opensource_network_adapter":    documentResource(resourceOpenIaasNetworkAdapter(), "compute_iaas_opensource_management", "compute_iaas_opensource_read", "activity_read", "vpc_read"),
				"cloudtemple_compute_iaas_opensource_replication_policy": documentResource(resourceOpenIaasReplicationPolicy(), "compute_iaas_opensource_management", "compute_iaas_opensource_read", "activity_read"),

				// Object Storage
				"cloudtemple_object_storage_bucket":            documentResource(resourceBucket(), "object-storage_write", "object-storage_read", "object-storage_iam_management"),
				"cloudtemple_object_storage_storage_account":   documentResource(resourceStorageAccount(), "object-storage_iam_management"),
				"cloudtemple_object_storage_acl_entry":         documentResource(resourceACLEntry(), "object-storage_iam_management"),
				"cloudtemple_object_storage_global_access_key": documentResource(resourceGlobalAccessKey(), "object-storage_iam_management"),

				// VPC
				"cloudtemple_vpc_static_ip":           documentResource(resourceVPCStaticIP(), "vpc_write", "vpc_read", "activity_read"),
				"cloudtemple_vpc_floating_ip":         documentResource(resourceVPCFloatingIP(), "vpc_write", "vpc_read", "activity_read"),
				"cloudtemple_vpc_floating_ip_binding": documentResource(resourceVPCFloatingIPBinding(), "vpc_write", "vpc_read", "activity_read"),

				// Public Cloud VM Instances
				"cloudtemple_public_cloud_vm_instance": documentResource(resourcePublicCloudVMInstance(), "public_cloud_vm_instances_management", "public_cloud_vm_instances_read", "activity_read"),
				"cloudtemple_public_cloud_vm_disk":     documentResource(resourcePublicCloudVMDisk(), "public_cloud_vm_instances_management", "public_cloud_vm_instances_read", "activity_read"),
				"cloudtemple_public_cloud_vm_snapshot": documentResourceWithRoleAlternatives(resourcePublicCloudVMSnapshot(),
					[]string{"public_cloud_vm_instances_management", "public_cloud_vm_instances_snapshot"},
					[]string{"public_cloud_vm_instances_read"}, []string{"activity_read"}),
				"cloudtemple_public_cloud_vm_network_adapter": documentResource(resourcePublicCloudVMNetworkAdapter(), "public_cloud_vm_instances_management", "public_cloud_vm_instances_read", "activity_read"),
			},
		}

		p.ConfigureContextFunc = configure(version, p)

		return p
	}
}

type loggingHttpTransport struct {
	transport http.RoundTripper
}

// sensitiveBodyValueRegex redacts the VALUE of secret-bearing JSON keys wherever
// they appear in a logged HTTP body (tf_http_req_body / tf_http_res_body), so a
// `TF_LOG=DEBUG` run never prints a credential. Whole-body masking is only
// applied to the auth endpoint; other endpoints (e.g. object storage, which
// returns `secretAccessKey`, or VM customization, which sends `password`) log
// their body, so the secret values must be redacted by key. The closing quote in
// the alternation anchors each key exactly, so "secret" never partially matches
// "secretAccessKey". The value matcher `"(?:[^"\\]|\\.)*"` is JSON-string aware:
// it consumes escaped characters (including an escaped quote `\"`), so a value
// containing a quote is masked in full — a plain `[^"]*` would stop at the
// escaped quote and leak the suffix.
var sensitiveBodyValueRegex = regexp.MustCompile(`(?i)"(secretAccessKey|accessSecretKey|secretKey|secret|password|domainAdminPassword)"\s*:\s*"(?:[^"\\]|\\.)*"`)

func (t *loggingHttpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	// vApp property bodies carry their secret as a VALUE, not under a secret-
	// bearing KEY: a descriptor reads {"id":"password","value":"..."}, and
	// cloud-init user-data routinely embeds credentials of its own. No key-based
	// redaction can recognise either, and the keys may arrive in any order, so
	// the whole body is masked for this path instead — as it already is for the
	// token endpoint.
	//
	// This covers the endpoint the cloud_init update path writes to. It does NOT
	// cover the deployment body sent at creation, nor the virtual machine GET
	// whose response echoes vAppProperties; both predate it and both still log
	// their values at TF_LOG=DEBUG.
	if strings.Contains(req.URL.Path, "vapp_properties") {
		ctx = tflog.MaskFieldValuesWithFieldKeys(ctx, "tf_http_req_body")
		ctx = tflog.MaskFieldValuesWithFieldKeys(ctx, "tf_http_res_body")
	}
	if strings.Contains(req.URL.Path, "personal_access_token") {
		ctx = tflog.MaskFieldValuesWithFieldKeys(ctx, "tf_http_req_body")
		ctx = tflog.MaskFieldValuesWithFieldKeys(ctx, "tf_http_res_body")
	}
	ctx = tflog.MaskFieldValuesWithFieldKeys(ctx, "Authorization")
	// Redact secret JSON values in any logged body, regardless of endpoint, so a
	// credential (object-storage secretAccessKey, VM password, …) cannot leak into
	// TF_LOG=DEBUG output even when the whole body is not masked.
	ctx = tflog.MaskAllFieldValuesRegexes(ctx, sensitiveBodyValueRegex)
	req = req.WithContext(ctx)
	return t.transport.RoundTrip(req)
}

func configure(version string, p *schema.Provider) func(context.Context, *schema.ResourceData) (any, diag.Diagnostics) {
	return func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
		config := client.DefaultConfig()

		config.ClientID = d.Get("client_id").(string)
		config.SecretID = d.Get("secret_id").(string)
		config.Address = d.Get("address").(string)
		config.ApiSuffix = d.Get("api_suffix").(bool)
		config.Scheme = d.Get("scheme").(string)

		config.Transport = &loggingHttpTransport{
			transport: logging.NewLoggingHTTPTransport(config.Transport),
		}

		client, err := client.NewClient(config)
		if err != nil {
			return nil, diag.Errorf("failed to instanciate client: %s", err)
		}

		userAgent := p.UserAgent("terraform-provider-cloudtemple", version)
		client.UserAgent = userAgent

		// We check now  that we can login to return this user as soon as
		// to the user
		_, err = client.Token(ctx)
		if err != nil {
			return nil, diag.Errorf("failed to login: %s", err)
		}

		return client, nil
	}
}

func getClient(meta any) *client.Client {
	return meta.(*client.Client)
}

func getTenantID(ctx context.Context, client *client.Client, d *schema.ResourceData) (string, error) {
	userID, ok := d.Get("tenant_id").(string)
	if ok && userID != "" {
		return userID, nil
	}

	l, err := client.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get token: %s", err)
	}

	return l.TenantID(), nil
}

func getCompanyID(ctx context.Context, client *client.Client, d *schema.ResourceData) (string, error) {
	userID, ok := d.Get("tenant_id").(string)
	if ok && userID != "" {
		return userID, nil
	}

	l, err := client.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get token: %s", err)
	}

	return l.CompanyID(), nil
}

type stateWriter struct {
	d     *schema.ResourceData
	diags diag.Diagnostics
}

func newStateWriter(d *schema.ResourceData) *stateWriter {
	return &stateWriter{d: d}
}

func (sw *stateWriter) set(key string, value any) {
	if key == "id" {
		sw.d.SetId(value.(string))
		return
	}

	defer func() {
		if r := recover(); r != nil {
			sw.diags = append(sw.diags, diag.Errorf("failed to set %q: %v", key, r)...)
		}
	}()

	err := sw.d.Set(key, value)
	if err != nil {
		sw.diags = append(sw.diags, diag.Errorf("failed to set %q: %v", key, err)...)
	}
}

// processFlattenedStructs parcourt l'objet à la recherche de structures avec le tag terraform_flatten
// et définit leurs champs directement dans le schéma Terraform au niveau supérieur.
// func (sw *stateWriter) processFlattenedStructs(obj interface{}) {
// 	val := reflect.ValueOf(obj)
// 	if val.Kind() == reflect.Ptr {
// 		val = val.Elem()
// 	}

// 	// Ne traiter que les structures
// 	if val.Kind() != reflect.Struct {
// 		return
// 	}

// 	typ := val.Type()

// 	// Parcourir tous les champs de la structure
// 	for i := 0; i < val.NumField(); i++ {
// 		field := val.Field(i)
// 		fieldType := typ.Field(i)

// 		// Vérifier si le champ est une structure
// 		if field.Kind() == reflect.Struct {
// 			// Vérifier si la structure a le tag terraform_flatten
// 			prefix, shouldFlatten := fieldType.Tag.Lookup("terraform_flatten")
// 			if shouldFlatten {
// 				// Si le tag terraform_flatten est "true", utiliser le nom du champ
// 				if prefix == "true" || prefix == "" {
// 					prefix = strings.ToLower(fieldType.Name)
// 				}

// 				// Parcourir tous les champs de la structure à aplatir
// 				nestedType := field.Type()
// 				for j := 0; j < field.NumField(); j++ {
// 					nestedField := field.Field(j)
// 					nestedFieldType := nestedType.Field(j)

// 					// Obtenir le nom du champ dans le schéma Terraform
// 					name, found := nestedFieldType.Tag.Lookup("terraform")
// 					if !found || name == "-" {
// 						continue
// 					}

// 					// Construire le nom complet du champ aplati
// 					flatName := prefix + "_" + name

// 					// Définir le champ aplati dans le schéma Terraform
// 					sw.set(flatName, nestedField.Interface())
// 				}
// 			}
// 		}
// 	}
// }

// func (sw *stateWriter) save(obj any, skip []string, useFlatten bool) {
// 	skipFields := map[string]struct{}{}
// 	for _, s := range skip {
// 		skipFields[s] = struct{}{}
// 	}

// 	typ := reflect.TypeOf(obj)
// 	fields := map[string]reflect.Value{}

// 	switch typ.Kind() {
// 	case reflect.Map:
// 		for name, value := range obj.(map[string]interface{}) {
// 			fields[name] = reflect.ValueOf(value)
// 		}
// 	case reflect.Pointer:
// 		item := reflect.ValueOf(obj).Elem()
// 		if item.Kind() == reflect.Interface {
// 			item = item.Elem()
// 		}
// 		for _, field := range reflect.VisibleFields(item.Type()) {
// 			// Ignorer les champs qui ont le tag terraform_flatten si useFlatten est true
// 			if _, shouldFlatten := field.Tag.Lookup("terraform_flatten"); shouldFlatten && useFlatten {
// 				continue
// 			}

// 			name, found := field.Tag.Lookup("terraform")
// 			if name == "-" {
// 				continue
// 			}
// 			if !found {
// 				sw.diags = append(sw.diags, diag.Errorf("no terraform tag found for %q", field.Name)...)
// 				continue
// 			}
// 			fields[name] = item.FieldByName(field.Name)
// 		}
// 	default:
// 		sw.diags = append(sw.diags, diag.Errorf("unexpected type %s", typ.String())...)
// 	}

// 	for name, value := range fields {
// 		if _, skip := skipFields[name]; skip {
// 			continue
// 		}

// 		converted := sw.convert(value, false, name, skipFields)
// 		sw.set(name, converted)
// 	}

// 	// Traiter les structures aplaties seulement si useFlatten est true
// 	if useFlatten {
// 		sw.processFlattenedStructs(obj)
// 	}
// }

// func (sw *stateWriter) convert(v reflect.Value, alreadyInSlice bool, path string, skipFields map[string]struct{}) any {
// 	// Convert time.Time to its string representation
// 	if v.Type().String() == "time.Time" {
// 		return v.Interface().(time.Time).Format(time.RFC3339)
// 	}

// 	k := v.Kind()
// 	switch k {
// 	case reflect.Bool, reflect.Int, reflect.String, reflect.Float64:
// 		return v.Interface()

// 	case reflect.Slice:
// 		items := []interface{}{}
// 		for i := 0; i < v.Len(); i++ {
// 			item := v.Index(i)
// 			if item.Kind() == reflect.Ptr {
// 				item = item.Elem()
// 			}
// 			items = append(items, sw.convert(item, true, path+".#", skipFields))
// 		}
// 		return items

// 	case reflect.Struct:
// 		body := map[string]interface{}{}
// 		for _, field := range reflect.VisibleFields(v.Type()) {
// 			name, found := field.Tag.Lookup("terraform")

// 			p := path + "." + name
// 			if _, skip := skipFields[p]; skip || name == "-" {
// 				continue
// 			}

// 			if !found {
// 				sw.diags = append(sw.diags, diag.Errorf("no terraform tag found for %q", field.Name)...)
// 				continue
// 			}
// 			body[name] = sw.convert(v.FieldByName(field.Name), false, p, skipFields)
// 		}
// 		if alreadyInSlice {
// 			return body
// 		}
// 		return []interface{}{body}

// 	default:
// 		sw.diags = append(sw.diags, diag.Errorf("%s unknown kind %q", path, k.String())...)
// 		return nil
// 	}
// }

// IsNumber is a ValidateFunc that ensures a string can be parsed as a number
func IsNumber(i interface{}, k string) (warnings []string, errors []error) {
	v, ok := i.(string)
	if !ok {
		errors = append(errors, fmt.Errorf("expected type of %q to be string", k))
		return
	}

	if _, err := strconv.Atoi(v); err != nil {
		errors = append(errors, fmt.Errorf("expected %q to be a valid number, got %v", k, v))
	}

	return warnings, errors
}

func documentDatasource(r *schema.Resource, roles ...string) *schema.Resource {
	documentPermissions("To query this datasource", r, roles...)
	return r
}

func documentResource(r *schema.Resource, roles ...string) *schema.Resource {
	documentPermissions("To manage this resource", r, roles...)
	return r
}

func documentPermissions(prefix string, r *schema.Resource, roles ...string) {
	groups := make([][]string, len(roles))
	for i, role := range roles {
		groups[i] = []string{role}
	}
	documentPermissionGroups(prefix, r, groups...)
}

// Each group is required; any one role within a group satisfies that group.
func documentResourceWithRoleAlternatives(r *schema.Resource, groups ...[]string) *schema.Resource {
	documentPermissionGroups("To manage this resource", r, groups...)
	return r
}

func documentPermissionGroups(prefix string, r *schema.Resource, groups ...[]string) {
	r.Description = strings.TrimSpace(r.Description)

	if len(groups) == 1 && len(groups[0]) == 1 {
		r.Description += fmt.Sprintf("\n\n%s you will need the `%s` role.", prefix, groups[0][0])

	} else {
		r.Description += fmt.Sprintf("\n\n%s you will need the following roles:\n", prefix)
		lines := make([]string, len(groups))
		for i, group := range groups {
			lines[i] = "  - `" + strings.Join(group, "` or `") + "`"
		}
		r.Description += strings.Join(lines, "\n")
	}
}

func getWaiterOptions(ctx context.Context) *client.WaiterOptions {
	return &client.WaiterOptions{
		Logger: func(msg string) {
			tflog.Debug(ctx, msg)
		},
	}
}

func setIdFromActivityState(d *schema.ResourceData, activity *client.Activity) {
	if activity == nil || len(activity.State) != 1 {
		return
	}

	for _, state := range activity.State {
		if state.Result != "" {
			d.SetId(state.Result)
		}
	}
}

func setIdFromActivityConcernedItems(d *schema.ResourceData, activity *client.Activity, expectedType string) {
	if activity == nil || len(activity.ConcernedItems) == 0 {
		return
	}

	i := slices.IndexFunc(activity.ConcernedItems, func(concernedItem client.ActivityConcernedItem) bool { return concernedItem.Type == expectedType })
	if i > -1 && activity.ConcernedItems[i].ID != "" {
		// Symmetric with setIdFromActivityState: never adopt an empty id, which
		// would clobber a previously-set id and make the resource untrackable.
		d.SetId(activity.ConcernedItems[i].ID)
	}
}
