package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// Supply the raw configuration just as the SDK protocol server does. The
// effective plan alone cannot distinguish omitted flags from inherited values.
func bucketConsentPlan(t *testing.T, r *schema.Resource, state *terraform.InstanceState, cfg map[string]any) *terraform.InstanceDiff {
	t.Helper()
	state.RawConfig = ctyFromJSON(t, r.CoreConfigSchema().ImpliedType(), cfg)
	diff, err := r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	if diff != nil {
		diff.RawConfig = state.RawConfig
	}
	return diff
}

func TestObjectStorageBucketConsentWrites(t *testing.T) {
	cidrs := []any{"10.0.0.0/8"}
	entries := []any{map[string]any{"cidr": cidrs[0]}}
	for _, tc := range []struct {
		name                string
		prior, config, body map[string]any
		console, vmi        bool
	}{
		{"create explicit", nil,
			map[string]any{"access_type": "custom", "whitelist": cidrs, "console_access": false, "vmi_access": true},
			map[string]any{"accessType": "custom", "ipWhiteList": entries, "consoleAccess": false, "vmiAccess": true}, false, true},
		{"create omitted", nil, map[string]any{"access_type": "private"}, map[string]any{"accessType": "private"}, true, false},
		{"public allows VMI", nil, map[string]any{"access_type": "public", "console_access": false, "vmi_access": true},
			map[string]any{"accessType": "public", "vmiAccess": true}, false, true},
		{"grant only Console", map[string]any{"access_type": "private", "console_access": false, "vmi_access": true},
			map[string]any{"access_type": "private", "console_access": true},
			map[string]any{"accessType": "private", "consoleAccess": true}, true, true},
		{"revoke only VMI", map[string]any{"access_type": "public", "console_access": false, "vmi_access": true},
			map[string]any{"access_type": "public", "vmi_access": false},
			map[string]any{"accessType": "public", "vmiAccess": false}, false, false},
		{"change consent only", map[string]any{"access_type": "custom", "whitelist": cidrs, "console_access": true, "vmi_access": false},
			map[string]any{"access_type": "custom", "whitelist": cidrs, "console_access": false, "vmi_access": true},
			map[string]any{"accessType": "custom", "consoleAccess": false, "vmiAccess": true}, false, true},
		{"unchanged explicit flags", map[string]any{"access_type": "private", "console_access": true, "vmi_access": false},
			map[string]any{"access_type": "custom", "whitelist": cidrs, "console_access": true, "vmi_access": false},
			map[string]any{"accessType": "custom", "ipWhiteList": entries, "consoleAccess": true, "vmiAccess": false}, true, false},
		{"live VMI beats stale state", map[string]any{"access_type": "private", "console_access": true, "vmi_access": false},
			map[string]any{"access_type": "custom", "whitelist": cidrs, "console_access": false},
			map[string]any{"accessType": "custom", "ipWhiteList": entries, "consoleAccess": false, "vmiAccess": true}, false, true},
		{"live Console withdrawal beats stale state", map[string]any{"access_type": "custom", "whitelist": []any{"192.168.0.0/16"}, "console_access": true, "vmi_access": true},
			map[string]any{"access_type": "custom", "whitelist": cidrs, "vmi_access": false},
			map[string]any{"accessType": "custom", "ipWhiteList": entries, "consoleAccess": false, "vmiAccess": false}, false, false},
		{"public withdraws inherited Console only", map[string]any{"access_type": "private", "console_access": true, "vmi_access": true},
			map[string]any{"access_type": "public"}, map[string]any{"accessType": "public"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := resourceBucket()
			state := &terraform.InstanceState{}
			write := "POST /storage/object/v1/buckets"
			if tc.prior != nil {
				tc.prior["name"] = "bucket-1"
				d := schema.TestResourceDataRaw(t, r.Schema, tc.prior)
				d.SetId("bucket-1")
				state = d.State()
				write = "PUT /storage/object/v1/buckets/bucket-1/whitelist"
			} else {
				tc.body["name"] = "bucket-1"
			}
			tc.config["name"] = "bucket-1"
			diff := bucketConsentPlan(t, r, state, tc.config)
			if diff == nil || (tc.prior != nil && diff.RequiresNew()) {
				t.Fatal("missing change or unexpected replacement")
			}
			if tc.prior["console_access"] == true && tc.config["access_type"] == "public" {
				if change := diff.Attributes["console_access"]; change == nil || change.New != "false" {
					t.Fatalf("public transition did not plan Console withdrawal: %+v", change)
				}
			}
			writes := 0
			c := newBucketReadTestClient(t, func(w http.ResponseWriter, req *http.Request) {
				switch req.Method + " " + req.URL.Path {
				case write:
					writes++
					var got map[string]any
					if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(got, tc.body) {
						t.Errorf("sent %v, want %v", got, tc.body)
					}
					w.Header().Set("Location", "act-1")
					w.WriteHeader(http.StatusCreated)
				case "GET /activity/v1/activities/act-1":
					result := "bucket-1"
					if tc.name == "create omitted" {
						// A synthetic result distinct from both the name and API ID must also be ignored.
						result = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
					}
					fmt.Fprintf(w, `{"id":"act-1","state":{"completed":{"result":%q}},"concernedItems":[{"type":"bucket_id","id":"12345678-1234-1234-1234-123456789abc"}]}`, result)
				case "GET /storage/object/v1/buckets/bucket-1":
					if writes == 0 {
						fmt.Fprint(w, `{"name":"bucket-1","consoleAccess":false,"vmiAccess":true}`)
						return
					}
					fmt.Fprintf(w, `{"id":"12345678-1234-1234-1234-123456789abc","name":"bucket-1","accessType":%q,"consoleAccess":%t,"vmiAccess":%t}`, tc.config["access_type"], tc.console, tc.vmi)
				case "GET /storage/object/v1/buckets/bucket-1/storage_accounts":
					fmt.Fprint(w, "[]")
				default:
					t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			})
			next, diags := r.Apply(context.Background(), state, diff, c)
			if diags.HasError() || writes != 1 || next == nil || next.ID != "bucket-1" || next.Attributes["id"] != "bucket-1" {
				t.Fatalf("writes=%d state=%v diagnostics=%v", writes, next, diags)
			}
			if next.Attributes["console_access"] != fmt.Sprint(tc.console) || next.Attributes["vmi_access"] != fmt.Sprint(tc.vmi) {
				t.Errorf("wrong consent state: %v", next.Attributes)
			}
			if again := bucketConsentPlan(t, r, next, tc.config); again != nil && !again.Empty() {
				t.Errorf("non-convergent plan: %v", again)
			}
		})
	}
}

func TestObjectStorageBucketConsentPublicConflict(t *testing.T) {
	r := resourceBucket()
	cfg := map[string]any{"name": "bucket-1", "access_type": "public", "console_access": true}
	state := &terraform.InstanceState{RawConfig: ctyFromJSON(t, r.CoreConfigSchema().ImpliedType(), cfg)}
	if _, err := r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil); err == nil || !strings.Contains(err.Error(), "console_access") {
		t.Fatalf("expected console_access conflict, got %v", err)
	}
	// Recheck at apply if the combination was unresolved during planning.
	r.CustomizeDiff = nil
	diff := bucketConsentPlan(t, r, state, cfg)
	c := newBucketReadTestClient(t, func(w http.ResponseWriter, req *http.Request) {
		t.Fatalf("invalid public consent reached the API: %s %s", req.Method, req.URL.Path)
	})
	if _, diags := r.Apply(context.Background(), state, diff, c); !diags.HasError() || !strings.Contains(fmt.Sprint(diags), "console_access") {
		t.Fatalf("expected console_access conflict at apply, got %v", diags)
	}
}

