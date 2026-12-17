package provider

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestOpenIaasSizingIgnoredTopologyReplacement(t *testing.T) {
	for _, trigger := range []string{"template_id", "marketplace_item_id", "storage_repository_id", "cloud_init"} {
		for _, cores := range []interface{}{1, nil, 4} {
			t.Run(fmt.Sprintf("%s/cores=%v", trigger, cores), func(t *testing.T) {
				r := resourceOpenIaasVirtualMachine()
				ty := r.CoreConfigSchema().ImpliedType()
				old := openIaasSizingConfig()
				old["id"], old["num_cores_per_socket"] = "vm-sizing-test", 4
				if trigger == "marketplace_item_id" || trigger == "storage_repository_id" {
					delete(old, "template_id")
					old["marketplace_item_id"] = "11111111-1111-4111-8111-111111111111"
					old["storage_repository_id"] = "22222222-2222-4222-8222-222222222222"
				}
				prior := ctyFromJSON(t, ty, old)
				doc := make(map[string]interface{}, len(old))
				for k, v := range old {
					if k != "id" {
						doc[k] = v
					}
				}
				doc["cpu"], doc["num_cores_per_socket"] = 2, cores
				if trigger == "cloud_init" {
					doc[trigger] = map[string]interface{}{"cloud_config": "#cloud-config\nhostname: replacement\n"}
				} else {
					doc[trigger] = "33333333-3333-4333-8333-333333333333"
				}
				if diags := r.Validate(terraform.NewResourceConfigRaw(doc)); diags.HasError() {
					t.Fatalf("invalid test configuration: %v", diags)
				}
				original := ctyFromJSON(t, ty, doc)
				// Core applies ignore_changes to CONFIG as well as the proposed
				// plan on its first call. Keeping RawConfig original missed #569.
				effective := original.AsValueMap()
				effective["num_cores_per_socket"] = prior.GetAttr("num_cores_per_socket")
				diff, err := planResource(t, r, prior, cty.ObjectVal(effective))
				if err != nil || diff == nil || !diff.RequiresNew() {
					t.Fatalf("intermediate 2/4 topology must permit replacement: diff=%v err=%v", diff, err)
				}
				// Core then discards ignore_changes and plans the creation with
				// the original configuration against null prior state.
				_, err = planResource(t, r, cty.NullVal(ty), original)
				if cores == 4 {
					if err == nil || !strings.Contains(err.Error(), "cpu (2) must be a multiple of num_cores_per_socket (4)") {
						t.Fatalf("invalid replacement creation must fail: %v", err)
					}
				} else if err != nil {
					t.Fatalf("valid replacement creation rejected: %v", err)
				}
			})
		}
	}
}

// TestOpenIaasSizingTerraformCore runs the REAL schema and CustomizeDiff through
// Terraform Core's ignore_changes and replacement planning. Only CRUD is faked;
// there is no provider configuration, cloud client, or infrastructure I/O.
// The protocol-shaped tests above always run, even without an installed CLI.
func TestOpenIaasSizingTerraformCore(t *testing.T) {
	cli, err := exec.LookPath("terraform")
	if err != nil {
		t.Skip("Terraform CLI is not installed; protocol-shaped regression tests still run")
	}
	t.Setenv("TF_ACC_TERRAFORM_PATH", cli)
	t.Setenv("TF_ACC_TERRAFORM_VERSION", "")
	for _, tc := range []struct {
		name, cores, ignored, wantError, wantCreateCores string
	}{
		{"explicit replacement", "num_cores_per_socket = 1", "num_cores_per_socket", "", "1"},
		{"omitted replacement", "", "num_cores_per_socket", "", "null"},
		{"invalid replacement", "num_cores_per_socket = 4", "num_cores_per_socket", "cpu \\(2\\) must be a multiple of num_cores_per_socket \\(4\\)", "4"},
		{"ignored replacement trigger", "num_cores_per_socket = 1", "num_cores_per_socket, template_id", "cpu \\(2\\) must be a multiple of num_cores_per_socket \\(4\\)", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var observed []string
			factory := func() (*schema.Provider, error) {
				r := resourceOpenIaasVirtualMachine()
				validate := r.CustomizeDiff
				r.CustomizeDiff = func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
					if d.Get("cpu").(int) == 2 {
						cores := d.GetRawConfig().GetAttr("num_cores_per_socket")
						value := "null"
						if !cores.IsKnown() {
							value = "unknown"
						} else if !cores.IsNull() {
							value = cores.AsBigFloat().String()
						}
						mu.Lock()
						observed = append(observed, fmt.Sprintf("existing=%t cores=%s", d.Id() != "", value))
						mu.Unlock()
					}
					return validate(ctx, d, meta)
				}
				r.CreateContext = func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
					d.SetId("vm-sizing-test")
					// Materialize computed collections so the fake initial apply
					// converges before testing the replacement plan.
					for name, attr := range r.Schema {
						if attr.Computed {
							if err := d.Set(name, d.Get(name)); err != nil {
								return diag.FromErr(err)
							}
						}
					}
					return nil
				}
				r.ReadContext = func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics { return nil }
				r.UpdateContext = func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics { return nil }
				r.DeleteContext = func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
					d.SetId("")
					return nil
				}
				return &schema.Provider{ResourcesMap: map[string]*schema.Resource{
					"cloudtemple_compute_iaas_opensource_virtual_machine": r,
				}}, nil
			}
			config := func(template string, cpu int, cores, ignored string) string {
				return fmt.Sprintf(`resource "cloudtemple_compute_iaas_opensource_virtual_machine" "test" {
  name = "sizing-test"
  template_id = %q
  cpu = %d
  memory = 1024
  power_state = "off"
  %s
  lifecycle { ignore_changes = [%s] }
}`, template, cpu, cores, ignored)
			}
			step := resource.TestStep{
				Config:   config("22222222-2222-4222-8222-222222222222", 2, tc.cores, tc.ignored),
				PlanOnly: true, ExpectNonEmptyPlan: true,
			}
			if tc.wantError != "" {
				step.ExpectError = regexp.MustCompile(tc.wantError)
			}
			const address = "cloudtemple_compute_iaas_opensource_virtual_machine.test"
			resource.UnitTest(t, resource.TestCase{
				ProviderFactories: map[string]func() (*schema.Provider, error){"cloudtemple": factory},
				Steps: []resource.TestStep{
					{Config: config("11111111-1111-4111-8111-111111111111", 4, "num_cores_per_socket = 4", tc.ignored),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "cpu", "4"),
							resource.TestCheckResourceAttr(address, "num_cores_per_socket", "4"),
							resource.TestCheckResourceAttr(address, "id", "vm-sizing-test"),
						)},
					step,
				},
			})
			mu.Lock()
			defer mu.Unlock()
			calls := strings.Join(observed, "\n")
			first := strings.Index(calls, "existing=true cores=4")
			if first < 0 {
				t.Fatalf("Core never passed the ignored prior topology in raw configuration: %s", calls)
			}
			if tc.wantCreateCores != "" {
				second := strings.Index(calls, "existing=false cores="+tc.wantCreateCores)
				if second <= first {
					t.Fatalf("Core did not replan creation with original configuration after the intermediate pass: %s", calls)
				}
			}
		})
	}
}
