package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestVMwareMemoryLimitSchemaAndPlan(t *testing.T) {
	r := resourceVirtualMachine()
	s := r.Schema["memory_limit"]
	if s == nil || !s.Optional || !s.Computed || s.Default != nil || s.ForceNew {
		t.Fatal("memory_limit must be Optional+Computed without a default or replacement")
	}
	state := &terraform.InstanceState{ID: "vm-1", Attributes: map[string]string{
		"memory_limit": "4294967296", "memory": "2147483648", "cpu": "2", "num_cores_per_socket": "1",
	}}
	for _, value := range []interface{}{nil, 4294967296, -1, 8589934592} {
		cfg := map[string]interface{}{"datacenter_id": "dc", "host_cluster_id": "hc"}
		if value != nil {
			cfg["memory_limit"] = value
		}
		diff, err := r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatal(err)
		}
		if diff.RequiresNew() {
			t.Fatal("changing the memory limit must not replace the VM")
		}
		change := diff.Attributes["memory_limit"]
		wantChange := value == -1 || value == 8589934592
		if (change != nil && change.New != change.Old) != wantChange {
			t.Fatalf("value=%v: unexpected memory_limit diff: %+v", value, change)
		}
	}
}

func memoryLimitTestConfig() map[string]interface{} {
	return map[string]interface{}{
		"name": "vm", "datacenter_id": "11111111-1111-1111-1111-111111111111", "host_cluster_id": "22222222-2222-2222-2222-222222222222",
		"guest_operating_system_moref": "ubuntu64Guest", "memory": g2, "cpu": 2, "num_cores_per_socket": 1, "power_state": "on",
	}
}

func memoryLimitTestState(t *testing.T, r *schema.Resource, fields map[string]interface{}) *terraform.InstanceState {
	t.Helper()
	values := memoryLimitTestConfig()
	values["id"] = "vm-1"
	for k, v := range fields {
		values[k] = v
	}
	raw := ctyFromJSON(t, r.CoreConfigSchema().ImpliedType(), values)
	state, err := r.ShimInstanceStateFromValue(raw)
	if err != nil {
		t.Fatal(err)
	}
	state.RawState = raw
	return state
}

func memoryLimitTestPlan(t *testing.T, r *schema.Resource, state *terraform.InstanceState, cfg map[string]interface{}) *terraform.InstanceDiff {
	t.Helper()
	raw := ctyFromJSON(t, r.CoreConfigSchema().ImpliedType(), cfg)
	state.RawConfig = raw
	diff, err := r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	if diff == nil {
		diff = &terraform.InstanceDiff{Attributes: map[string]*terraform.ResourceAttrDiff{}}
	}
	diff.RawConfig = raw
	diff.RawState = state.RawState
	return diff
}

type memoryLimitAPI struct {
	limit, reservation, memory int
	hotAdd                     bool
	omitReservation            bool
	bootOptions                *client.VirtualMachineBootOptions
	missing, contradiction     bool
	outcome                    string
	patches                    []map[string]interface{}
	reads, powers, renames     int
}