// Keep the plan contract covered even on hosts without a Terraform CLI.
func TestObjectStorageBucketConsentTransition(t *testing.T) {
	r := resourceBucket()
	ty := r.CoreConfigSchema().ImpliedType()
	prior := ctyFromJSON(t, ty, map[string]any{
		"id": "bucket-1", "name": "bucket-1", "access_type": "private", "console_access": true,
	})
	cfg := ctyFromJSON(t, ty, map[string]any{"name": "bucket-1", "access_type": "public"}).AsValueMap()
	for _, flag := range []cty.Value{cty.NullVal(cty.Bool), cty.False, cty.True, cty.UnknownVal(cty.Bool)} {
		cfg["console_access"] = flag
		req := schema.ValidateResourceConfigFuncRequest{RawConfig: cty.ObjectVal(cfg)}
		var resp schema.ValidateResourceConfigFuncResponse
		for _, validate := range r.ValidateRawResourceConfigFuncs {
			validate(context.Background(), req, &resp)
		}
		if resp.Diagnostics.HasError() != flag.RawEquals(cty.True) {
			t.Fatalf("public with %s: unexpected diagnostics %v", flag.GoString(), resp.Diagnostics)
		}
	}

	// Keep a configured grant known while access is unresolved. Once public
	// is known, withdraw even a grant carried over by ignore_changes.
	for _, flag := range []cty.Value{cty.NullVal(cty.Bool), cty.True} {
		cfg["console_access"] = flag
		for _, mode := range []cty.Value{cty.UnknownVal(cty.String), cty.StringVal("public")} {
			cfg["access_type"] = mode
			diff, err := planResource(t, r, prior, cty.ObjectVal(cfg))
			if err != nil || diff == nil || diff.RequiresNew() {
				t.Fatalf("expected in-place change: diff=%v err=%v", diff, err)
			}
			change := diff.Attributes["console_access"]
			if !mode.IsKnown() && flag.RawEquals(cty.True) {
				if change != nil {
					t.Fatalf("expected unchanged Console grant, got %+v", change)
				}
				continue
			}
			if change == nil || change.NewComputed != !mode.IsKnown() || (mode.IsKnown() && change.New != "false") {
				t.Fatalf("mode=%s flag=%s: unexpected Console plan %+v", mode.GoString(), flag.GoString(), change)
			}
		}
	}

	// A resolved explicit grant must be rejected even if the effective plan
	// already cleared the inherited grant. No write should reach the API.
	state, err := r.ShimInstanceStateFromValue(prior)
	if err != nil {
		t.Fatal(err)
	}
	diff := bucketConsentPlan(t, r, state, map[string]any{"name": "bucket-1", "access_type": "public"})
	diff.RawConfig = ctyFromJSON(t, ty, map[string]any{"name": "bucket-1", "access_type": "public", "console_access": true})
	c := newBucketReadTestClient(t, func(w http.ResponseWriter, req *http.Request) {
		t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
	})
	if _, diags := r.Apply(context.Background(), state, diff, c); !diags.HasError() || !strings.Contains(fmt.Sprint(diags), "console_access cannot be true") {
		t.Fatalf("expected resolved grant to fail, got %v", diags)
	}
}

