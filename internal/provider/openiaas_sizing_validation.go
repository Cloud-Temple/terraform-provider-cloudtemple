package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// openIaasSizingDiff validates explicit topology without turning an inherited
// Optional+Computed value into configuration intent. Dynamic host limits and
// omitted/unknown topology remain the backend's responsibility (#542).
func openIaasSizingDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	raw := d.GetRawConfig()
	if raw.IsNull() || !raw.IsKnown() || !raw.Type().IsObjectType() || !raw.Type().HasAttribute("num_cores_per_socket") {
		return nil
	}
	coresConfig := raw.GetAttr("num_cores_per_socket")
	if coresConfig.IsNull() || !coresConfig.IsKnown() || !d.NewValueKnown("cpu") || !d.NewValueKnown("num_cores_per_socket") {
		return nil
	}
	cpu := d.Get("cpu").(int)
	cores := d.Get("num_cores_per_socket").(int)
	// Individual schema validators own the minima. Keep this hook safe when
	// invoked independently of configuration validation, including cores == 0.
	if cpu > 0 && cores > 0 && cpu%cores != 0 {
		return fmt.Errorf("cpu (%d) must be a multiple of num_cores_per_socket (%d)", cpu, cores)
	}
	return nil
}