func (a *memoryLimitAPI) client(t *testing.T) *client.Client {
	t.Helper()
	return newBucketReadTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /compute/v1/vcenters/virtual_machines/vm-1":
			a.reads++
			if a.outcome == "unreadable after patch" && len(a.patches) != 0 {
				w.WriteHeader(400)
				return
			}
			vm := map[string]interface{}{"id": "vm-1", "name": "vm", "powerState": "running", "memory": g2, "cpu": 2, "numCoresPerSocket": 1,
				"memoryReservation": a.reservation, "datacenter": map[string]string{"id": "11111111-1111-1111-1111-111111111111"},
				"hostCluster": map[string]string{"id": "22222222-2222-2222-2222-222222222222"}, "operatingSystemMoref": "ubuntu64Guest"}
			if a.memory != 0 {
				vm["memory"] = a.memory
			}
			vm["memoryHotAddEnabled"] = a.hotAdd
			if a.omitReservation {
				delete(vm, "memoryReservation")
			}
			if a.bootOptions != nil {
				vm["bootOptions"] = a.bootOptions
			}
			if a.renames > 0 {
				vm["name"] = "new-name"
			}
			if !a.missing {
				if a.limit == -1 {
					vm["memoryUnlimitedEnabled"] = true
				} else {
					vm["limitedMemory"] = a.limit
				}
			}
			if a.contradiction {
				vm["memoryUnlimitedEnabled"] = true
				vm["limitedMemory"] = g4
			}
			_ = json.NewEncoder(w).Encode(vm)
		case "PATCH /compute/v1/vcenters/virtual_machines":
			var body map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			a.patches = append(a.patches, body)
			if a.outcome == "rejected" {
				w.WriteHeader(400)
				return
			}
			if a.outcome != "no effect" && a.outcome != "activity failed" {
				if body["memoryUnlimitedEnabled"] == true {
					a.limit = -1
				} else if finite, ok := body["limitedMemory"].(float64); ok {
					if body["memoryUnlimitedEnabled"] != false {
						t.Error("finite limit must send explicit false")
					}
					a.limit = int(finite)
				}
				if ram, ok := body["ram"].(float64); ok {
					a.memory = int(ram)
				}
				if reserve, ok := body["memoryReservation"].(float64); ok {
					a.reservation = int(reserve)
				}
			}
			w.Header().Set("Location", "act-1")
			w.WriteHeader(201)
		case "GET /activity/v1/activities/act-1":
			if a.outcome == "activity failed" {
				fmt.Fprint(w, `{"id":"act-1","state":{"failed":{}},"reason":"rejected"}`)
			} else {
				fmt.Fprint(w, `{"id":"act-1","state":{"completed":{}}}`)
			}
		case "PATCH /compute/v1/vcenters/virtual_machines/rename":
			if a.outcome == "rename" {
				a.renames++
				w.Header().Set("Location", "act-1")
				w.WriteHeader(http.StatusCreated)
				return
			}
			if a.outcome != "later rename failed" {
				t.Error("unexpected rename")
			}
			w.WriteHeader(400)
		case "GET /backup/v1/spp/policies", "GET /tag/v1/tags/resources/vm-1":
			fmt.Fprint(w, `[]`)
		default:
			if strings.Contains(r.URL.Path, "/power") {
				a.powers++
			}
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
		}
	})
}

func TestVMwareMemoryLimitApply(t *testing.T) {
	for _, transition := range [][2]int{{g4, -1}, {-1, g4}, {g4, 8 * 1024 * 1024 * 1024}} {
		for _, outcome := range []string{"success", "rejected", "activity failed", "no effect", "unreadable after patch"} {
			t.Run(fmt.Sprint(transition)+"/"+outcome, func(t *testing.T) {
				r := resourceVirtualMachine()
				state := memoryLimitTestState(t, r, map[string]interface{}{"memory_limit": transition[0]})
				cfg := memoryLimitTestConfig()
				cfg["memory_limit"] = transition[1]
				a := &memoryLimitAPI{limit: transition[0], reservation: g2, outcome: outcome}
				c := a.client(t)
				diff := memoryLimitTestPlan(t, r, state, cfg)
				next, diags := r.Apply(context.Background(), state, diff, c)
				wantError := outcome != "success" && outcome != "no effect"
				if diags.HasError() != wantError {
					t.Fatalf("outcome %s: %v", outcome, diags)
				}
				if len(a.patches) != 1 || a.powers != 0 || a.reservation != g2 {
					t.Fatalf("patches=%v powers=%d reservation=%d", a.patches, a.powers, a.reservation)
				}
				body := a.patches[0]
				if _, present := body["memoryReservation"]; present {
					t.Fatal("omitted reservation must not be sent")
				}
				if transition[1] == -1 {
					if body["memoryUnlimitedEnabled"] != true || body["limitedMemory"] != nil {
						t.Fatalf("wrong unlimited payload: %v", body)
					}
				} else if body["memoryUnlimitedEnabled"] != false || body["limitedMemory"] != float64(transition[1]) {
					t.Fatalf("wrong finite payload: %v", body)
				}
				wantState := transition[0]
				if outcome == "success" {
					wantState = transition[1]
				}
				if next == nil || next.ID != "vm-1" || next.Attributes["memory_limit"] != fmt.Sprint(wantState) {
					t.Fatalf("state must contain the observed limit %d: %+v", wantState, next)
				}
				// Use the state actually returned by Apply, not manually repaired state.
				next.RawState = cty.NilVal
				replan := memoryLimitTestPlan(t, r, next, cfg)
				change := replan.Attributes["memory_limit"]
				if outcome == "success" {
					if change != nil && change.New != change.Old {
						t.Fatalf("successful apply must converge: %+v", change)
					}
				} else if change == nil || change.New == change.Old {
					t.Fatalf("unapplied/unconfirmed intent must remain retryable: %+v", change)
				}
			})
		}
	}
}

