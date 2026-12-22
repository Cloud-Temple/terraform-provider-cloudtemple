package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

func TestBucketReadRejectsEmptyName(t *testing.T) {
	calls := 0
	c, err := NewClient(&Config{
		Address: "https://objects.example.test",
		Transport: stubRoundTripper{fn: func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`[]`))}, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c.SavedToken = &jwt.Token{Claims: jwt.MapClaims{"exp": float64(time.Now().Add(time.Hour).Unix())}}
	bucket, err := c.ObjectStorage().Bucket().Read(context.Background(), "")
	if err == nil || err.Error() != "bucket name must not be empty" {
		t.Fatalf("expected the empty-name diagnostic, got bucket=%v, err=%v", bucket, err)
	}
	if bucket != nil || calls != 0 {
		t.Fatalf("an empty name must fail before any request: bucket=%v, requests=%d", bucket, calls)
	}
}

// captureBucketWrite records the method, path and decoded JSON body of a bucket
// write, and answers like the API: 201 with the activity id in Location.
func captureBucketWrite(t *testing.T, gotMethod, gotPath *string, gotBody *map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*gotMethod = r.Method
		*gotPath = r.URL.Path
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(raw, gotBody); err != nil {
			t.Errorf("body is not a JSON object: %v (%s)", err, raw)
		}
		w.Header().Set("Location", "activity-id")
		w.WriteHeader(http.StatusCreated)
	}
}

// TestBucketWhitelistBody pins the body sent for a bucket whitelist: the CIDRs
// travel as `ipWhiteList` entries carrying only `cidr`, with no `whitelist` key.
func TestBucketWhitelistBody(t *testing.T) {
	ctx := context.Background()
	entries := []IPWhitelistEntry{{CIDR: "10.0.0.0/8"}, {CIDR: "192.168.1.0/24"}}
	wantEntries := []any{
		map[string]any{"cidr": "10.0.0.0/8"},
		map[string]any{"cidr": "192.168.1.0/24"},
	}

	t.Run("create sends ipWhiteList and never whitelist", func(t *testing.T) {
		var method, path string
		body := map[string]any{}
		c := newPATTestClient(t, captureBucketWrite(t, &method, &path, &body))
		if _, err := c.ObjectStorage().Bucket().Create(ctx, &CreateBucketRequest{
			Name:        "bucket-1",
			AccessType:  "custom",
			IPWhitelist: entries,
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if method != http.MethodPost || path != "/storage/object/v1/buckets" {
			t.Fatalf("unexpected request: %s %s", method, path)
		}
		want := map[string]any{"name": "bucket-1", "accessType": "custom", "ipWhiteList": wantEntries}
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("unexpected body:\n got  %v\n want %v", body, want)
		}
	})

	t.Run("update sends ipWhiteList and never whitelist", func(t *testing.T) {
		var method, path string
		body := map[string]any{}
		c := newPATTestClient(t, captureBucketWrite(t, &method, &path, &body))
		if _, err := c.ObjectStorage().Bucket().UpdateWhitelist(ctx, "bucket-1", &UpdateWhitelistRequest{
			AccessType:  "custom",
			IPWhitelist: entries,
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if method != http.MethodPut || path != "/storage/object/v1/buckets/bucket-1/whitelist" {
			t.Fatalf("unexpected request: %s %s", method, path)
		}
		want := map[string]any{"accessType": "custom", "ipWhiteList": wantEntries}
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("unexpected body:\n got  %v\n want %v", body, want)
		}
	})

	// The API refuses an empty ipWhiteList, so a private or public bucket must
	// send no list at all rather than `[]` or `null`.
	t.Run("no CIDR sends no list on create", func(t *testing.T) {
		var method, path string
		body := map[string]any{}
		c := newPATTestClient(t, captureBucketWrite(t, &method, &path, &body))
		if _, err := c.ObjectStorage().Bucket().Create(ctx, &CreateBucketRequest{
			Name:        "bucket-1",
			AccessType:  "private",
			IPWhitelist: []IPWhitelistEntry{},
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]any{"name": "bucket-1", "accessType": "private"}
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("unexpected body:\n got  %v\n want %v", body, want)
		}
	})

	t.Run("no CIDR sends no list on update", func(t *testing.T) {
		var method, path string
		body := map[string]any{}
		c := newPATTestClient(t, captureBucketWrite(t, &method, &path, &body))
		if _, err := c.ObjectStorage().Bucket().UpdateWhitelist(ctx, "bucket-1", &UpdateWhitelistRequest{
			AccessType:  "private",
			IPWhitelist: []IPWhitelistEntry{},
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]any{"accessType": "private"}
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("unexpected body:\n got  %v\n want %v", body, want)
		}
	})
}

// TestBucketListWhitelist pins the read used by the acceptance tests: the
// CIDRs of GET /buckets/{bucket}/whitelist, and an error on a partial answer.
func TestBucketListWhitelist(t *testing.T) {
	ctx := context.Background()

	t.Run("decodes the CIDRs", func(t *testing.T) {
		var method, path string
		c := newPATTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			method, path = r.Method, r.URL.Path
			_, _ = w.Write([]byte(`["10.0.0.0/8","192.168.1.0/24"]`))
		})
		got, err := c.ObjectStorage().Bucket().ListWhitelist(ctx, "bucket-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if method != http.MethodGet || path != "/storage/object/v1/buckets/bucket-1/whitelist" {
			t.Fatalf("unexpected request: %s %s", method, path)
		}
		if want := []string{"10.0.0.0/8", "192.168.1.0/24"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected CIDRs: got %v, want %v", got, want)
		}
	})

	t.Run("a partial answer is an error", func(t *testing.T) {
		c := newPATTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte(`["10.0.0.0/8"]`))
		})
		if got, err := c.ObjectStorage().Bucket().ListWhitelist(ctx, "bucket-1"); err == nil {
			t.Fatalf("expected an error on HTTP 206, got %v", got)
		}
	})
}

func TestBucketReadRejectsPartialResponse(t *testing.T) {
	c := newPATTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte(`{"name":"bucket-1","accessType":"public"}`))
	})
	bucket, err := c.ObjectStorage().Bucket().Read(context.Background(), "bucket-1")
	if bucket != nil || err == nil || !strings.Contains(err.Error(), "206") {
		t.Fatalf("partial bucket read: %v %v", bucket, err)
	}
}
