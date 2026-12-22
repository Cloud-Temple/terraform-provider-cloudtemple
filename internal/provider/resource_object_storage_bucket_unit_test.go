package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cloud-temple/terraform-provider-cloudtemple/internal/client"
	"github.com/golang-jwt/jwt/v4"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func newBucketReadTestClient(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	c, err := client.NewClient(&client.Config{
		Address: "https://objects.example.test",
		Transport: fakeRoundTripper{fn: func(r *http.Request) (*http.Response, error) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, r)
			return response.Result(), nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c.SavedToken = &jwt.Token{Claims: jwt.MapClaims{"exp": float64(time.Now().Add(time.Hour).Unix())}}
	return c
}

// Import starts with only an ID: name must be recovered by the read, without
// ever requesting the bucket list or writing to the platform (#552).
func TestObjectStorageBucketImport(t *testing.T) {
	for _, tc := range []struct {
		name       string
		accessType string
		versioning string
		priorName  string
	}{
		{name: "private", accessType: "private", versioning: "Disabled"},
		{name: "custom", accessType: "custom", versioning: "Disabled"},
		{name: "versioned", accessType: "private", versioning: "Enabled"},
		{name: "refresh uses the ID", accessType: "private", versioning: "Suspended", priorName: "another-bucket"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			c := newBucketReadTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.Method+" "+r.URL.Path)
				if r.Method != http.MethodGet {
					t.Errorf("import must not write: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				switch r.URL.Path {
				case "/storage/object/v1/buckets/my-bucket":
					// The API's database UUID differs from the bucket name used
					// as the Terraform identity and in endpoint paths.
					_, _ = fmt.Fprintf(w, `{"id":"12345678-1234-1234-1234-123456789abc","name":"my-bucket","namespace":"tenant-ns","consoleAccess":true,"vmiAccess":false,"accessType":%q,"versioning":%q,"endpoint":"https://objects.example.test/my-bucket","totalObjects":3,"tags":[{"key":"env","value":"test"}]}`, tc.accessType, tc.versioning)
				case "/storage/object/v1/buckets/my-bucket/storage_accounts":
					_, _ = w.Write([]byte(`[{"id":"account-id","name":"account-1","role":"READ"}]`))
				case "/storage/object/v1/buckets/":
					// Reproduce the API response behind the original decode error.
					_, _ = w.Write([]byte(`[{"id":"my-bucket","name":"my-bucket"}]`))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			res := resourceBucket()
			d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{"name": tc.priorName})
			d.SetId("my-bucket")
			ctx := context.Background()
			imported, err := res.Importer.StateContext(ctx, d, c)
			if err != nil || len(imported) != 1 || imported[0].Id() != "my-bucket" {
				t.Fatalf("import did not preserve the bucket identity: imported=%v, err=%v", imported, err)
			}
			d = imported[0]
			if diags := res.ReadContext(ctx, d, c); diags.HasError() {
				t.Fatalf("import refresh failed: %v", diags)
			}
			for key, want := range map[string]interface{}{
				"name": "my-bucket", "access_type": tc.accessType, "versioning": tc.versioning,
				"console_access": true, "vmi_access": false,
				"namespace": "tenant-ns", "endpoint": "https://objects.example.test/my-bucket", "total_objects": 3,
				"tags.0.key": "env", "tags.0.value": "test",
			} {
				if got := d.Get(key); got != want {
					t.Errorf("%s = %v, want %v", key, got, want)
				}
			}
			acl := d.Get("acl_entry").(*schema.Set).List()
			wantACL := []interface{}{map[string]interface{}{"storage_account": "account-1", "role": "READ"}}
			if !reflect.DeepEqual(acl, wantACL) {
				t.Errorf("ACL = %v, want %v", acl, wantACL)
			}
			if d.Id() != "my-bucket" {
				t.Errorf("refresh changed the bucket identity to %q", d.Id())
			}
			state := d.State()
			if state.ID != "my-bucket" || state.Attributes["id"] != "my-bucket" {
				t.Fatalf("serialized state must keep the bucket name as its ID: %v", state)
			}
			wantRequests := []string{"GET /storage/object/v1/buckets/my-bucket", "GET /storage/object/v1/buckets/my-bucket/storage_accounts"}
			if !reflect.DeepEqual(requests, wantRequests) {
				t.Errorf("requests = %v, want %v", requests, wantRequests)
			}
			// Reload the serialized state as on the next Terraform refresh:
			// the API UUID must never become the endpoint's bucket name.
			requests = nil
			if diags := res.ReadContext(ctx, res.Data(state), c); diags.HasError() {
				t.Fatalf("refresh after import failed: %v", diags)
			}
			if !reflect.DeepEqual(requests, wantRequests) {
				t.Errorf("refresh requests = %v, want %v", requests, wantRequests)
			}
		})
	}
}

func TestObjectStorageBucketImportReadFailureKeepsID(t *testing.T) {
	for _, tc := range []struct {
		name       string
		storedUUID bool
		status     int
		listStatus int
		listBody   string
		wantError  string
	}{
		{name: "forbidden but listed", status: 403, listStatus: 200, listBody: `[{"name":"my-bucket"}]`, wantError: `object storage bucket "my-bucket" could not be read but is still listed`},
		{name: "forbidden and omitted", status: 403, listStatus: 200, listBody: `[]`, wantError: "its deletion could not be confirmed"},
		{name: "forbidden and partial listing", status: 403, listStatus: 206, listBody: `[]`, wantError: "the listing failed"},
		{name: "stored UUID missing by name", storedUUID: true, status: 404, listStatus: 200, listBody: `[]`, wantError: "terraform state rm"},
		{name: "stored UUID forbidden but listed", storedUUID: true, status: 403, listStatus: 200, listBody: `[{"name":"my-bucket"}]`, wantError: "is still listed"},
		{name: "not found", status: 404, listStatus: 200, listBody: `[]`, wantError: "its deletion could not be confirmed"},
		{name: "server error", status: 500, wantError: "failed to read bucket"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			c := newBucketReadTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.Method+" "+r.URL.Path)
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/storage/object/v1/buckets/my-bucket":
					w.WriteHeader(tc.status)
				case r.Method == http.MethodGet && r.URL.Path == "/storage/object/v1/buckets" && tc.listStatus != 0:
					w.WriteHeader(tc.listStatus)
					_, _ = w.Write([]byte(tc.listBody))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			res := resourceBucket()
			id := "my-bucket"
			var attrs map[string]any
			if tc.storedUUID {
				id = "12345678-1234-1234-1234-123456789abc"
				attrs = map[string]any{"name": "my-bucket"}
			}
			d := schema.TestResourceDataRaw(t, res.Schema, attrs)
			d.SetId(id)
			diags := res.ReadContext(context.Background(), d, c)
			if !diags.HasError() || !strings.Contains(fmt.Sprint(diags), tc.wantError) {
				t.Fatalf("expected %q, got %v", tc.wantError, diags)
			}
			if d.Id() != id {
				t.Fatalf("failed refresh lost bucket identity: %q", d.Id())
			}
			wantRequests := []string{"GET /storage/object/v1/buckets/my-bucket"}
			if tc.listStatus != 0 {
				wantRequests = append(wantRequests, "GET /storage/object/v1/buckets")
			}
			if !reflect.DeepEqual(requests, wantRequests) {
				t.Errorf("requests = %v, want %v", requests, wantRequests)
			}
		})
	}
}

