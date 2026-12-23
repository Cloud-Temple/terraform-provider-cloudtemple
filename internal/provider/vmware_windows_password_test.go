package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// Exercise the resource validation used by Terraform before planning, including
// nested Required attributes, rather than calling the password validator alone.
func TestWindowsPasswordValidation(t *testing.T) {
	cases := []struct {
		name     string
		password interface{}
		want     string
	}{
		{"missing", nil, "required"},
		{"empty", "", "at least 8 characters"},
		{"old example", "azerty", "at least 8 characters"},
		{"seven characters", "Abc123!", "at least 8 characters"},
		{"eight characters", "Abcdef12", ""},
		{"one category", "abcdefgh", "at least 3"},
		{"two categories", "Abcdefgh", "at least 3"},
		{"lower digit special", "abcdef1!", ""},
		{"upper digit special", "ABCDEF1!", ""},
		{"upper lower special", "Abcdefg!", ""},
		{"all five categories", "Abcde1!界", ""},
		{"uncased is third category", "abcdef1界", ""},
		{"upper uncased special", "ABCDE界界!", ""},
		{"uncased and digits only", "世界世界世界12", "at least 3"},
		{"unicode uppercase", "Éabcdef1", ""},
		{"unicode lowercase", "éABCDEF1", ""},
		{"multibyte seven characters", "Éabc12!", "at least 8 characters"},
		{"non BMP seven characters", "Ab12!😀😀", "at least 8 characters"},
		{"non BMP eight characters", "Ab12!😀😀😀", ""},
		{"titlecase is not uncased", "abcdef1ǅ", "at least 3"},
		{"unicode digits do not count", "Abcdefg١", "at least 3"},
		{"full width digits do not count", "Abcdefg１", "at least 3"},
		{"emoji does not count", "Abcdefg😀", "at least 3"},
		{"space does not count", "Abcdefg ", "at least 3"},
		{"combining mark does not count", "Abcdefg\u0301", "at least 3"},
		{"other punctuation does not count", "Abcdefg—", "at least 3"},
		{"currency allowed with three categories", "Abcdef1€", ""},
		{"uncategorized characters allowed", "Abcdef1 😀", ""},
		{"english account name", "Administrator1!", "must not contain"},
		{"mixed case embedded english name", "xAdMiNiStRaToRy1!", "must not contain"},
		{"french account name", "Administrateur1!", "must not contain"},
		{"mixed case embedded french name", "xAdMiNiStRaTeUrY1!", "must not contain"},
		{"partial account name allowed", "Admin123!", ""},
		{"example placeholder", "Replace-Me-123!", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertWindowsPasswordValidation(t, tc.password, tc.want)
		})
	}

	// Each character must supply the decisive third category. In particular,
	// '$' is explicitly included in the API's list despite being a currency.
	for _, special := range "-!\"#$%&'()*,./:;?@[]^_`{|}~+<=>\\" {
		t.Run(fmt.Sprintf("special U+%04X", special), func(t *testing.T) {
			assertWindowsPasswordValidation(t, "Abcdefg"+string(special), "")
		})
	}
	for _, currency := range "€£¥¢¤₹₽₩₿＄" {
		t.Run(fmt.Sprintf("currency U+%04X", currency), func(t *testing.T) {
			assertWindowsPasswordValidation(t, "Abcdefg"+string(currency), "at least 3")
		})
	}
}

func TestWindowsPasswordUnknown(t *testing.T) {
	resource := resourceVirtualMachine()
	password := resource.Schema["customize"].Elem.(*schema.Resource).
		Schema["windows_config"].Elem.(*schema.Resource).Schema["password"]
	validate := password.ValidateFunc
	calls := 0
	password.ValidateFunc = func(value interface{}, key string) ([]string, []error) {
		calls++
		return validate(value, key)
	}
	for _, tc := range []struct {
		name      string
		value     string
		wantCalls int
		wantError bool
	}{
		// The SDK sentinel would itself satisfy the password rules, so merely
		// asserting success would not prove validation was actually deferred.
		{"unknown", "74D93920-ED26-11E3-AC10-0800200C9A66", 0, false},
		{"resolved valid", "Abcdef12", 1, false},
		{"resolved invalid", "azerty", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls = 0
			diags := resource.Validate(terraform.NewResourceConfigRaw(windowsPasswordTestConfig(tc.value)))
			if calls != tc.wantCalls || diags.HasError() != tc.wantError {
				t.Fatalf("validator calls=%d, error=%t; want calls=%d, error=%t", calls, diags.HasError(), tc.wantCalls, tc.wantError)
			}
		})
	}
}

func assertWindowsPasswordValidation(t *testing.T, password interface{}, want string) {
	t.Helper()
	raw := windowsPasswordTestConfig(password)
	diags := resourceVirtualMachine().Validate(terraform.NewResourceConfigRaw(raw))
	var diagnostic string
	for _, d := range diags {
		diagnostic += d.Summary + " " + d.Detail + "\n"
	}
	if secret, ok := password.(string); ok && secret != "" && strings.Contains(diagnostic, secret) {
		t.Fatal("validation diagnostic leaked the password")
	}
	if want == "" {
		if diags.HasError() {
			t.Fatalf("valid configuration rejected: %s", diagnostic)
		}
		return
	}
	if !diags.HasError() || !strings.Contains(diagnostic, want) || !strings.Contains(diagnostic, "customize.0.windows_config.0.password") {
		t.Fatalf("expected password diagnostic containing %q, got: %s", want, diagnostic)
	}
}

func windowsPasswordTestConfig(password interface{}) map[string]interface{} {
	windows := map[string]interface{}{
		"auto_logon": false, "auto_logon_count": 1, "timezone": 105,
		"workgroup": "example",
	}
	if password != nil {
		windows["password"] = password
	}
	return map[string]interface{}{
		"name":                         "windows-password-test",
		"datacenter_id":                "11111111-1111-1111-1111-111111111111",
		"host_cluster_id":              "22222222-2222-2222-2222-222222222222",
		"guest_operating_system_moref": "windows9Server64Guest",
		"cpu":                          2,
		"memory":                       2147483648,
		"customize": []interface{}{map[string]interface{}{
			"network_config": []interface{}{map[string]interface{}{
				"hostname": "windows-test", "domain": "example.test",
			}},
			"windows_config": []interface{}{windows},
		}},
	}
}

func TestWindowsPasswordScope(t *testing.T) {
	for _, scenario := range []string{"no customization", "network only", "domain credentials"} {
		t.Run(scenario, func(t *testing.T) {
			raw := windowsPasswordTestConfig("Abcdef12")
			customize := raw["customize"].([]interface{})[0].(map[string]interface{})
			switch scenario {
			case "no customization":
				delete(raw, "customize")
			case "network only":
				delete(customize, "windows_config")
			case "domain credentials":
				windows := customize["windows_config"].([]interface{})[0].(map[string]interface{})
				delete(windows, "workgroup")
				windows["domain"] = []interface{}{map[string]interface{}{
					"name": "example.test", "admin_username": "join-account", "admin_password": "short",
				}}
			}
			if diags := resourceVirtualMachine().Validate(terraform.NewResourceConfigRaw(raw)); diags.HasError() {
				t.Fatalf("unrelated configuration rejected: %v", diags)
			}
		})
	}
	password := resourceVirtualMachine().Schema["customize"].Elem.(*schema.Resource).
		Schema["windows_config"].Elem.(*schema.Resource).Schema["password"]
	if !password.Required || password.Optional || !password.Sensitive || password.ForceNew {
		t.Fatal("Windows password must be required and sensitive, without forcing replacement")
	}
}