func TestVMwareMemoryLimitRefresh(t *testing.T) {
	for _, limit := range []int{-1, 0, g4} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			r := resourceVirtualMachine()
			a := &memoryLimitAPI{limit: limit}
			c := a.client(t)
			state := memoryLimitTestState(t, r, nil)
			// Imported resources have no configuration; refresh gets only state.
			for i := 0; i < 2; i++ {
				next, diags := r.RefreshWithoutUpgrade(context.Background(), state, c)
				if diags.HasError() || next.Attributes["memory_limit"] != fmt.Sprint(limit) {
					t.Fatalf("refresh %d: %+v %v", i, next, diags)
				}
				state = next
				state.RawState, _ = state.AttrsAsObjectValue(r.CoreConfigSchema().ImpliedType())
			}
			a.missing = true
			next, diags := r.RefreshWithoutUpgrade(context.Background(), state, c)
			if diags.HasError() || len(diags) == 0 || diags[0].Severity != diag.Warning || next.Attributes["memory_limit"] != fmt.Sprint(limit) {
				t.Fatalf("disappearing metadata must warn and retain the prior limit: %v %v", next, diags)
			}
		})
	}
	t.Run("legacy missing metadata stays absent across two refreshes", func(t *testing.T) {
		r := resourceVirtualMachine()
		a := &memoryLimitAPI{missing: true}
		state := memoryLimitTestState(t, r, nil)
		for i := 0; i < 2; i++ {
			next, diags := r.RefreshWithoutUpgrade(context.Background(), state, a.client(t))
			if diags.HasError() {
				t.Fatal(diags)
			}
			if value, present := next.Attributes["memory_limit"]; present {
				t.Fatalf("must not synthesize a limit: %q", value)
			}
			state = next
			state.RawState, _ = state.AttrsAsObjectValue(r.CoreConfigSchema().ImpliedType())
		}
	})
}

func TestVMwareMemoryLimitOmissionAndReservation(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		limit, reservation   int
		cfg                  map[string]interface{}
		wantError, wantPatch bool
	}{
		{"omitted on unrelated update", g4, g2, map[string]interface{}{"expose_hardware_virtualization": true}, false, true},
		{"limit preserves reservation", -1, g4, map[string]interface{}{"memory_limit": 8 * 1024 * 1024 * 1024}, false, true},
		{"limit below live reservation", -1, g4, map[string]interface{}{"memory_limit": g2}, true, false},
		{"reservation exceeds preserved limit", g2, 0, map[string]interface{}{"memory_reservation": g4}, true, false},
		{"simultaneous reservation decrease", -1, g4, map[string]interface{}{"memory_limit": g2, "memory_reservation": g2}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := resourceVirtualMachine()
			state := memoryLimitTestState(t, r, map[string]interface{}{"memory_limit": tc.limit})
			cfg := memoryLimitTestConfig()
			for k, v := range tc.cfg {
				cfg[k] = v
			}
			a := &memoryLimitAPI{limit: tc.limit, reservation: tc.reservation}
			_, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
			if diags.HasError() != tc.wantError || (len(a.patches) != 0) != tc.wantPatch {
				t.Fatalf("diags=%v patches=%v", diags, a.patches)
			}
			if cfg["memory_limit"] == nil && len(a.patches) != 0 {
				if _, exists := a.patches[0]["memoryUnlimitedEnabled"]; exists {
					t.Fatal("omission replayed the learned limit")
				}
				if _, exists := a.patches[0]["limitedMemory"]; exists {
					t.Fatal("omission replayed the learned limit")
				}
			}
		})
	}
}

