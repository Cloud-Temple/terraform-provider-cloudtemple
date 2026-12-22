package provider

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Terraform Core adjusts the plan for ignore_changes but still supplies the
// original declaration to Apply. Use the actual VMware update with a fake API.
func TestVMwareIgnoredHotFlagsTerraformCore(t *testing.T) {
	if os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		cli, err := exec.LookPath("terraform")
		if err != nil {
			t.Skip("Terraform CLI unavailable")
		}
		t.Setenv("TF_ACC_TERRAFORM_PATH", cli)
	}
	t.Setenv("TF_ACC_TERRAFORM_VERSION", "")
	t.Setenv("CHECKPOINT_DISABLE", "1")
	const address = "cloudtemple_compute_virtual_machine.test"
	a := &memoryLimitAPI{outcome: "rename", limit: g4, reservation: g1}
	c := a.client(t)
	factory := func() (*schema.Provider, error) {
		r := resourceVirtualMachine()
		r.CreateWithoutTimeout = func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			d.SetId("vm-1")
			for key, attr := range r.Schema {
				if attr.Computed {
					if err := d.Set(key, d.Get(key)); err != nil {
						return diag.FromErr(err)
					}
				}
			}
			return nil
		}
		r.ReadContext = func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil }
		r.UpdateContext = func(ctx context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			return computeVirtualMachineUpdate(ctx, d, c)
		}
		r.DeleteContext = func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics { d.SetId(""); return nil }
		return &schema.Provider{ResourcesMap: map[string]*schema.Resource{"cloudtemple_compute_virtual_machine": r}}, nil
	}
	config := func(name string, flags, allowRestart bool, allocation string) string {
		return fmt.Sprintf(`resource "cloudtemple_compute_virtual_machine" "test" {
  name = %q
  datacenter_id = "11111111-1111-1111-1111-111111111111"
  host_cluster_id = "22222222-2222-2222-2222-222222222222"
  guest_operating_system_moref = "ubuntu64Guest"
  memory = 2147483648
  cpu = 2
  %[4]s
  num_cores_per_socket = 1
  power_state = "on"
  allow_vm_restart = %[3]t
  memory_hot_add_enabled = %[2]t
  cpu_hot_add_enabled = %[2]t
  cpu_hot_remove_enabled = %[2]t
  lifecycle {
    ignore_changes = [memory_hot_add_enabled, cpu_hot_add_enabled, cpu_hot_remove_enabled]
  }
}`, name, flags, allowRestart, allocation)
	}
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){"cloudtemple": factory},
		Steps: []resource.TestStep{
			{Config: config("vm", false, true, "")},
			{Config: config("new-name", true, true, ""), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(address, "name", "new-name"),
				resource.TestCheckResourceAttr(address, "memory_hot_add_enabled", "false"),
				resource.TestCheckResourceAttr(address, "cpu_hot_add_enabled", "false"),
				resource.TestCheckResourceAttr(address, "cpu_hot_remove_enabled", "false"),
			)},
			{
				PreConfig: func() {
					if a.renames != 1 || a.powers != 0 || len(a.patches) != 0 {
						t.Fatalf("expected only a rename: renames=%d powers=%d patches=%v", a.renames, a.powers, a.patches)
					}
				},
				// SDKv2 may suppress null-to-zero as a standalone diff. Changing
				// restart permission ensures Apply runs with the explicit zero.
				Config: config("new-name", true, false, "memory_reservation = 0"),
			},
		},
	})
	if a.renames != 1 || a.powers != 0 || len(a.patches) != 1 || a.patches[0]["memoryReservation"] != float64(0) {
		t.Fatalf("expected an explicit reservation reset only: renames=%d powers=%d patches=%v", a.renames, a.powers, a.patches)
	}
}