func TestObjectStorageBucketConsentDrift(t *testing.T) {
	r := resourceBucket()
	cfg := map[string]any{"name": "bucket-1", "access_type": "private", "console_access": false, "vmi_access": true}
	d := schema.TestResourceDataRaw(t, r.Schema, cfg)
	d.SetId("bucket-1")
	c := newBucketReadTestClient(t, func(w http.ResponseWriter, req *http.Request) {
		switch req.Method + " " + req.URL.Path {
		case "GET /storage/object/v1/buckets/bucket-1":
			fmt.Fprint(w, `{"name":"bucket-1","accessType":"private","consoleAccess":true,"vmiAccess":false}`)
		case "GET /storage/object/v1/buckets/bucket-1/storage_accounts":
			fmt.Fprint(w, "[]")
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
		}
	})
	next, diags := r.RefreshWithoutUpgrade(context.Background(), d.State(), c)
	if diags.HasError() || next == nil || next.Attributes["console_access"] != "true" || next.Attributes["vmi_access"] != "false" {
		t.Fatalf("refresh lost external changes: %v %v", next, diags)
	}
	diff := bucketConsentPlan(t, r, next, cfg)
	if diff == nil || diff.RequiresNew() || diff.Attributes["console_access"] == nil || diff.Attributes["vmi_access"] == nil {
		t.Fatalf("expected both changes in place: %v", diff)
	}
	delete(cfg, "console_access")
	delete(cfg, "vmi_access")
	if diff := bucketConsentPlan(t, r, next, cfg); diff != nil && !diff.Empty() {
		t.Fatalf("omitted consents must be left alone: %v", diff)
	}
}

