package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const vmwareMiB = 1024 * 1024

func validateVMwareMemoryLimit(value interface{}, key string) ([]string, []error) {
	v := value.(int)
	if v != -1 && (v <= 0 || v%vmwareMiB != 0) {
		return nil, []error{fmt.Errorf("%s must be -1 (unlimited) or a positive whole number of MiB expressed in bytes", key)}
	}
	return nil, nil
}

func vmwareRawAttribute(raw cty.Value, name string) cty.Value {
	if raw.IsNull() || !raw.IsKnown() || !raw.Type().HasAttribute(name) {
		return cty.NullVal(cty.Number)
	}
	return raw.GetAttr(name)
}

// Raw config establishes presence; the effective plan supplies the value, so
// lifecycle.ignore_changes is honored even when configuration differs from it.
func vmwareConfiguredMemoryLimit(d *schema.ResourceData) (*int, error) {
	v := vmwareRawAttribute(d.GetRawConfig(), "memory_limit")
	if v.IsNull() {
		return nil, nil
	}
	if !v.IsKnown() {
		return nil, fmt.Errorf("memory_limit must be known before applying the virtual machine configuration")
	}
	limit := d.Get("memory_limit").(int)
	if _, errs := validateVMwareMemoryLimit(limit, "memory_limit"); len(errs) != 0 {
		return nil, errs[0]
	}
	return &limit, nil
}

func vmwareMemoryLimitConfigCheck(d *schema.ResourceData) error {
	limit, err := vmwareConfiguredMemoryLimit(d)
	if err != nil {
		return err
	}
	if limit != nil && *limit >= 0 && *limit < d.Get("memory_reservation").(int) {
		return fmt.Errorf("memory_limit must be greater than or equal to memory_reservation")
	}
	return nil
}

func vmwareMemoryLimitDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if vmwareRawAttribute(d.GetRawConfig(), "memory_limit").IsNull() || !d.NewValueKnown("memory_limit") {
		return nil
	}
	limit := d.Get("memory_limit").(int)
	if _, errs := validateVMwareMemoryLimit(limit, "memory_limit"); len(errs) != 0 {
		return errs[0]
	}
	if limit >= 0 && d.NewValueKnown("memory_reservation") && limit < d.Get("memory_reservation").(int) {
		return fmt.Errorf("memory_limit must be greater than or equal to memory_reservation")
	}
	return nil
}

// An explicit unlimited flag can accompany an empty byte count (0 or -1).
// Without the flag, only -1 means unlimited. Zero alone is a finite zero.
// Absence of both fields is never evidence of unlimited memory.
func vmwareObservedMemoryLimit(vm *client.VirtualMachine) (*int, error) {
	if vm == nil {
		return nil, fmt.Errorf("cannot read memory_limit from an absent virtual machine")
	}
	if vm.MemoryUnlimitedEnabled != nil && *vm.MemoryUnlimitedEnabled {
		if vm.LimitedMemory != nil && *vm.LimitedMemory != 0 && *vm.LimitedMemory != -1 {
			return nil, fmt.Errorf("inconsistent memory limit response: unlimited conflicts with limitedMemory")
		}
		limit := -1
		return &limit, nil
	}
	if vm.LimitedMemory != nil {
		if *vm.LimitedMemory == -1 && vm.MemoryUnlimitedEnabled == nil {
			return vm.LimitedMemory, nil
		}
		if *vm.LimitedMemory < 0 {
			return nil, fmt.Errorf("invalid negative limitedMemory in the API response")
		}
		return vm.LimitedMemory, nil
	}
	if vm.MemoryUnlimitedEnabled != nil {
		return nil, fmt.Errorf("incomplete memory limit response: unlimited is false but limitedMemory is absent")
	}
	return nil, nil
}

func vmwarePriorMemoryLimit(d *schema.ResourceData) *int {
	v := vmwareRawAttribute(d.GetRawState(), "memory_limit")
	if v.IsKnown() && !v.IsNull() {
		n, _ := v.AsBigFloat().Int64()
		limit := int(n)
		return &limit
	}
	return nil
}

type vmwareMemoryLimitContextKey struct{}
type vmwareMemoryLimitObservation struct{ value *int }

