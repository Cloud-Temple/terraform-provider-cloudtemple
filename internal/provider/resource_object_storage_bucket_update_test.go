package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// Exercise the SDK's persisted state, then plan the same configuration again:
// a failed whitelist update must remain visible as a change (#551).
func TestObjectStorageBucketUpdateWhitelistState(t *testing.T) {
	for _, change := range []struct {
		name          string
		oldAccessType string
		oldWhitelist  []interface{}
		newAccessType string
		newWhitelist  []interface{}
	}{
		{"whitelist only", "custom", []interface{}{"10.0.0.0/8", "192.168.1.0/24"}, "custom", []interface{}{"10.0.0.0/8", "10.1.2.3"}},
		{"enable custom access", "private", []interface{}{}, "custom", []interface{}{"10.0.0.0/8"}},
		{"clear custom access", "custom", []interface{}{"10.0.0.0/8"}, "private", []interface{}{}},
		{"access type only", "private", []interface{}{}, "public", []interface{}{}},
	} {
		for _, outcome := range []string{"request failure", "activity failure", "success", "later versioning failure"} {
			t.Run(change.name+"/"+outcome, func(t *testing.T) {
				r := resourceBucket()
				d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
					"name": "bucket-1", "access_type": change.oldAccessType,
					"whitelist": change.oldWhitelist, "versioning": "Suspended",
				})
				d.SetId("bucket-1")
				state := d.State()
				config := map[string]interface{}{
					"name": "bucket-1", "access_type": change.newAccessType,
					"whitelist": change.newWhitelist, "versioning": "Suspended",
				}
				if outcome != "success" {
					config["versioning"] = "Enabled"
				}
				cfg := terraform.NewResourceConfigRaw(config)
				whitelistCalls, activityCalls := 0, 0
				c := newAssignTestClient(t, func(w http.ResponseWriter, req *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch req.Method + " " + req.URL.Path {
					case "PUT /storage/object/v1/buckets/bucket-1/whitelist":
						whitelistCalls++
						var body map[string]any
						if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
							t.Error(err)
						}
						var want []any
						for _, cidr := range change.newWhitelist {
							want = append(want, map[string]any{"cidr": cidr})
						}
						expected := map[string]any{"accessType": change.newAccessType}
						if len(want) > 0 {
							expected["ipWhiteList"] = want
							expected["consoleAccess"] = true
							expected["vmiAccess"] = true
						}
						if !reflect.DeepEqual(body, expected) {
							t.Errorf("unexpected whitelist request: %+v", body)
						}
						if outcome == "request failure" {
							http.Error(w, "Invalid value, must be a valid CIDR.", http.StatusBadRequest)
							return
						}
						w.Header().Set("Location", "act-1")
						w.WriteHeader(http.StatusCreated)
					case "GET /activity/v1/activities/act-1":
						activityCalls++
						if outcome == "activity failure" {
							fmt.Fprint(w, `{"id":"act-1","state":{"failed":{"reason":"Bucket would be reachable by no address"}}}`)
						} else {
							fmt.Fprint(w, `{"id":"act-1","state":{"completed":{}}}`)
						}
					case "PUT /storage/object/v1/buckets/bucket-1/versioning":
						if outcome != "later versioning failure" {
							t.Error("unexpected versioning update")
						}
						http.Error(w, "versioning rejected", http.StatusBadRequest)
					case "GET /storage/object/v1/buckets/bucket-1":
						json.NewEncoder(w).Encode(map[string]any{
							"consoleAccess": change.newAccessType != "public", "vmiAccess": true,
							"id": "bucket-1", "name": "bucket-1", "accessType": change.newAccessType, "versioning": "Suspended",
						})
					case "GET /storage/object/v1/buckets/bucket-1/storage_accounts":
						fmt.Fprint(w, `[]`)
					default:
						t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
						w.WriteHeader(http.StatusBadRequest)
					}
				})
				ctx := context.Background()
				diff, err := r.Diff(ctx, state, cfg, nil)
				if err != nil {
					t.Fatal(err)
				}
				if diff == nil || diff.RequiresNew() {
					t.Fatal("expected an in-place update")
				}
				next, diags := r.Apply(ctx, state, diff, c)
				if diags.HasError() != (outcome != "success") {
					t.Fatalf("unexpected diagnostics: %v", diags)
				}
				failedWhitelist := outcome == "request failure" || outcome == "activity failure"
				if failedWhitelist && !strings.Contains(fmt.Sprint(diags), "failed to update bucket whitelist") {
					t.Fatalf("original whitelist error was lost: %v", diags)
				}
				wantCause := map[string]string{
					"request failure":          "Invalid value, must be a valid CIDR.",
					"activity failure":         "Bucket would be reachable by no address",
					"later versioning failure": "versioning rejected",
				}[outcome]
				if wantCause != "" && !strings.Contains(fmt.Sprint(diags), wantCause) {
					t.Fatalf("original failure cause was lost: %v", diags)
				}
				wantActivityCalls := 1
				if outcome == "request failure" {
					wantActivityCalls = 0
				}
				if whitelistCalls != 1 || activityCalls != wantActivityCalls {
					t.Fatalf("whitelist calls=%d, activity calls=%d", whitelistCalls, activityCalls)
				}
				if next == nil || next.ID != state.ID {
					t.Fatal("update must preserve the bucket ID")
				}
				wantAccessType, wantWhitelist := change.newAccessType, change.newWhitelist
				if failedWhitelist {
					for _, key := range []string{"console_access", "vmi_access"} {
						if _, exists := next.Attributes[key]; exists {
							t.Errorf("failed update invented a consent in legacy state: %s=%s", key, next.Attributes[key])
						}
					}
					wantAccessType, wantWhitelist = change.oldAccessType, change.oldWhitelist
				}
				nextData := r.Data(next)
				if nextData.Get("access_type") != wantAccessType || !reflect.DeepEqual(nextData.Get("whitelist"), wantWhitelist) {
					t.Errorf("persisted access_type=%v whitelist=%v; want %s %v", nextData.Get("access_type"), nextData.Get("whitelist"), wantAccessType, wantWhitelist)
				}
				again, err := r.Diff(ctx, next, cfg, nil)
				if err != nil {
					t.Fatal(err)
				}
				hasAccessDiff := false
				if again != nil {
					for key := range again.Attributes {
						if key == "access_type" || strings.HasPrefix(key, "whitelist.") {
							hasAccessDiff = true
						}
					}
				}
				if hasAccessDiff != failedWhitelist {
					t.Errorf("next plan has access changes=%v; want %v", hasAccessDiff, failedWhitelist)
				}
			})
		}
	}
}