func TestVMwareMemoryLimitObservedAndValidation(t *testing.T) {
	unlimited := -1
	for _, tc := range []struct {
		body    string
		value   *int
		wantErr bool
	}{
		{`{}`, nil, false},
		{`{"memoryUnlimitedEnabled":false}`, nil, true},
		{`{"memoryUnlimitedEnabled":true,"limitedMemory":0}`, &unlimited, false},
		{`{"memoryUnlimitedEnabled":true,"limitedMemory":-1}`, &unlimited, false},
		{`{"limitedMemory":-1}`, &unlimited, false},
		{`{"memoryUnlimitedEnabled":false,"limitedMemory":-1}`, nil, true},
		{`{"memoryUnlimitedEnabled":true,"limitedMemory":1048576}`, nil, true},
		{`{"limitedMemory":-2}`, nil, true},
	} {
		var vm client.VirtualMachine
		if err := json.Unmarshal([]byte(tc.body), &vm); err != nil {
			t.Fatal(err)
		}
		value, err := vmwareObservedMemoryLimit(&vm)
		if (err != nil) != tc.wantErr || !reflect.DeepEqual(value, tc.value) {
			t.Fatalf("%s: %v, %v", tc.body, value, err)
		}
	}
	for _, n := range []int{-2, 0, 1, vmwareMiB + 1} {
		if _, errs := validateVMwareMemoryLimit(n, "memory_limit"); len(errs) == 0 {
			t.Fatalf("accepted invalid limit %d", n)
		}
	}
	for _, n := range []int{-1, vmwareMiB, g4} {
		if _, errs := validateVMwareMemoryLimit(n, "memory_limit"); len(errs) != 0 {
			t.Fatal(errs)
		}
	}
}

// Test the post-deployment customization hook with SDK Apply data, including
// raw config. The real deployment/identity-recovery machinery is unchanged.
func TestVMwareMemoryLimitCreateCustomization(t *testing.T) {
	for _, desired := range []int{-1, g4} {
		r := resourceVirtualMachine()
		r.CreateWithoutTimeout = func(ctx context.Context, d *schema.ResourceData, meta interface{}) (diags diag.Diagnostics) {
			d.SetId("vm-1")
			ctx, recoverLimit := vmwareTrackMemoryAllocation(ctx, d, getClient(meta))
			defer recoverLimit(&diags)
			if diags = vmwareCreateSizingPatch(ctx, getClient(meta), d); diags.HasError() {
				return diags
			}
			return computeVirtualMachineRead(ctx, d, meta)
		}
		cfg := memoryLimitTestConfig()
		cfg["memory_limit"] = desired
		state := &terraform.InstanceState{}
		a := &memoryLimitAPI{limit: g2}
		next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
		if diags.HasError() || next.Attributes["memory_limit"] != fmt.Sprint(desired) || len(a.patches) != 1 {
			t.Fatalf("create customization: state=%+v diags=%v patches=%v", next, diags, a.patches)
		}
	}
}

func TestVMwareMemoryLimitIgnoredAndDrifted(t *testing.T) {
	r := resourceVirtualMachine()
	state := memoryLimitTestState(t, r, map[string]interface{}{"memory_limit": g4})
	cfg := memoryLimitTestConfig()
	cfg["memory_limit"] = -1
	cfg["expose_hardware_virtualization"] = true
	diff := memoryLimitTestPlan(t, r, state, cfg)
	// Terraform applies ignore_changes before handing the effective plan to the
	// SDK. Config still says -1, but the effective plan retains 4 GiB.
	diff.Attributes["memory_limit"] = &terraform.ResourceAttrDiff{Old: fmt.Sprint(g4), New: fmt.Sprint(g4)}
	a := &memoryLimitAPI{limit: g4}
	c := a.client(t)
	next, diags := r.Apply(context.Background(), state, diff, c)
	if diags.HasError() || len(a.patches) != 1 || a.limit != g4 || next.Attributes["memory_limit"] != fmt.Sprint(g4) {
		t.Fatalf("ignored configuration must not override effective plan: state=%v patches=%v diags=%v", next, a.patches, diags)
	}
	// A subsequent console change is read, and a managed limit becomes an
	// actionable diff again. Use the actual Refresh + Diff + Apply sequence.
	a.limit = g2
	next.RawState, _ = next.AttrsAsObjectValue(r.CoreConfigSchema().ImpliedType())
	refreshed, diags := r.RefreshWithoutUpgrade(context.Background(), next, c)
	if diags.HasError() || refreshed.Attributes["memory_limit"] != fmt.Sprint(g2) {
		t.Fatalf("did not read drift: %v %v", refreshed, diags)
	}
	cfg["memory_limit"] = g4
	refreshed.RawState, _ = refreshed.AttrsAsObjectValue(r.CoreConfigSchema().ImpliedType())
	repair := memoryLimitTestPlan(t, r, refreshed, cfg)
	if change := repair.Attributes["memory_limit"]; change == nil || change.New == change.Old {
		t.Fatal("console drift must schedule an update")
	}
	_, diags = r.Apply(context.Background(), refreshed, repair, c)
	if diags.HasError() || a.limit != g4 || len(a.patches) != 2 || a.powers != 0 {
		t.Fatalf("drift repair failed: limit=%d patches=%v diags=%v", a.limit, a.patches, diags)
	}
}

