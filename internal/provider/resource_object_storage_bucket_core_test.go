package provider

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Run the actual validation, planning and request builder through Terraform
// Core. Only the API is simulated. Core adjusts configuration for ignore_changes
// and plans again when terraform_data outputs become known during apply.
func TestObjectStorageBucketConsentTerraformCore(t *testing.T) {
	cli := os.Getenv("TF_ACC_TERRAFORM_PATH")
	if cli == "" {
		var err error
		cli, err = exec.LookPath("terraform")
		if err != nil {
			t.Skip("Terraform CLI unavailable")
		}
	}
	t.Setenv("TF_ACC_TERRAFORM_PATH", cli)
	t.Setenv("TF_ACC_TERRAFORM_VERSION", "")
	t.Setenv("CHECKPOINT_DISABLE", "1")

	const address = "cloudtemple_object_storage_bucket.test"
	const ignored = "lifecycle { ignore_changes = [console_access] }"
	const deferred = "terraform_data.mode.output"
	const grant = "console_access = terraform_data.grant.output"
	for _, tc := range []struct {
		name, mode, consent, lifecycle string
		replace, invalid               bool
	}{
		{"ignored omitted", `"public"`, "", ignored, false, false},
		{"ignored false", `"public"`, "console_access = false", ignored, false, false},
		{"ignored replacement", `"public"`, "", ignored, true, false},
		{"deferred public", deferred, "", "", false, false},
		{"deferred public ignored", deferred, "", ignored, false, false},
		{"explicit grant", `"public"`, "console_access = true", ignored, false, true},
		{"deferred grant", deferred, grant, "", false, true},
		{"deferred grant ignored", deferred, grant, ignored, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			factory := func() (*schema.Provider, error) {
				r := resourceBucket()
				write := func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
					req, err := configuredBucketAccess(d)
					if err != nil {
						return diag.FromErr(err)
					}
					writes.Add(1)
					if req.AccessType == "public" && req.ConsoleAccess != nil {
						return diag.Errorf("unexpected consoleAccess in public request")
					}
					d.SetId(d.Get("name").(string))
					// The initial private bucket has both consents. Public
					// access automatically withdraws only Console access.
					for key, value := range map[string]any{
						"console_access": req.AccessType != "public", "vmi_access": true, "tags": []any{},
					} {
						if err := d.Set(key, value); err != nil {
							return diag.FromErr(err)
						}
					}
					return nil
				}
				r.CreateContext, r.UpdateContext = write, write
				r.ReadContext = func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil }
				r.DeleteContext = func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
					d.SetId("")
					return nil
				}
				return &schema.Provider{ResourcesMap: map[string]*schema.Resource{"cloudtemple_object_storage_bucket": r}}, nil
			}
			config := func(name, mode, consent string) string {
				// Add these inputs only in the second step so their outputs
				// are genuinely unknown when the public transition is planned.
				var inputs string
				if mode == deferred {
					inputs += `resource "terraform_data" "mode" { input = "public" }` + "\n"
				}
				if consent == grant {
					inputs += `resource "terraform_data" "grant" { input = true }` + "\n"
				}
				// Core keeps ignored fields at their old value for downstream
				// plans. Exercise the direct consumer on the unmanaged path.
				consumer := ""
				if tc.lifecycle == "" {
					consumer = `
resource "terraform_data" "consumer" {
  input = cloudtemple_object_storage_bucket.test.console_access
}
output "console" { value = tostring(terraform_data.consumer.output) }`
				}
				return inputs + fmt.Sprintf(`resource "cloudtemple_object_storage_bucket" "test" {
  name = %q
  access_type = %s
  %s
  %s
}
`, name, mode, consent, tc.lifecycle) + consumer
			}
			name := "bucket-1"
			if tc.replace {
				name = "bucket-2"
			}
			initial := config("bucket-1", `"private"`, "")
			steps := []resource.TestStep{
				{Config: initial, Check: resource.TestCheckResourceAttr(address, "console_access", "true")},
				{Config: config(name, tc.mode, tc.consent)},
			}
			if tc.invalid {
				steps[1].ExpectError = regexp.MustCompile("console_access cannot be true")
				// Restore a valid configuration for SDK cleanup.
				steps = append(steps, resource.TestStep{Config: initial, PlanOnly: true, ExpectNonEmptyPlan: tc.mode == deferred})
			} else {
				checks := []resource.TestCheckFunc{
					resource.TestCheckResourceAttr(address, "id", name),
					resource.TestCheckResourceAttr(address, "access_type", "public"),
					resource.TestCheckResourceAttr(address, "console_access", "false"),
					resource.TestCheckResourceAttr(address, "vmi_access", "true"),
				}
				if tc.lifecycle == "" {
					checks = append(checks, resource.TestCheckOutput("console", "false"))
				}
				steps[1].Check = resource.ComposeTestCheckFunc(checks...)
			}
			resource.UnitTest(t, resource.TestCase{
				ProviderFactories: map[string]func() (*schema.Provider, error){"cloudtemple": factory},
				Steps:             steps,
			})
			if tc.invalid && writes.Load() != 1 {
				t.Errorf("expected only the initial private write, got %d writes", writes.Load())
			}
		})
	}
}