// One observation owner spans Create and its customization Update. Capture an
// authoritative pre-write value so an unavailable recovery read cannot promote
// the planned value to observed state after a rejected PATCH/activity.
func vmwareTrackMemoryLimit(ctx context.Context, d *schema.ResourceData, c *client.Client) (context.Context, func(*diag.Diagnostics)) {
	if _, nested := ctx.Value(vmwareMemoryLimitContextKey{}).(*vmwareMemoryLimitObservation); nested {
		return ctx, func(*diag.Diagnostics) {}
	}
	observation := &vmwareMemoryLimitObservation{value: vmwarePriorMemoryLimit(d)}
	ctx = context.WithValue(ctx, vmwareMemoryLimitContextKey{}, observation)
	managed := !vmwareRawAttribute(d.GetRawConfig(), "memory_limit").IsNull()
	return ctx, func(diags *diag.Diagnostics) {
		if !managed || !diags.HasError() || d.Id() == "" {
			return
		}
		// Recovery is bounded even when the apply context has been cancelled.
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if vm, err := c.Compute().VirtualMachine().Read(recovery, d.Id()); err == nil {
			if observed, err := vmwareObservedMemoryLimit(vm); err == nil && observed != nil {
				observation.value = observed
			}
		}
		if observation.value != nil {
			if err := d.Set("memory_limit", *observation.value); err != nil {
				*diags = append(*diags, diag.FromErr(err)...)
			}
		} else {
			// SDKv2 Set(nil) invents a scalar zero. With no observation at all,
			// retain the prior state instead. A failed create retains its new ID
			// and Terraform taints the failed create, keeping it destroyable.
			d.Partial(true)
		}
	}
}

func vmwareRememberMemoryLimit(ctx context.Context, value *int) {
	if observation, ok := ctx.Value(vmwareMemoryLimitContextKey{}).(*vmwareMemoryLimitObservation); ok && value != nil {
		observation.value = value
	}
}

func vmwareReadMemoryLimit(ctx context.Context, d *schema.ResourceData, vm *client.VirtualMachine) (*int, error) {
	observed, err := vmwareObservedMemoryLimit(vm)
	if err != nil {
		return nil, err
	}
	if observed == nil && (vmwarePriorMemoryLimit(d) != nil || !vmwareRawAttribute(d.GetRawConfig(), "memory_limit").IsNull()) {
		return nil, fmt.Errorf("the API did not return memory limit metadata; cannot refresh memory_limit safely")
	}
	vmwareRememberMemoryLimit(ctx, observed)
	return observed, nil
}

// Only write a reservation on creation or an explicit change. An unchanged
// declaration can differ from the live reservation, which is not refreshed.
func vmwareReservationToApply(d *schema.ResourceData) *int {
	v := vmwareRawAttribute(d.GetRawConfig(), "memory_reservation")
	if v.IsNull() || !v.IsKnown() {
		return nil
	}
	if !d.IsNewResource() && !d.HasChange("memory_reservation") {
		// SDKv2 collapses null and zero in GetChange. An explicit reset of
		// an inherited reservation is visible in the effective plan only.
		prior := vmwareRawAttribute(d.GetRawState(), "memory_reservation")
		planned := vmwareRawAttribute(d.GetRawPlan(), "memory_reservation")
		if !prior.IsNull() || planned.IsNull() || !planned.IsKnown() {
			return nil
		}
	}
	reservation := d.Get("memory_reservation").(int)
	return &reservation
}

// Validate the resulting allocation using explicit intent plus authoritative
// live values. This also covers a reservation increase with an omitted limit.
func vmwarePrepareMemoryLimit(ctx context.Context, d *schema.ResourceData, live *client.VirtualMachine) (bool, error) {
	desired, err := vmwareConfiguredMemoryLimit(d)
	if err != nil {
		return false, err
	}
	reservation := vmwareReservationToApply(d)
	if desired == nil && reservation == nil {
		// This apply sends neither allocation field. The final read reports
		// any missing or inconsistent metadata without inventing a value.
		return false, nil
	}
	observed, err := vmwareReadMemoryLimit(ctx, d, live)
	if err != nil {
		return false, err
	}
	if observed == nil {
		return false, fmt.Errorf("the API did not return memory limit metadata; refusing to change the memory allocation")
	}
	effective := observed
	if desired != nil {
		effective = desired
	}
	if reservation == nil {
		reservation = live.MemoryReservation
	}
	if *effective >= 0 {
		if desired != nil && reservation == nil {
			return false, fmt.Errorf("the API did not return memoryReservation; cannot validate memory_limit safely")
		}
		if reservation != nil && *effective < *reservation {
			return false, fmt.Errorf("memory_limit must be greater than or equal to the effective memory reservation")
		}
	}
	return desired != nil && *desired != *observed, nil
}

func vmwareSetMemoryAllocationRequest(d *schema.ResourceData, req *client.UpdateVirtualMachineRequest) {
	req.MemoryReservation = vmwareReservationToApply(d)
	if limit, err := vmwareConfiguredMemoryLimit(d); err == nil && limit != nil {
		unlimited := *limit == -1
		req.MemoryUnlimitedEnabled = &unlimited
		if !unlimited {
			req.LimitedMemory = limit
		}
	}
}