func TestVMwareMemoryLimitPreflight(t *testing.T) {
	for _, value := range []int{0, -2, vmwareMiB + 1, g2} {
		r := resourceVirtualMachine()
		// Bypass plan-time diagnostics to exercise the runtime backstop.
		r.CustomizeDiff = nil
		cfg := memoryLimitTestConfig()
		cfg["memory_limit"] = value
		cfg["memory_reservation"] = g4
		state := &terraform.InstanceState{}
		calls := 0
		c := newBucketReadTestClient(t, func(w http.ResponseWriter, _ *http.Request) { calls++; w.WriteHeader(400) })
		_, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), c)
		if !diags.HasError() || calls != 0 {
			t.Fatalf("invalid limit %d must be refused before deployment: %v calls=%d", value, diags, calls)
		}
	}
}

func TestVMwareMemoryLimitUnknownApply(t *testing.T) {
	r := resourceVirtualMachine()
	state := memoryLimitTestState(t, r, map[string]interface{}{"memory_limit": g4})
	cfg := memoryLimitTestConfig()
	cfg["memory_limit"] = -1
	diff := memoryLimitTestPlan(t, r, state, cfg)
	values := diff.RawConfig.AsValueMap()
	values["memory_limit"] = cty.UnknownVal(cty.Number)
	diff.RawConfig = cty.ObjectVal(values)
	a := &memoryLimitAPI{limit: g4}
	_, diags := r.Apply(context.Background(), state, diff, a.client(t))
	if !diags.HasError() || len(a.patches) != 0 {
		t.Fatalf("unresolved intent must fail before mutation: %v %v", diags, a.patches)
	}
}

func TestVMwareMemoryLimitFailedCreateRetainsIdentity(t *testing.T) {
	r := resourceVirtualMachine()
	r.CreateWithoutTimeout = func(ctx context.Context, d *schema.ResourceData, meta interface{}) (diags diag.Diagnostics) {
		_, recoverLimit := vmwareTrackMemoryAllocation(ctx, d, getClient(meta))
		defer recoverLimit(&diags)
		// Deployment accepted and the identity recovered, but no authoritative
		// sizing read was possible. Do not invent memory_limit=0 via Set(nil).
		d.SetId("vm-1")
		return diag.Errorf("deployment activity failed")
	}
	cfg := memoryLimitTestConfig()
	cfg["memory_limit"] = -1
	state := &terraform.InstanceState{}
	c := newBucketReadTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(400) })
	next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), c)
	// Resource.Apply returns the error and identity; Terraform Core, above this
	// SDK entry point, is responsible for tainting failed creates.
	if !diags.HasError() || next == nil || next.ID != "vm-1" {
		t.Fatalf("failed create must remain tracked: %v %v", next, diags)
	}
	if value, exists := next.Attributes["memory_limit"]; exists {
		t.Fatalf("failed create must not persist unobserved limit: %s", value)
	}
}

func TestVMwareMemoryLimitMissingMetadataUpdate(t *testing.T) {
	for _, contradiction := range []bool{false, true} {
		r := resourceVirtualMachine()
		state := memoryLimitTestState(t, r, nil)
		cfg := memoryLimitTestConfig()
		cfg["memory_limit"] = -1
		a := &memoryLimitAPI{missing: true, contradiction: contradiction}
		next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
		if !diags.HasError() || len(a.patches) != 0 || next.ID != "vm-1" {
			t.Fatalf("invalid metadata must refuse before mutation: %v %v", next, diags)
		}
		if value, exists := next.Attributes["memory_limit"]; exists {
			t.Fatalf("invented limit %s", value)
		}
	}
}

func TestVMwareMemoryLimitCloudInitPreflight(t *testing.T) {
	r := resourceVirtualMachine()
	state := memoryLimitTestState(t, r, map[string]interface{}{
		"memory_limit": -1, "cloud_init": map[string]interface{}{"user-data": "b2xk"},
	})
	cfg := memoryLimitTestConfig()
	cfg["memory_limit"] = -1
	cfg["cloud_init"] = map[string]interface{}{"user-data": "bmV3"}
	cfg["allow_vm_restart"] = true
	a := &memoryLimitAPI{missing: true}
	next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
	if !diags.HasError() || len(a.patches) != 0 || a.powers != 0 || next.Attributes["power_state"] != "on" {
		t.Fatalf("cloud-init must fail before downtime/writes on missing metadata: %v %v", next, diags)
	}
	if !strings.Contains(fmt.Sprint(diags), "memory limit metadata") {
		t.Fatalf("expected allocation preflight, got %v", diags)
	}
}

