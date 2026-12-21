package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func openIaasSizingConfig() map[string]interface{} {
	return map[string]interface{}{
		"name": "sizing-test", "template_id": "11111111-1111-4111-8111-111111111111",
		"power_state": "off", "cpu": 4, "memory": 1024, "num_cores_per_socket": 2,
	}
}

func TestOpenIaasSizingMinimums(t *testing.T) {
	for _, field := range []string{"cpu", "memory", "num_cores_per_socket"} {
		for _, value := range []int{-1, 0, 1, 4} {
			t.Run(fmt.Sprintf("%s/%d", field, value), func(t *testing.T) {
				config := openIaasSizingConfig()
				config[field] = value
				diags := resourceOpenIaasVirtualMachine().Validate(terraform.NewResourceConfigRaw(config))
				if value >= 1 {
					if diags.HasError() {
						t.Fatalf("valid boundary rejected: %v", diags)
					}
					return
				}
				want := fmt.Sprintf("expected %s to be at least (1), got %d", field, value)
				if len(diags) != 1 || diags[0].Summary != want {
					t.Fatalf("diagnostics = %v; want %q", diags, want)
				}
			})
		}
	}
}

func TestOpenIaasSizingTopologyPlan(t *testing.T) {
	for _, lifecycle := range []string{"create", "update", "replacement", "replacement-create"} {
		for _, tc := range []struct {
			name         string
			cpu, cores   int
			omitCores    bool
			unknownCPU   bool
			unknownCores bool
			wantError    bool
		}{
			{name: "nonmultiple", cpu: 3, cores: 2, wantError: true},
			{name: "cores exceed cpu", cpu: 2, cores: 4, wantError: true},
			{name: "core-only change", cpu: 4, cores: 3, wantError: true},
			{name: "valid", cpu: 4, cores: 2},
			{name: "minimum", cpu: 1, cores: 1},
			{name: "omitted cores", cpu: 3, omitCores: true},
			{name: "unknown cpu", cores: 2, unknownCPU: true},
			{name: "unknown cores", cpu: 3, unknownCores: true},
			{name: "both unknown", unknownCPU: true, unknownCores: true},
			// These invalid minima are rejected by Resource.Validate. The diff
			// hook must not panic (especially modulo zero) when tested alone.
			{name: "zero cores", cpu: 3, cores: 0},
			{name: "negative cores", cpu: 3, cores: -2},
			{name: "zero cpu", cpu: 0, cores: 2},
		} {
			t.Run(lifecycle+"/"+tc.name, func(t *testing.T) {
				res := resourceOpenIaasVirtualMachine()
				ty := res.CoreConfigSchema().ImpliedType()
				doc := openIaasSizingConfig()
				doc["cpu"], doc["num_cores_per_socket"] = tc.cpu, tc.cores
				if tc.omitCores {
					delete(doc, "num_cores_per_socket")
				}
				config := ctyFromJSON(t, ty, doc)
				values := config.AsValueMap()
				if tc.unknownCPU {
					values["cpu"] = cty.UnknownVal(cty.Number)
				}
				if tc.unknownCores {
					values["num_cores_per_socket"] = cty.UnknownVal(cty.Number)
				}
				config = cty.ObjectVal(values)
				prior := cty.NullVal(ty)
				if lifecycle == "update" || lifecycle == "replacement" {
					old := openIaasSizingConfig()
					old["id"] = "vm-sizing-test"
					if lifecycle == "replacement" {
						old["template_id"] = "22222222-2222-4222-8222-222222222222"
					}
					prior = ctyFromJSON(t, ty, old)
				}
				diff, err := planResource(t, res, prior, config)
				if lifecycle == "replacement" {
					if err != nil || diff == nil || !diff.RequiresNew() {
						t.Fatalf("first replacement pass must defer topology validation: diff=%v err=%v", diff, err)
					}
				} else if tc.wantError && lifecycle != "update" {
					want := fmt.Sprintf("cpu (%d) must be a multiple of num_cores_per_socket (%d)", tc.cpu, tc.cores)
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("plan error = %v; want %q", err, want)
					}
				} else if err != nil {
					t.Fatalf("unexpected plan error: %v", err)
				}
			})
		}
	}
}

// Existing-ID plans can be Core-requested replacements, so even unchanged
// invalid pairs are validated at the original-config RPC, not in SimpleDiff.
func TestOpenIaasSizingTopologyExistingPlanDefers(t *testing.T) {
	res := resourceOpenIaasVirtualMachine()
	ty := res.CoreConfigSchema().ImpliedType()
	doc := openIaasSizingConfig()
	doc["cpu"] = 3
	config := ctyFromJSON(t, ty, doc)
	doc["id"] = "vm-sizing-test"
	prior := ctyFromJSON(t, ty, doc)
	if _, err := planResource(t, res, prior, config); err != nil {
		t.Fatalf("existing-ID plan must defer effective topology checks: %v", err)
	}
}
