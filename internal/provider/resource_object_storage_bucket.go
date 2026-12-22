package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/provider/helpers"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var errPublicConsoleAccess = errors.New("console_access cannot be true when access_type is 'public'")

// Core validates the original declaration before applying ignore_changes,
// including when expressions become known during apply. CustomizeDiff sees
// the lifecycle-adjusted configuration and cannot tell these cases apart.
func validateBucketAccess(_ context.Context, req schema.ValidateResourceConfigFuncRequest, resp *schema.ValidateResourceConfigFuncResponse) {
	raw := req.RawConfig
	if raw.IsNull() || !raw.IsKnown() {
		return
	}
	accessType := raw.GetAttr("access_type")
	public := accessType.RawEquals(cty.StringVal("public"))
	if !public && !accessType.RawEquals(cty.StringVal("private")) {
		return
	}
	// A known non-empty list is invalid even if its CIDRs are still unknown.
	whitelist := raw.GetAttr("whitelist")
	if whitelist.IsKnown() && !whitelist.IsNull() && whitelist.LengthInt() > 0 {
		resp.Diagnostics = append(resp.Diagnostics, diag.Errorf("whitelist must be empty when access_type is '%s'. Remove whitelist or set access_type to 'custom'", accessType.AsString())...)
	}
	if public && raw.GetAttr("console_access").RawEquals(cty.True) {
		resp.Diagnostics = append(resp.Diagnostics, diag.FromErr(errPublicConsoleAccess)...)
	}
}