func TestVMwareMemoryLimitCreateReservationPreflight(t *testing.T) {
	r := resourceVirtualMachine()
	r.CreateWithoutTimeout = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		d.SetId("vm-1")
		return vmwareCreateSizingPatch(ctx, getClient(meta), d)
	}
	cfg := memoryLimitTestConfig()
	cfg["memory_reservation"] = g4
	a := &memoryLimitAPI{limit: g2}
	state := &terraform.InstanceState{}
	_, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
	if !diags.HasError() || len(a.patches) != 0 || a.powers != 0 || a.reads != 1 {
		t.Fatalf("inherited finite limit must be checked before reservation PATCH: %v, patches=%v, reads=%d", diags, a.patches, a.reads)
	}
}

func TestVMwareMemoryLimitLaterFailureKeepsObservedChanges(t *testing.T) {
	r := resourceVirtualMachine()
	state := memoryLimitTestState(t, r, map[string]interface{}{"memory_limit": g4, "memory_reservation": g2})
	cfg := memoryLimitTestConfig()
	cfg["memory_limit"] = -1
	cfg["memory_reservation"] = 0
	cfg["name"] = "new-name"
	a := &memoryLimitAPI{limit: g4, reservation: g2, outcome: "later rename failed"}
	next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
	if !diags.HasError() || len(a.patches) != 1 || a.limit != -1 || a.reservation != 0 {
		t.Fatalf("expected allocation success then rename failure: %v %v", a.patches, diags)
	}
	if a.patches[0]["memoryReservation"] != float64(0) {
		t.Fatal("explicit zero reservation must be serialized")
	}
	if next.Attributes["memory_limit"] != "-1" || next.Attributes["memory_reservation"] != "0" {
		t.Fatalf("recovery must keep successful observed changes: %v", next)
	}
}

func TestVMwareReservationRetry(t *testing.T) {
	for _, outcome := range []string{"rejected", "activity failed"} {
		for _, resize := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/resize=%t", outcome, resize), func(t *testing.T) {
				ctx := context.Background()
				r := resourceVirtualMachine()
				state := memoryLimitTestState(t, r, map[string]any{"memory_limit": g4, "memory_reservation": g1, "memory_hot_add_enabled": true})
				cfg := memoryLimitTestConfig()
				cfg["memory_reservation"] = g2
				cfg["memory_hot_add_enabled"] = true
				if resize {
					cfg["memory"] = g4
				}
				a := &memoryLimitAPI{limit: g4, reservation: g1, memory: g2, hotAdd: true, outcome: outcome}
				c := a.client(t)
				failed, diags := r.Apply(ctx, state, memoryLimitTestPlan(t, r, state, cfg), c)
				if !diags.HasError() || len(a.patches) != 1 || a.patches[0]["memoryReservation"] != float64(g2) || a.reservation != g1 || failed == nil || failed.ID != "vm-1" {
					t.Fatalf("expected a failed reservation write: %v %v", diags, a.patches)
				}
				if got := failed.Attributes["memory_reservation"]; got != fmt.Sprint(g1) {
					t.Errorf("failed apply recorded reservation %q, want %d", got, g1)
				}
				a.outcome = "success"
				failed.RawState, _ = failed.AttrsAsObjectValue(r.CoreConfigSchema().ImpliedType())
				refreshed, diags := r.RefreshWithoutUpgrade(ctx, failed, c)
				if diags.HasError() {
					t.Fatal(diags)
				}
				refreshed.RawState, _ = refreshed.AttrsAsObjectValue(r.CoreConfigSchema().ImpliedType())
				retry := memoryLimitTestPlan(t, r, refreshed, cfg)
				if change := retry.Attributes["memory_reservation"]; change == nil || change.Old != fmt.Sprint(g1) || change.New != fmt.Sprint(g2) {
					t.Errorf("missing reservation retry: %+v", change)
				}
				next, diags := r.Apply(ctx, refreshed, retry, c)
				if diags.HasError() || len(a.patches) != 2 || a.patches[1]["memoryReservation"] != float64(g2) || a.reservation != g2 || a.memory != cfg["memory"] || a.powers != 0 || next.Attributes["memory_reservation"] != fmt.Sprint(g2) {
					t.Fatalf("retry failed: %v patches=%v", diags, a.patches)
				}
				if diff := memoryLimitTestPlan(t, r, next, cfg); !diff.Empty() {
					t.Fatalf("did not converge: %v", diff)
				}
			})
		}
	}
}

