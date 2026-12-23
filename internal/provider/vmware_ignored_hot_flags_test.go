package provider

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func requireComputeTerraformCLI(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		cli, err := exec.LookPath("terraform")
		if err != nil {
			t.Skip("Terraform CLI unavailable")
		}
		t.Setenv("TF_ACC_TERRAFORM_PATH", cli)
	}
	t.Setenv("TF_ACC_TERRAFORM_VERSION", "")
	t.Setenv("CHECKPOINT_DISABLE", "1")
}

func vmwareSizingTestFactory(t *testing.T, a *memoryLimitAPI) func() (*schema.Provider, error) {
	t.Helper()
	requireComputeTerraformCLI(t)
	c := a.client(t)
	return func() (*schema.Provider, error) {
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
}

// Terraform Core adjusts the plan for ignore_changes but still supplies the
// original declaration to Apply. Use the actual VMware update with a fake API.
func TestVMwareIgnoredHotFlagsTerraformCore(t *testing.T) {
	const address = "cloudtemple_compute_virtual_machine.test"
	a := &memoryLimitAPI{outcome: "rename", limit: g4, reservation: g1}
	factory := vmwareSizingTestFactory(t, a)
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

// A memory increase sends a sizing PATCH even when the boot block is ignored.
// The BIOS setup flag in particular must not be rearmed on every resize.
func TestVMwareIgnoredBootOptionsTerraformCore(t *testing.T) {
	a := &memoryLimitAPI{memory: g2, limit: g4, hotAdd: true, bootOptions: &client.VirtualMachineBootOptions{Firmware: "bios", BootRetryDelay: 10}}
	config := func(memory int, firmware string, enabled bool, delay int) string {
		return fmt.Sprintf(`resource "cloudtemple_compute_virtual_machine" "test" {
  name = "vm"
  datacenter_id = "11111111-1111-1111-1111-111111111111"
  host_cluster_id = "22222222-2222-2222-2222-222222222222"
  guest_operating_system_moref = "ubuntu64Guest"
  memory = %d
  cpu = 2
  num_cores_per_socket = 1
  memory_hot_add_enabled = true
  power_state = "on"
  boot_options {
    firmware = %q
    enter_bios_setup = %[3]t
    efi_secure_boot_enabled = %[3]t
    boot_retry_enabled = %[3]t
    boot_delay = %[4]d
    boot_retry_delay = %[5]d
  }
  lifecycle {
    ignore_changes = [boot_options]
  }
}`, memory, firmware, enabled, delay, 10+delay)
	}
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){"cloudtemple": vmwareSizingTestFactory(t, a)},
		Steps: []resource.TestStep{
			{Config: config(g2, "bios", false, 0)},
			{Config: config(g4, "efi", true, 100)},
		},
	})
	if len(a.patches) != 1 || a.patches[0]["ram"] != float64(g4) || a.powers != 0 {
		t.Fatalf("expected one hot resize: %v powers=%d", a.patches, a.powers)
	}
	opts, _ := a.patches[0]["bootOptions"].(map[string]any)
	if opts["firmware"] != "bios" || opts["enterBIOSSetup"] != false || opts["efiSecureBootEnabled"] != false || opts["bootRetryEnabled"] != false || opts["bootDelay"] != float64(0) || opts["bootRetryDelay"] != float64(10) {
		t.Fatalf("ignored boot settings differ from plan: %v", opts)
	}
}