func resourceBucket() *schema.Resource {
	return &schema.Resource{
		Description: "Create and manage object storage buckets.\n\n" +
			"Console and VMI consents do not change `access_type`. Both survive a switch between `private` and `custom`. " +
			"Set either consent to manage it in Terraform. Refresh and import read the actual values, so Terraform plans to correct external changes to managed consents. " +
			"Omitting a consent leaves it under platform control. Before sending a new whitelist, the provider reads and preserves any unmanaged consents because the API would otherwise infer them from the client IP ranges. " +
			"If the provider cannot read a consent it needs to preserve, it stops before changing the whitelist.",

		ValidateRawResourceConfigFuncs: []schema.ValidateRawResourceConfigFunc{validateBucketAccess},
		CreateContext:                  objectStorageBucketCreate,
		ReadContext:                    objectStorageBucketRead,
		UpdateContext:                  objectStorageBucketUpdate,
		DeleteContext:                  objectStorageBucketDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: map[string]*schema.Schema{
			// In
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The name of the bucket. Must be alphanumeric (with hyphens and underscores) and up to 255 characters.",
				ValidateFunc: validation.All(
					validation.StringLenBetween(1, 255),
					validation.StringMatch(regexp.MustCompile(`^[a-zA-Z0-9_-]+$`), "must contain only alphanumeric characters, hyphens, and underscores"),
				),
			},
			"access_type": {
				Type:         schema.TypeString,
				Required:     true,
				Description:  "The access type for the bucket. Possible values are: `public`, `private`, `custom`. Only `custom` accepts a `whitelist` and requires at least one entry. When changing access mode, check that `ignore_changes` does not retain an incompatible list or mode.",
				ValidateFunc: validation.StringInSlice([]string{"public", "private", "custom"}, false),
			},
			"console_access": {
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
				Description: "Grant (`true`) or revoke (`false`) Cloud Temple Console access for a `private` or `custom` bucket. Switching to `public` automatically revokes Console access. Omit this argument to follow the platform setting. If another resource reads this value, avoid `ignore_changes` on it. Terraform can pass the previous value to that resource during a switch to `public`.",
			},
			"vmi_access": {
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
				Description: "Grant (`true`) or revoke (`false`) Cloud Temple VMI access. VMI access is available for all access types and survives a switch to `public`. Omit this argument to follow the platform setting.",
			},
			"whitelist": {
				Type:        schema.TypeList,
				Optional:    true,
				Description: "Client IP ranges in CIDR notation (entries with `source: client`). Required for `custom` access. Omit this argument or use an empty list for `public` and `private` access. Do not list Cloud Temple service addresses. The API manages them through `console_access` and `vmi_access`.",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"versioning": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				Description:  "The versioning status of the bucket. Possible values are: `Enabled`, `Suspended`. When read, may also be `Disabled` if versioning has never been enabled. Bucket has to be accessible from the Cloud Temple's Console to be able to configure this value.",
				ValidateFunc: validation.StringInSlice([]string{"Enabled", "Suspended"}, false),
			},
			"acl_entry": {
				Type:        schema.TypeSet,
				Optional:    true,
				Description: "ACL entries granting permissions to storage accounts on this bucket.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"storage_account": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "The name of the storage account.",
						},
						"role": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "The role to grant (e.g., 'READ', 'WRITE', 'FULL_CONTROL').",
						},
					},
				},
			},

			// Out
			"id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Terraform uses the bucket name as the resource ID on creation and import. Use `name` to reference the bucket and the `cloudtemple_object_storage_bucket` data source's `id` for the API UUID. If state already contains a separate UUID, the provider verifies and retains it.",
			},
			"namespace": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The namespace of the bucket.",
			},
			"retention_period": {
				Type:        schema.TypeInt,
				Computed:    true,
				Description: "The retention period of the bucket.",
			},
			"endpoint": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The endpoint URL of the bucket.",
			},
			"total_size": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The total size of objects in the bucket.",
			},
			"total_size_unit": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The unit for total_size.",
			},
			"total_objects": {
				Type:        schema.TypeInt,
				Computed:    true,
				Description: "The total number of objects in the bucket.",
			},
			"total_objects_deleted": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The total number of deleted objects.",
			},
			"total_size_deleted": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The total size of deleted objects.",
			},
			"tags": {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The tags associated with the bucket.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"key": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"value": {
							Type:     schema.TypeString,
							Computed: true,
						},
					},
				},
			},
		},

		CustomizeDiff: func(ctx context.Context, diff *schema.ResourceDiff, meta interface{}) error {
			accessType := diff.Get("access_type").(string)
			whitelist := diff.Get("whitelist").([]interface{})

			if accessType == "custom" && len(whitelist) == 0 {
				return fmt.Errorf("whitelist is required when access_type is 'custom'")
			}

			// A prior grant can be carried into the plan by Optional+Computed
			// or ignore_changes, even on the first plan of a replacement.
			old, next := diff.GetChange("console_access")
			if next != true || !diff.NewValueKnown("console_access") {
				return nil
			}
			if !diff.NewValueKnown("access_type") {
				// Defer only a grant omitted from the effective configuration.
				// Core may supply the prior true under ignore_changes. The
				// public branch below clears it once the mode resolves.
				if old == true && bucketConsentAttribute(diff.GetRawConfig(), "console_access").IsNull() {
					return diff.SetNewComputed("console_access")
				}
				return nil
			}
			if accessType == "public" {
				if old == true {
					return diff.SetNew("console_access", false)
				}
				// An existing ID can also be an intermediate replacement
				// with access_type ignored. Check the final create or write.
				if diff.Id() == "" {
					return errPublicConsoleAccess
				}
			}
			return nil
		},
	}
}

func objectStorageBucketCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)

	access, err := configuredBucketAccess(d)
	if err != nil {
		return diag.FromErr(err)
	}
	activityId, err := c.ObjectStorage().Bucket().Create(ctx, &client.CreateBucketRequest{
		Name:          d.Get("name").(string),
		AccessType:    access.AccessType,
		ConsoleAccess: access.ConsoleAccess,
		VMIAccess:     access.VMIAccess,
		IPWhitelist:   buildBucketIPWhitelist(d),
	})
	if err != nil {
		return diag.Errorf("failed to create bucket: %s", err)
	}

	activity, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx))
	if err != nil {
		// Preserve the existing recovery path if the wait failed after creation.
		setIdFromActivityState(d, activity)
		return diag.Errorf("failed to create bucket: %s", err)
	}
	// Like import, use the immutable endpoint name regardless of the
	// activity result (which can be an internal ID or absent).
	d.SetId(d.Get("name").(string))

	// Configure versioning if specified
	if v, ok := d.GetOk("versioning"); ok {
		activityId, err := c.ObjectStorage().Bucket().UpdateVersioning(ctx, d.Get("name").(string), &client.UpdateVersioningRequest{
			Status: v.(string),
		})
		if err != nil {
			return diag.Errorf("failed to update versioning: %s", err)
		}
		if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
			return diag.Errorf("failed to update versioning: %s", err)
		}
	}

	// Grant ACL entries if specified
	if aclEntries, ok := d.GetOk("acl_entry"); ok {
		bucketName := d.Get("name").(string)
		for _, entry := range aclEntries.(*schema.Set).List() {
			entryMap := entry.(map[string]interface{})
			storageAccount := entryMap["storage_account"].(string)
			role := entryMap["role"].(string)

			activityId, err := c.ObjectStorage().ACLEntry().Grant(ctx, bucketName, role, storageAccount)
			if err != nil {
				return diag.Errorf("failed to grant ACL entry: %s", err)
			}
			if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
				return diag.Errorf("failed to grant ACL entry: %s", err)
			}
		}
	}

	return objectStorageBucketRead(ctx, d, meta)
}