func TestVMwareReservationFirstWriteFailure(t *testing.T) {
	r := resourceVirtualMachine()
	state := memoryLimitTestState(t, r, nil)
	cfg := memoryLimitTestConfig()
	cfg["memory_reservation"] = g1
	a := &memoryLimitAPI{missing: true, outcome: "rejected"}
	next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
	if !diags.HasError() || len(a.patches) != 1 || next == nil || next.ID != "vm-1" {
		t.Fatalf("expected a rejected first write: %v %v", diags, a.patches)
	}
	if value, set := next.Attributes["memory_reservation"]; set {
		t.Fatalf("failed write invented a prior reservation: %q", value)
	}
	if change := memoryLimitTestPlan(t, r, next, cfg).Attributes["memory_reservation"]; change == nil || change.New != fmt.Sprint(g1) {
		t.Fatalf("missing first write retry: %+v", change)
	}
}

func TestVMwareReservationIgnoredDuringSizing(t *testing.T) {
	for _, prior := range []map[string]any{nil, {"memory_reservation": g1}} {
		r := resourceVirtualMachine()
		state := memoryLimitTestState(t, r, prior)
		planned := memoryLimitTestConfig()
		planned["expose_hardware_virtualization"] = true
		if prior != nil {
			planned["memory_reservation"] = g1
		}
		diff := memoryLimitTestPlan(t, r, state, planned)
		// Terraform retains the old value (including null) in the effective
		// plan but the original configuration still contains the new value.
		diff.RawPlan = diff.RawConfig
		planned["memory_reservation"] = g2
		diff.RawConfig = ctyFromJSON(t, r.CoreConfigSchema().ImpliedType(), planned)
		a := &memoryLimitAPI{limit: g4, reservation: g1}
		_, diags := r.Apply(context.Background(), state, diff, a.client(t))
		if diags.HasError() || len(a.patches) != 1 {
			t.Fatalf("expected a sizing update: %v %v", diags, a.patches)
		}
		got, sent := a.patches[0]["memoryReservation"]
		if sent != (prior != nil) || (sent && got != float64(g1)) {
			t.Fatalf("ignored reservation changed: prior=%v patch=%v", prior, a.patches[0])
		}
	}
}

func TestVMwareReservationWithoutLimitMetadata(t *testing.T) {
	for _, create := range []bool{true, false} {
		t.Run(fmt.Sprintf("create=%t", create), func(t *testing.T) {
			r := resourceVirtualMachine()
			state := memoryLimitTestState(t, r, map[string]any{"memory_reservation": g1})
			if create {
				state = &terraform.InstanceState{}
				r.CreateWithoutTimeout = func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
					d.SetId("vm-1")
					return vmwareCreateSizingPatch(ctx, getClient(meta), d)
				}
			}
			cfg := memoryLimitTestConfig()
			cfg["memory_reservation"] = g2
			a := &memoryLimitAPI{missing: true, reservation: g1}
			next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
			if diags.HasError() || len(a.patches) != 1 || a.patches[0]["memoryReservation"] != float64(g2) || next.Attributes["memory_reservation"] != fmt.Sprint(g2) {
				t.Fatalf("reservation should reach the API: %v patches=%v", diags, a.patches)
			}
			if _, present := next.Attributes["memory_limit"]; present || a.patches[0]["limitedMemory"] != nil || a.patches[0]["memoryUnlimitedEnabled"] != nil {
				t.Fatalf("invented a limit: %v %v", next, a.patches)
			}
		})
	}
}

func TestVMwareMemoryLimitConfiguredReservation(t *testing.T) {
	for _, omit := range []bool{false, true} {
		t.Run(fmt.Sprintf("missingLiveReservation=%t", omit), func(t *testing.T) {
			r := resourceVirtualMachine()
			state := memoryLimitTestState(t, r, map[string]any{"memory_limit": g4, "memory_reservation": g1})
			cfg := memoryLimitTestConfig()
			cfg["memory_reservation"] = g1
			cfg["memory_limit"] = g2
			a := &memoryLimitAPI{limit: g4, reservation: g4, omitReservation: omit}
			next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
			if diags.HasError() || len(a.patches) != 1 || a.powers != 0 || a.patches[0]["limitedMemory"] != float64(g2) || a.patches[0]["memoryReservation"] != float64(g1) {
				t.Fatalf("expected a single PATCH with the configured allocation: %v %v", diags, a.patches)
			}
			if diff := memoryLimitTestPlan(t, r, next, cfg); !diff.Empty() {
				t.Fatalf("allocation did not converge: %v", diff)
			}
		})
	}
}

