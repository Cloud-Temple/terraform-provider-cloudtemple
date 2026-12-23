package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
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
	configuredCLI := os.Getenv("TF_ACC_TERRAFORM_PATH")
	name := configuredCLI
	if name == "" {
		name = "terraform"
	}
	cli, err := exec.LookPath(name)
	if err != nil {
		if configuredCLI == "" {
			t.Skip("Terraform CLI is not installed; protocol-shaped regression tests still run")
		}
		t.Fatal(err)
	}
	t.Setenv("TF_ACC_TERRAFORM_PATH", cli)
	t.Setenv("TF_ACC_TERRAFORM_VERSION", "")
	t.Setenv("TF_CLI_ARGS_plan", "")
	t.Setenv("CHECKPOINT_DISABLE", "1")
	versionOutput, err := exec.Command(cli, "version", "-json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var version struct {
		Version string `json:"terraform_version"`
	}
	if err := json.Unmarshal(versionOutput, &version); err != nil {
		t.Fatal(err)
	}
	t.Logf("Terraform CLI: %s", version.Version)
	for _, tc := range []struct {
		name, trigger, ignored  string
		cpu, cores, priorCores  int
		wantError, wantCreation bool
	}{
		{name: "rename with ignored cores", trigger: "rename", cpu: 4, cores: 4, priorCores: 2, ignored: "num_cores_per_socket, secure_boot, boot_firmware"},
		{name: "explicit template replacement", trigger: "template", cores: 1, wantCreation: true},
		{name: "omitted template replacement", trigger: "template", wantCreation: true},
		{name: "invalid declared replacement", trigger: "template", cores: 4, wantError: true},
		{name: "ignored replacement trigger", trigger: "template", cores: 1, ignored: "num_cores_per_socket, template_id"},
		{name: "explicit forced replacement", trigger: "replace", cores: 1, wantCreation: true},
		{name: "omitted forced replacement", trigger: "replace", wantCreation: true},
		{name: "explicit triggered replacement", trigger: "triggered", cores: 1, wantCreation: true},
		{name: "omitted triggered replacement", trigger: "triggered", wantCreation: true},
		// Effective 4/2 is valid, but the original declared 4/3 is not.
		// This distinguishes original-config validation from adjusted-plan validation.
		{name: "invalid declared pair despite valid effective pair", cpu: 4, cores: 3, priorCores: 2, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.cpu == 0 {
				tc.cpu = 2
			}
			if tc.priorCores == 0 {
				tc.priorCores = 4
			}
			if tc.ignored == "" {
				tc.ignored = "num_cores_per_socket"
			}
			var mu sync.Mutex
			var observed, checked []string
			record := func(kind string, raw cty.Value) {
				value := "null"
				cores := raw.GetAttr("num_cores_per_socket")
				if !cores.IsKnown() {
					value = "unknown"
				} else if !cores.IsNull() {
					value = cores.AsBigFloat().String()
				}
				mu.Lock()
				observed = append(observed, fmt.Sprintf("%s cpu=%s cores=%s", kind, raw.GetAttr("cpu").AsBigFloat().String(), value))
				mu.Unlock()
			}
			factory := func() (*schema.Provider, error) {
				r := resourceOpenIaasVirtualMachine()
				r.ValidateRawResourceConfigFuncs = append([]schema.ValidateRawResourceConfigFunc{
					func(_ context.Context, req schema.ValidateResourceConfigFuncRequest, _ *schema.ValidateResourceConfigFuncResponse) {
						record("validate", req.RawConfig)
					},
				}, r.ValidateRawResourceConfigFuncs...)
				validate := r.CustomizeDiff
				r.CustomizeDiff = func(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
					record(fmt.Sprintf("plan existing=%t", d.Id() != ""), d.GetRawConfig())
					return validate(ctx, d, meta)
				}
				r.CreateContext = func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
					d.SetId("vm-sizing-test")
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
				r.UpdateContext = func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
					live := &client.OpenIaaSVirtualMachine{Name: "sizing-test", CPU: 4, Memory: 1024, NumCoresPerSocket: tc.priorCores, BootFirmware: "bios"}
					desired := openIaasVMDesiredPropertiesFromResourceData(d)
					patch, changed, reboot := buildOpenIaasVMPropertiesPatch(live, desired)
					changed, reboot = forceOpenIaasSizingReassert(patch, desired, openIaasVMForcedFields(d), changed, reboot)
					if !changed || patch.Name != "renamed" || patch.NumCoresPerSocket != 0 || reboot {
						return diag.Errorf("rename must leave ignored topology alone: name=%q cores=%d reboot=%t", patch.Name, patch.NumCoresPerSocket, reboot)
					}
					if patch.SecureBoot != nil || patch.BootFirmware != "" {
						return diag.Errorf("rename changed ignored boot settings: firmware=%q secureBoot present=%t", patch.BootFirmware, patch.SecureBoot != nil)
					}
					record("apply", d.GetRawConfig())
					return nil
				}
				r.DeleteContext = func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
					d.SetId("")
					return nil
				}
				return &schema.Provider{ResourcesMap: map[string]*schema.Resource{
					"cloudtemple_compute_iaas_opensource_virtual_machine": r,
				}}, nil
			}
			config := func(initial bool) string {
				template := "11111111-1111-4111-8111-111111111111"
				cpu, cores, rotate := tc.cpu, tc.cores, 1
				if initial {
					cpu, cores, rotate = 4, tc.priorCores, 0
				} else if tc.trigger == "template" {
					template = "22222222-2222-4222-8222-222222222222"
				}
				coreConfig, extra, trigger := "", "", ""
				if cores != 0 {
					coreConfig = fmt.Sprintf("num_cores_per_socket = %d", cores)
				}
				if tc.trigger == "rename" {
					if initial {
						coreConfig += `
  boot_firmware = "bios"
  secure_boot = false`
					} else {
						coreConfig += `
  boot_firmware = "uefi"
  secure_boot = true`
					}
				}
				if tc.trigger == "triggered" {
					extra = fmt.Sprintf("resource \"terraform_data\" \"rotate\" { input = %d }\n", rotate)
					trigger = "replace_triggered_by = [terraform_data.rotate]"
				}
				return extra + fmt.Sprintf(`resource "cloudtemple_compute_iaas_opensource_virtual_machine" "test" {
  name = "sizing-test"
  template_id = %q
  cpu = %d
  memory = 1024
  power_state = "off"
  %s
  lifecycle {
    ignore_changes = [%s]
    %s
  }
}`, template, cpu, coreConfig, tc.ignored, trigger)
			}
			const address = "cloudtemple_compute_iaas_opensource_virtual_machine.test"
			step := resource.TestStep{
				Config: config(false), PlanOnly: true, ExpectNonEmptyPlan: !tc.wantError,
				PreConfig: func() {
					mu.Lock()
					observed = nil
					mu.Unlock()
					if tc.trigger == "replace" {
						t.Setenv("TF_CLI_ARGS_plan", "-replace="+address)
					}
				},
			}
			if tc.trigger == "rename" {
				step.Config = strings.Replace(step.Config, "sizing-test", "renamed", 1)
				step.PlanOnly, step.ExpectNonEmptyPlan = false, false
				step.Check = resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(address, "name", "renamed"), resource.TestCheckResourceAttr(address, "num_cores_per_socket", "2"))
			}
			if tc.wantError {
				step.ExpectError = regexp.MustCompile(regexp.QuoteMeta(fmt.Sprintf("cpu (%d) must be a multiple of num_cores_per_socket (%d)", tc.cpu, tc.cores)))
			}
			resource.UnitTest(t, resource.TestCase{
				ProviderFactories: map[string]func() (*schema.Provider, error){"cloudtemple": factory},
				Steps: []resource.TestStep{
					{Config: config(true), Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(address, "cpu", "4"),
						resource.TestCheckResourceAttr(address, "num_cores_per_socket", fmt.Sprint(tc.priorCores)),
						resource.TestCheckResourceAttr(address, "id", "vm-sizing-test"),
					)},
					step,
					// Capture only the tested step and reset plan flags BEFORE SDK cleanup.
					{Config: config(true), PlanOnly: true, ExpectNonEmptyPlan: tc.trigger == "rename", PreConfig: func() {
						mu.Lock()
						checked = append([]string(nil), observed...)
						mu.Unlock()
						t.Setenv("TF_CLI_ARGS_plan", "")
					}},
				},
			})
			calls := strings.Join(checked, "\n")
			if tc.trigger == "rename" && !strings.Contains(calls, "apply cpu=4") {
				t.Fatalf("rename did not reach apply: %s", calls)
			}
			originalCores := "null"
			if tc.cores != 0 {
				originalCores = fmt.Sprint(tc.cores)
			}
			validation := strings.Index(calls, fmt.Sprintf("validate cpu=%d cores=%s", tc.cpu, originalCores))
			if validation < 0 {
				t.Fatalf("Core never validated original configuration: %s", calls)
			}
			if tc.wantError {
				if strings.Contains(calls, "plan existing=") {
					t.Fatalf("invalid declared configuration reached planning: %s", calls)
				}
				return
			}
			first := strings.Index(calls, fmt.Sprintf("plan existing=true cpu=%d cores=%d", tc.cpu, tc.priorCores))
			if first <= validation {
				t.Fatalf("Core did not plan adjusted configuration after validation: %s", calls)
			}
			second := strings.Index(calls, fmt.Sprintf("plan existing=false cpu=%d cores=%s", tc.cpu, originalCores))
			if tc.wantCreation && second <= first {
				t.Fatalf("target VM was not replanned for replacement creation: %s", calls)
			}
			if !tc.wantCreation && second >= 0 {
				t.Fatalf("in-place update unexpectedly replanned as creation: %s", calls)
			}
		})
	}
}