func TestObjectStorageBucketConsentFailures(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body, cause string
	}{
		{"denied", 403, "", "cannot preserve bucket consents"},
		{"partial", 206, `{"consoleAccess":true,"vmiAccess":false}`, "cannot read bucket consents"},
		{"missing VMI", 200, `{"consoleAccess":true}`, "cannot preserve bucket consents"},
		{"request rejected", 0, "", "whitelist rejected"},
		{"activity failed", 0, "", "access change failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := resourceBucket()
			d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{"name": "bucket-1", "access_type": "private", "console_access": true, "vmi_access": false})
			d.SetId("bucket-1")
			state := d.State()
			cfg := map[string]any{"name": "bucket-1", "access_type": "custom", "whitelist": []any{"10.0.0.0/8"}, "console_access": false}
			if tc.status == 0 {
				cfg["vmi_access"] = true
			}
			diff := bucketConsentPlan(t, r, state, cfg)
			c := newBucketReadTestClient(t, func(w http.ResponseWriter, req *http.Request) {
				switch req.Method + " " + req.URL.Path {
				case "GET /storage/object/v1/buckets/bucket-1":
					if tc.status == 0 {
						t.Fatal("unexpected preflight read")
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.body)
				case "PUT /storage/object/v1/buckets/bucket-1/whitelist":
					if tc.status != 0 {
						t.Fatal("sent a whitelist without knowing the VMI consent")
					}
					if tc.name == "request rejected" {
						http.Error(w, tc.cause, 400)
						return
					}
					w.Header().Set("Location", "act-1")
					w.WriteHeader(http.StatusCreated)
				case "GET /activity/v1/activities/act-1":
					fmt.Fprint(w, `{"id":"act-1","state":{"failed":{"reason":"access change failed"}}}`)
				default:
					t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
				}
			})
			next, diags := r.Apply(context.Background(), state, diff, c)
			if !diags.HasError() || !strings.Contains(fmt.Sprint(diags), tc.cause) {
				t.Fatalf("expected %q, got %v", tc.cause, diags)
			}
			if next == nil || next.ID != "bucket-1" || next.Attributes["console_access"] != "true" || next.Attributes["vmi_access"] != "false" || next.Attributes["access_type"] != "private" {
				t.Fatalf("failed update persisted planned access: %v", next)
			}
			if retry := bucketConsentPlan(t, r, next, cfg); retry == nil || retry.Attributes["console_access"] == nil || (tc.status == 0 && retry.Attributes["vmi_access"] == nil) {
				t.Fatalf("retry missing consent changes: %v", retry)
			}
		})
	}
}

func TestObjectStorageBucketConsentIncompleteRefresh(t *testing.T) {
	for _, tc := range []struct {
		name, fields       string
		tracked, wantError bool
	}{
		{"legacy untracked", "", false, false},
		{"previously observed false", "", true, true},
		{"missing Console", `,"vmiAccess":true`, false, true},
		{"null VMI", `,"consoleAccess":false,"vmiAccess":null`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := resourceBucket()
			values := map[string]any{"id": "bucket-1", "name": "bucket-1", "access_type": "private"}
			if tc.tracked {
				values["console_access"] = false
			}
			raw := ctyFromJSON(t, r.CoreConfigSchema().ImpliedType(), values)
			state, err := r.ShimInstanceStateFromValue(raw)
			if err != nil {
				t.Fatal(err)
			}
			state.RawState = raw
			d := r.Data(state)
			c := newBucketReadTestClient(t, func(w http.ResponseWriter, req *http.Request) {
				switch req.Method + " " + req.URL.Path {
				case "GET /storage/object/v1/buckets/bucket-1":
					fmt.Fprintf(w, `{"name":"bucket-1","accessType":"private"%s}`, tc.fields)
				case "GET /storage/object/v1/buckets/bucket-1/storage_accounts":
					fmt.Fprint(w, "[]")
				default:
					t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
				}
			})
			diags := r.ReadContext(context.Background(), d, c)
			if d.Id() != "bucket-1" || diags.HasError() != tc.wantError || (tc.wantError && !strings.Contains(fmt.Sprint(diags), "missing consoleAccess or vmiAccess")) {
				t.Fatalf("id=%q, diagnostics=%v", d.Id(), diags)
			}
			if !tc.tracked && d.State().Attributes["console_access"] != "" {
				t.Fatal("invented Console consent")
			}
		})
	}
}