func TestVMwareMemoryLimitReservationMetadata(t *testing.T) {
	for _, test := range []string{"rename", "hardware", "change reservation", "contradictory limit"} {
		t.Run(test, func(t *testing.T) {
			r := resourceVirtualMachine()
			state := memoryLimitTestState(t, r, map[string]any{"memory_limit": g4, "memory_reservation": g1})
			cfg := memoryLimitTestConfig()
			cfg["memory_reservation"] = g1
			a := &memoryLimitAPI{missing: true, reservation: g1}
			switch test {
			case "rename":
				a.outcome = "rename"
				cfg["name"] = "new-name"
			case "hardware":
				a.contradiction = true
				cfg["expose_hardware_virtualization"] = true
			case "change reservation":
				cfg["memory_reservation"] = g2
			case "contradictory limit":
				state = memoryLimitTestState(t, r, map[string]any{"memory_reservation": g1})
				a.contradiction = true
				cfg["memory_reservation"] = g2
			}
			next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
			if test == "change reservation" || test == "contradictory limit" {
				want := "memory limit metadata"
				if test == "contradictory limit" {
					want = "inconsistent memory limit"
				}
				if !diags.HasError() || !strings.Contains(fmt.Sprint(diags), want) || len(a.patches) != 0 || a.powers != 0 {
					t.Fatalf("unsafe allocation: %v patches=%v", diags, a.patches)
				}
				return
			}
			if diags.HasError() || len(diags) == 0 || diags[0].Severity != diag.Warning || a.powers != 0 || next.Attributes["memory_limit"] != fmt.Sprint(g4) || next.Attributes["memory_reservation"] != fmt.Sprint(g1) {
				t.Fatalf("unrelated update should retain allocation and warn: %v %v", next, diags)
			}
			if test == "rename" && (a.renames != 1 || len(a.patches) != 0 || next.Attributes["name"] != "new-name") {
				t.Fatalf("expected only a rename: %v %v", next, a.patches)
			}
			if test == "hardware" {
				if len(a.patches) != 1 {
					t.Fatalf("missing hardware update: %v", a.patches)
				}
				if a.patches[0]["memoryReservation"] != float64(g1) {
					t.Fatal("sizing update dropped an explicit reservation")
				}
			}
		})
	}
}

func TestVMwareMemoryLimitUnrelatedUpdateWithoutMetadata(t *testing.T) {
	r := resourceVirtualMachine()
	state := memoryLimitTestState(t, r, map[string]any{"memory_limit": g4})
	cfg := memoryLimitTestConfig()
	cfg["expose_hardware_virtualization"] = true
	a := &memoryLimitAPI{missing: true}
	next, diags := r.Apply(context.Background(), state, memoryLimitTestPlan(t, r, state, cfg), a.client(t))
	if diags.HasError() || len(diags) == 0 || diags[0].Severity != diag.Warning || len(a.patches) != 1 || next.Attributes["memory_limit"] != fmt.Sprint(g4) {
		t.Fatalf("unrelated update should retain limit and warn: %v %v %v", next, diags, a.patches)
	}
	for _, field := range []string{"memoryReservation", "limitedMemory", "memoryUnlimitedEnabled"} {
		if _, ok := a.patches[0][field]; ok {
			t.Errorf("unrequested allocation field: %s", field)
		}
	}
}

func TestVMwareMemoryLimitUnmanagedAnomaly(t *testing.T) {
	for _, prior := range []map[string]any{nil, {"memory_limit": g2}} {
		r := resourceVirtualMachine()
		state := memoryLimitTestState(t, r, prior)
		a := &memoryLimitAPI{contradiction: true}
		next, diags := r.RefreshWithoutUpgrade(context.Background(), state, a.client(t))
		if diags.HasError() || len(diags) == 0 || diags[0].Severity != diag.Warning || !strings.Contains(diags[0].Summary, "memory_limit") {
			t.Fatalf("unmanaged refresh must warn: %v", diags)
		}
		if next.Attributes["memory_limit"] != state.Attributes["memory_limit"] {
			t.Fatalf("changed limit despite invalid observation: %v", next)
		}
	}
}
