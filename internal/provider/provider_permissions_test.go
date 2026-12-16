package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestSnapshotPermissionAlternatives(t *testing.T) {
	r := New("test")().ResourcesMap["cloudtemple_public_cloud_vm_snapshot"]
	want := "To manage this resource you will need the following roles:\n" +
		"  - `public_cloud_vm_instances_management` or `public_cloud_vm_instances_snapshot`\n" +
		"  - `public_cloud_vm_instances_read`\n" +
		"  - `activity_read`"
	if !strings.HasSuffix(r.Description, want) {
		t.Fatalf("snapshot permissions must allow either write role while requiring read and activity roles; got:\n%s", r.Description)
	}
}

func TestDocumentPermissions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		roles []string
		want  string
	}{
		{"single", []string{"read"}, "Description\n\nTo query this datasource you will need the `read` role."},
		{"multiple", []string{"read", "write"}, "Description\n\nTo query this datasource you will need the following roles:\n  - `read`\n  - `write`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &schema.Resource{Description: "  Description\n"}
			documentPermissions("To query this datasource", r, tc.roles...)
			if r.Description != tc.want {
				t.Fatalf("got %q, want %q", r.Description, tc.want)
			}
		})
	}
}