// Creation activities return the name. An import also starts with the name
// as its only ID. Defensively handle a distinct UUID already in state without
// treating a UUID-shaped name as a different identity.
func bucketEndpointName(d *schema.ResourceData) string {
	if name := d.Get("name").(string); name != "" && isUUID(d.Id()) {
		return name
	}
	return d.Id()
}

// Never associate a legacy UUID with a different bucket that reused the name.
// Check again before writes, since apply can use a saved plan without refresh.
func readBucketByIdentity(ctx context.Context, c *client.Client, d *schema.ResourceData) (*client.Bucket, error) {
	name := bucketEndpointName(d)
	bucket, err := c.ObjectStorage().Bucket().Read(ctx, name)
	if err != nil || bucket == nil {
		// Refresh checks the listing for an unreadable bucket. Mutation
		// callers must reject an unconfirmed identity before writing.
		return nil, err
	}
	if name != d.Id() && (bucket.Name != name || !sameUUID(bucket.ID, d.Id())) {
		return nil, fmt.Errorf("cannot verify bucket %q identity against its stored UUID. Check the tenant, bucket name and API UUID. Only if you have verified that this is the bucket you intend to manage, back up the state, run `terraform state rm <address>` and then `terraform import <address> <bucket-name>`", name)
	}
	return bucket, nil
}

func objectStorageBucketRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)
	var diags diag.Diagnostics

	name := bucketEndpointName(d)
	bucket, err := readBucketByIdentity(ctx, c, d)
	if err != nil {
		return diag.Errorf("failed to read bucket: %s", err)
	}
	if bucket == nil {
		// A nil read is NOT a deletion: the client maps HTTP 403 to nil. The
		// bucket listing is unscoped and not provably complete, so we never
		// auto-remove the resource; we fail closed (#281).
		return confirmObjectStorageOrKeep(ctx, name, "object storage bucket",
			func(ctx context.Context) ([]string, error) {
				buckets, err := c.ObjectStorage().Bucket().ListStrict(ctx)
				if err != nil {
					return nil, err
				}
				return bucketNames(buckets), nil
			})
	}

	// Use helper to flatten the bucket data
	bucketData := helpers.FlattenBucket(bucket)
	// Older APIs may omit both flags. Allow an unmanaged legacy bucket to
	// refresh, but never silently retain a previously observed or managed flag.
	if bucket.ConsoleAccess != nil && bucket.VMIAccess != nil {
		bucketData["console_access"] = *bucket.ConsoleAccess
		bucketData["vmi_access"] = *bucket.VMIAccess
	} else if bucket.ConsoleAccess != nil || bucket.VMIAccess != nil || hasBucketConsent(d.GetRawState()) || hasBucketConsent(d.GetRawConfig()) {
		return diag.Errorf("cannot refresh bucket %q: missing consoleAccess or vmiAccess in the Object Storage API response", name)
	}

	// Add tags
	tags := make([]map[string]interface{}, len(bucket.Tags))
	for i, tag := range bucket.Tags {
		tags[i] = map[string]interface{}{
			"key":   tag.Key,
			"value": tag.Value,
		}
	}
	bucketData["tags"] = tags

	// Set all data in state
	for k, v := range bucketData {
		if err := d.Set(k, v); err != nil {
			return diag.FromErr(err)
		}
	}

	// Read ACL entries
	aclEntries, err := c.ObjectStorage().Bucket().ListACLEntries(ctx, name)
	if err != nil {
		return diag.Errorf("failed to read ACL entries: %s", err)
	}

	aclSet := schema.NewSet(schema.HashResource(&schema.Resource{
		Schema: map[string]*schema.Schema{
			"storage_account": {Type: schema.TypeString},
			"role":            {Type: schema.TypeString},
		},
	}), []interface{}{})

	for _, entry := range aclEntries {
		aclSet.Add(map[string]interface{}{
			"storage_account": entry.Name,
			"role":            entry.Role,
		})
	}

	if err := d.Set("acl_entry", aclSet); err != nil {
		return diag.FromErr(err)
	}

	return diags
}

