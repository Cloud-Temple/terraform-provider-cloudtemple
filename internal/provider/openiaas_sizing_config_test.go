package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func validateOpenIaasSizingRPC(t *testing.T, r *schema.Resource, raw cty.Value) []*tfprotov5.Diagnostic {
	t.Helper()
	const name = "cloudtemple_compute_iaas_opensource_virtual_machine"
	server := schema.NewGRPCProviderServer(&schema.Provider{ResourcesMap: map[string]*schema.Resource{name: r}})
	packed, err := msgpack.Marshal(raw, r.CoreConfigSchema().ImpliedType())
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.ValidateResourceTypeConfig(context.Background(), &tfprotov5.ValidateResourceTypeConfigRequest{
		TypeName: name, Config: &tfprotov5.DynamicValue{MsgPack: packed},
	})
	if err != nil {
		t.Fatal(err)
	}
	return response.Diagnostics
}

// Resource.Validate does not call ValidateRawResourceConfigFuncs. Exercise the
// real protocol boundary so removing registration cannot silently pass tests.
func TestOpenIaasSizingConfigRPC(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cpu, cores cty.Value
		want       string
	}{
		{"nonmultiple", cty.NumberIntVal(3), cty.NumberIntVal(2), "cpu (3) must be a multiple of num_cores_per_socket (2)"},
		{"cores exceed cpu", cty.NumberIntVal(2), cty.NumberIntVal(4), "cpu (2) must be a multiple of num_cores_per_socket (4)"},
		{"valid", cty.NumberIntVal(4), cty.NumberIntVal(2), ""},
		{"minimum", cty.NumberIntVal(1), cty.NumberIntVal(1), ""},
		{"omitted cores", cty.NumberIntVal(3), cty.NullVal(cty.Number), ""},
		{"unknown cpu", cty.UnknownVal(cty.Number), cty.NumberIntVal(2), ""},
		{"unknown cores", cty.NumberIntVal(3), cty.UnknownVal(cty.Number), ""},
		{"both unknown", cty.UnknownVal(cty.Number), cty.UnknownVal(cty.Number), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := resourceOpenIaasVirtualMachine()
			raw := ctyFromJSON(t, r.CoreConfigSchema().ImpliedType(), openIaasSizingConfig()).AsValueMap()
			raw["cpu"], raw["num_cores_per_socket"] = tc.cpu, tc.cores
			diags := validateOpenIaasSizingRPC(t, r, cty.ObjectVal(raw))
			if tc.want == "" {
				if len(diags) != 0 {
					t.Fatalf("unexpected diagnostics: %v", diags)
				}
			} else if len(diags) != 1 || diags[0].Severity != tfprotov5.DiagnosticSeverityError || diags[0].Summary != tc.want {
				t.Fatalf("diagnostics = %v; want %q", diags, tc.want)
			}
		})
	}
}

func TestOpenIaasSizingConfigDefensiveValues(t *testing.T) {
	ty := cty.Object(map[string]cty.Type{"cpu": cty.Number, "num_cores_per_socket": cty.Number})
	for _, raw := range []cty.Value{cty.NullVal(ty), cty.UnknownVal(ty), cty.StringVal("invalid"), cty.EmptyObjectVal,
		cty.ObjectVal(map[string]cty.Value{"cpu": cty.NumberIntVal(3)})} {
		if err := openIaasSizingConfigError(raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, field := range []string{"cpu", "num_cores_per_socket"} {
		for _, value := range []cty.Value{
			cty.NullVal(cty.Number), cty.UnknownVal(cty.Number), cty.StringVal("2"), cty.BoolVal(true),
			cty.MustParseNumberVal("1.5"), cty.NumberIntVal(0), cty.NumberIntVal(-3),
			cty.MustParseNumberVal("9223372036854775808"), cty.MustParseNumberVal("-9223372036854775809"),
		} {
			raw := map[string]cty.Value{"cpu": cty.NumberIntVal(3), "num_cores_per_socket": cty.NumberIntVal(2)}
			raw[field] = value
			if err := openIaasSizingConfigError(cty.ObjectVal(raw)); err != nil {
				t.Fatalf("schema/unknown value must not be coerced into a topology: %s=%s: %v", field, value.GoString(), err)
			}
		}
	}
	// Unrelated unknown values do not suppress a known invalid pair.
	raw := cty.ObjectVal(map[string]cty.Value{"cpu": cty.NumberIntVal(3), "num_cores_per_socket": cty.NumberIntVal(2), "name": cty.UnknownVal(cty.String)})
	if err := openIaasSizingConfigError(raw); err == nil {
		t.Fatal("known invalid pair escaped validation")
	}
}

func TestOpenIaasSizingCreationResolvesUnknown(t *testing.T) {
	for _, field := range []string{"cpu", "num_cores_per_socket"} {
		t.Run(field, func(t *testing.T) {
			r := resourceOpenIaasVirtualMachine()
			ty := r.CoreConfigSchema().ImpliedType()
			doc := openIaasSizingConfig()
			doc["cpu"] = 3
			resolved := ctyFromJSON(t, ty, doc)
			unknown := resolved.AsValueMap()
			unknown[field] = cty.UnknownVal(cty.Number)
			if diags := validateOpenIaasSizingRPC(t, r, cty.ObjectVal(unknown)); len(diags) != 0 {
				t.Fatalf("unknown input rejected: %v", diags)
			}
			state, config := planShim(t, r, cty.NullVal(ty), resolved)
			// Independently supply raw unknown input and known proposed values;
			// the configuration validator cannot catch this resolved incompatibility.
			state.RawConfig = cty.ObjectVal(unknown)
			_, err := r.SimpleDiff(context.Background(), state, config, nil)
			if err == nil || !strings.Contains(err.Error(), "cpu (3) must be a multiple of num_cores_per_socket (2)") {
				t.Fatalf("creation diff failed to reject resolved topology: %v", err)
			}
		})
	}
}
