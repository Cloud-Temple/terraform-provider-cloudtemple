package provider

import (
	"context"
	"fmt"
	"math/big"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// ValidateResourceTypeConfig receives the declared configuration before Core
// applies ignore_changes. ResourceDiff.GetRawConfig does not have that guarantee.
func validateOpenIaasSizingConfig(_ context.Context, req schema.ValidateResourceConfigFuncRequest, resp *schema.ValidateResourceConfigFuncResponse) {
	resp.Diagnostics = append(resp.Diagnostics, diag.FromErr(openIaasSizingConfigError(req.RawConfig))...)
}

func openIaasSizingConfigError(raw cty.Value) error {
	if raw.IsNull() || !raw.IsKnown() || !raw.Type().IsObjectType() {
		return nil
	}
	values := [2]int{}
	for i, name := range []string{"cpu", "num_cores_per_socket"} {
		if !raw.Type().HasAttribute(name) {
			return nil
		}
		v := raw.GetAttr(name)
		if v.IsNull() || !v.IsKnown() || !v.Type().Equals(cty.Number) {
			return nil
		}
		n, accuracy := v.AsBigFloat().Int64()
		// Schema validation owns fractional/out-of-range integers and minima.
		// Do not truncate numbers or narrow them to a platform int unchecked.
		if accuracy != big.Exact || int64(int(n)) != n {
			return nil
		}
		values[i] = int(n)
	}
	return openIaasTopologyError(values[0], values[1])
}

func openIaasTopologyError(cpu, cores int) error {
	if cpu > 0 && cores > 0 && cpu%cores != 0 {
		return fmt.Errorf("cpu (%d) must be a multiple of num_cores_per_socket (%d)", cpu, cores)
	}
	return nil
}

// Existing-ID plans may be intermediate replacement plans even without a
// ForceNew change (-replace and replace_triggered_by are Core decisions). Their
// effective topology cannot safely be rejected here. Validate resolved creation
// inputs only; effective update topology remains authoritative at the API.
func openIaasSizingDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() != "" {
		return nil
	}
	raw := d.GetRawConfig()
	if raw.IsNull() || !raw.IsKnown() || !raw.Type().IsObjectType() || !raw.Type().HasAttribute("num_cores_per_socket") {
		return nil
	}
	if raw.GetAttr("num_cores_per_socket").IsNull() || !d.NewValueKnown("cpu") || !d.NewValueKnown("num_cores_per_socket") {
		return nil
	}
	return openIaasTopologyError(d.Get("cpu").(int), d.Get("num_cores_per_socket").(int))
}