func objectStorageBucketUpdate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)

	legacy, err := verifyBucketBeforeWrite(ctx, c, d)
	if err != nil {
		d.Partial(true)
		return diag.FromErr(err)
	}

	if d.HasChanges("access_type", "whitelist", "console_access", "vmi_access") {
		if err := updateBucketAccess(ctx, c, d, legacy); err != nil {
			// This is the first write. Keep the whole prior state on failure
			// (#551), including absent consents in pre-#568 state. Restoring
			// them with GetChange and Set would invent two false values.
			d.Partial(true)
			return diag.Errorf("failed to update bucket whitelist: %s", err)
		}
	}

	// Update versioning
	if d.HasChange("versioning") {
		activityId, err := c.ObjectStorage().Bucket().UpdateVersioning(ctx, d.Get("name").(string), &client.UpdateVersioningRequest{
			Status: d.Get("versioning").(string),
		})
		if err != nil {
			return diag.Errorf("failed to update versioning: %s", err)
		}
		if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
			return diag.Errorf("failed to update versioning: %s", err)
		}
	}

	// Update ACL entries
	if d.HasChange("acl_entry") {
		bucketName := d.Get("name").(string)
		old, new := d.GetChange("acl_entry")
		oldSet := old.(*schema.Set)
		newSet := new.(*schema.Set)

		// Revoke removed entries
		toRevoke := oldSet.Difference(newSet)
		for _, entry := range toRevoke.List() {
			entryMap := entry.(map[string]interface{})
			storageAccount := entryMap["storage_account"].(string)
			role := entryMap["role"].(string)

			activityId, err := c.ObjectStorage().ACLEntry().Revoke(ctx, bucketName, role, storageAccount)
			if err != nil {
				return diag.Errorf("failed to revoke ACL entry: %s", err)
			}
			if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
				return diag.Errorf("failed to revoke ACL entry: %s", err)
			}
		}

		// Grant new entries
		toGrant := newSet.Difference(oldSet)
		for _, entry := range toGrant.List() {
			entryMap := entry.(map[string]interface{})
			storageAccount := entryMap["storage_account"].(string)
			role := entryMap["role"].(string)

			activityId, err := c.ObjectStorage().ACLEntry().Grant(ctx, bucketName, role, storageAccount)
			if err != nil {
				return diag.Errorf("failed to grant ACL entry: %s", err)
			}
			if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
				return diag.Errorf("failed to grant ACL entry: %s", err)
			}
		}
	}

	return objectStorageBucketRead(ctx, d, meta)
}

// Reuse the verified legacy read for consent preservation on access updates.
func verifyBucketBeforeWrite(ctx context.Context, c *client.Client, d *schema.ResourceData) (*client.Bucket, error) {
	name := d.Get("name").(string)
	if name == "" || name != bucketEndpointName(d) {
		return nil, fmt.Errorf("cannot verify bucket identity: refresh the bucket name before applying changes")
	}
	if name == d.Id() {
		return nil, nil
	}
	bucket, err := readBucketByIdentity(ctx, c, d)
	if err == nil && bucket == nil {
		return nil, fmt.Errorf("cannot verify bucket %q identity before writing. Check read permissions and refresh the resource", name)
	}
	return bucket, err
}

func objectStorageBucketDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	c := getClient(meta)
	if _, err := verifyBucketBeforeWrite(ctx, c, d); err != nil {
		return diag.FromErr(err)
	}
	activityId, err := c.ObjectStorage().Bucket().Delete(ctx, d.Get("name").(string))
	if err != nil {
		return diag.Errorf("failed to delete bucket: %s", err)
	}
	if _, err := c.Activity().WaitForCompletion(ctx, activityId, getWaiterOptions(ctx)); err != nil {
		return diag.Errorf("failed to delete bucket: %s", err)
	}

	return nil
}