func TestObjectStorageBucketLegacyUUID(t *testing.T) {
	const id = "12345678-1234-1234-1234-123456789abc"
	for _, op := range []string{"update", "mismatch", "unreadable", "delete mismatch", "refresh mismatch", "delete missing"} {
		t.Run(op, func(t *testing.T) {
			r := resourceBucket()
			d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{"name": "bucket-1", "access_type": "private"})
			d.SetId(id)
			state := d.State()
			writes := 0
			c := newBucketReadTestClient(t, func(w http.ResponseWriter, req *http.Request) {
				switch req.Method + " " + req.URL.Path {
				case "GET /storage/object/v1/buckets/bucket-1":
					if op == "delete missing" {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					if op == "unreadable" {
						w.WriteHeader(403)
						return
					}
					current := id
					if strings.Contains(op, "mismatch") {
						current = "aaaaaaaa-1234-1234-1234-123456789abc"
					}
					fmt.Fprintf(w, `{"id":%q,"name":"bucket-1","accessType":"custom","consoleAccess":true,"vmiAccess":false}`, current)
				case "PUT /storage/object/v1/buckets/bucket-1/whitelist":
					writes++
					var got map[string]any
					if err := json.NewDecoder(req.Body).Decode(&got); err != nil || got["consoleAccess"] != true || got["vmiAccess"] != false {
						t.Errorf("missing consents: %v %v", got, err)
					}
					w.Header().Set("Location", "act-1")
					w.WriteHeader(201)
				case "GET /activity/v1/activities/act-1":
					fmt.Fprint(w, `{"id":"act-1","state":{"completed":{}}}`)
				case "GET /storage/object/v1/buckets/bucket-1/storage_accounts":
					fmt.Fprint(w, "[]")
				default:
					t.Errorf("wrong endpoint: %s %s", req.Method, req.URL.Path)
					w.WriteHeader(400)
				}
			})
			ctx := context.Background()
			if strings.HasPrefix(op, "delete ") || op == "refresh mismatch" {
				var diags diag.Diagnostics
				if op == "refresh mismatch" {
					diags = r.ReadContext(ctx, d, c)
				} else {
					diags = r.DeleteContext(ctx, d, c)
				}
				if !diags.HasError() || !strings.Contains(fmt.Sprint(diags), "identity") || d.Id() != id {
					t.Fatalf("expected identity refusal, got %v", diags)
				}
				if op == "refresh mismatch" && (!strings.Contains(fmt.Sprint(diags), "terraform import") || !strings.Contains(fmt.Sprint(diags), "terraform state rm")) {
					t.Fatalf("missing conditional reimport guidance: %v", diags)
				}
				return
			}
			cfg := map[string]any{"name": "bucket-1", "access_type": "custom", "whitelist": []any{"192.0.2.0/24"}}
			if op == "unreadable" {
				// Both consents are explicit, so no consent read can mask a missing identity check.
				cfg["console_access"], cfg["vmi_access"] = true, false
			}
			next, diags := r.Apply(ctx, state, bucketConsentPlan(t, r, state, cfg), c)
			if next == nil || next.ID != id || next.Attributes["id"] != id {
				t.Fatalf("lost legacy ID: %v %v", next, diags)
			}
			if op == "update" {
				if diags.HasError() || writes != 1 || next.Attributes["access_type"] != "custom" {
					t.Fatalf("update failed: %v %v", next, diags)
				}
			} else if !diags.HasError() || writes != 0 || next.Attributes["access_type"] != "private" {
				t.Fatalf("unsafe update: %v %v", next, diags)
			}
		})
	}
}

func TestObjectStorageBucketEffectiveWhitelist(t *testing.T) {
	for _, mode := range []string{"public", "private"} {
		d := schema.TestResourceDataRaw(t, resourceBucket().Schema, map[string]any{"name": "bucket-1", "access_type": mode, "whitelist": []any{"192.0.2.0/24"}})
		if _, err := configuredBucketAccess(d); err == nil || !strings.Contains(err.Error(), "whitelist must be empty") {
			t.Fatalf("accepted effective %s whitelist: %v", mode, err)
		}
	}
}