// TestBuildBucketIPWhitelist pins the mapping from the `whitelist` attribute to
// the `ipWhiteList` entries sent on create and update: every CIDR, in order,
// duplicates kept, each entry carrying only its CIDR. This list is the bucket's
// whole access boundary, and the acceptance test that also covers it is not run
// in CI.
func TestBuildBucketIPWhitelist(t *testing.T) {
	t.Run("maps every CIDR, in order, to an entry carrying only that CIDR", func(t *testing.T) {
		d := schema.TestResourceDataRaw(t, resourceBucket().Schema, map[string]interface{}{
			"name":        "bucket-1",
			"access_type": "custom",
			"whitelist":   []interface{}{"10.0.0.0/8", "192.168.1.0/24", "2001:db8::/48", "10.0.0.0/8"},
		})
		got := buildBucketIPWhitelist(d)
		want := []client.IPWhitelistEntry{
			{CIDR: "10.0.0.0/8"},
			{CIDR: "192.168.1.0/24"},
			{CIDR: "2001:db8::/48"},
			{CIDR: "10.0.0.0/8"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected entries:\n got  %+v\n want %+v", got, want)
		}
	})

	// nil and an empty slice serialize the same under `omitempty`: no list is
	// sent, which is what a private or public bucket needs.
	t.Run("no whitelist gives no entry", func(t *testing.T) {
		d := schema.TestResourceDataRaw(t, resourceBucket().Schema, map[string]interface{}{
			"name":        "bucket-1",
			"access_type": "private",
		})
		if got := buildBucketIPWhitelist(d); len(got) != 0 {
			t.Fatalf("expected no entry, got %+v", got)
		}
	})
}

func TestObjectStorageBucketWhitelistAccessType(t *testing.T) {
	r := resourceBucket()
	ty := r.CoreConfigSchema().ImpliedType()
	list := cty.ListVal([]cty.Value{cty.StringVal("192.0.2.0/24")})
	public := cty.StringVal("public")
	private := cty.StringVal("private")
	unresolved := cty.ListVal([]cty.Value{cty.UnknownVal(cty.String)})
	for _, tc := range []struct {
		name              string
		access, whitelist cty.Value
		reject            bool
	}{
		{"public with CIDR", public, list, true},
		{"public with unresolved CIDR", public, unresolved, true},
		{"public omitted", public, cty.NullVal(list.Type()), false},
		{"public empty", public, cty.ListValEmpty(cty.String), false},
		{"public unknown list", public, cty.UnknownVal(list.Type()), false},
		{"private with CIDR", private, list, true},
		{"private with unresolved CIDR", private, unresolved, true},
		{"private omitted", private, cty.NullVal(list.Type()), false},
		{"private empty", private, cty.ListValEmpty(cty.String), false},
		{"private unknown list", private, cty.UnknownVal(list.Type()), false},
		{"unknown access", cty.UnknownVal(cty.String), list, false},
		{"custom", cty.StringVal("custom"), list, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := ctyFromJSON(t, ty, map[string]any{"name": "bucket-1"}).AsValueMap()
			cfg["access_type"], cfg["whitelist"] = tc.access, tc.whitelist
			req := schema.ValidateResourceConfigFuncRequest{RawConfig: cty.ObjectVal(cfg)}
			var resp schema.ValidateResourceConfigFuncResponse
			for _, validate := range r.ValidateRawResourceConfigFuncs {
				validate(context.Background(), req, &resp)
			}
			if resp.Diagnostics.HasError() != tc.reject {
				t.Fatalf("expected rejection=%v, got %v", tc.reject, resp.Diagnostics)
			}
			if tc.reject {
				want := fmt.Sprintf("whitelist must be empty when access_type is '%s'", tc.access.AsString())
				if !strings.Contains(fmt.Sprint(resp.Diagnostics), want) {
					t.Fatalf("expected %q, got %v", want, resp.Diagnostics)
				}
			}
		})
	}
}