func hasBucketConsent(raw cty.Value) bool {
	return !bucketConsentAttribute(raw, "console_access").IsNull() || !bucketConsentAttribute(raw, "vmi_access").IsNull()
}

func bucketConsentAttribute(raw cty.Value, key string) cty.Value {
	if raw.IsNull() || !raw.Type().HasAttribute(key) {
		return cty.NullVal(cty.Bool)
	}
	return raw.GetAttr(key)
}

// Presence comes from configuration. Values come from the effective plan so
// explicit false is sent and lifecycle.ignore_changes is respected.
func configuredBucketAccess(d *schema.ResourceData) (*client.UpdateWhitelistRequest, error) {
	req := &client.UpdateWhitelistRequest{AccessType: d.Get("access_type").(string)}
	// The final plan can retain the old list or mode under ignore_changes.
	// Reject the inconsistent pair before either create or update sends it.
	if req.AccessType != "custom" && len(d.Get("whitelist").([]interface{})) > 0 {
		return nil, fmt.Errorf("whitelist must be empty when access_type is '%s'; check lifecycle.ignore_changes on whitelist and access_type", req.AccessType)
	}
	raw := d.GetRawConfig()
	for _, key := range []string{"console_access", "vmi_access"} {
		flag := bucketConsentAttribute(raw, key)
		if flag.IsNull() {
			continue
		}
		if !flag.IsKnown() {
			return nil, fmt.Errorf("%s must be known before applying bucket access", key)
		}
		value := d.Get(key).(bool)
		if key == "vmi_access" {
			req.VMIAccess = &value
		} else if req.AccessType != "public" {
			req.ConsoleAccess = &value
		} else if flag.True() {
			// Public withdraws inherited consent. Check the actual declaration
			// even if the plan has already normalized the flag to false.
			return nil, errPublicConsoleAccess
		}
	}
	return req, nil
}

func updateBucketAccess(ctx context.Context, c *client.Client, d *schema.ResourceData, live *client.Bucket) error {
	req, err := configuredBucketAccess(d)
	if err != nil {
		return err
	}
	// A consent-only edit must not overwrite client ranges that may have
	// changed since the last apply. Without a list the API keeps omitted flags.
	if d.HasChanges("access_type", "whitelist") {
		req.IPWhitelist = buildBucketIPWhitelist(d)
	}
	buckets := c.ObjectStorage().Bucket()
	// With a list the API infers omitted flags from the CIDRs. Client ranges
	// exclude service addresses, so preserve unmanaged consents from a fresh
	// read, even when Terraform was given a saved plan.
	needConsole := req.AccessType != "public" && req.ConsoleAccess == nil
	if len(req.IPWhitelist) > 0 && (needConsole || req.VMIAccess == nil) {
		if live == nil {
			live, err = readBucketByIdentity(ctx, c, d)
			if err != nil {
				return fmt.Errorf("cannot read bucket consents before sending whitelist: %w", err)
			}
		}
		if live == nil || (needConsole && live.ConsoleAccess == nil) || (req.VMIAccess == nil && live.VMIAccess == nil) {
			return fmt.Errorf("cannot preserve bucket consents: check bucket read permissions and the consoleAccess and vmiAccess fields in the API response")
		}
		if needConsole {
			req.ConsoleAccess = live.ConsoleAccess
		}
		if req.VMIAccess == nil {
			req.VMIAccess = live.VMIAccess
		}
	}
	activityID, err := buckets.UpdateWhitelist(ctx, bucketEndpointName(d), req)
	if err != nil {
		return err
	}
	_, err = c.Activity().WaitForCompletion(ctx, activityID, getWaiterOptions(ctx))
	return err
}

// buildBucketIPWhitelist maps the `whitelist` attribute to `ipWhiteList`
// entries. An empty attribute gives no entry, so no list is sent.
func buildBucketIPWhitelist(d *schema.ResourceData) []client.IPWhitelistEntry {
	var entries []client.IPWhitelistEntry
	for _, v := range d.Get("whitelist").([]interface{}) {
		entries = append(entries, client.IPWhitelistEntry{CIDR: v.(string)})
	}
	return entries
}
