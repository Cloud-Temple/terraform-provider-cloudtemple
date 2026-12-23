package client

import (
	"context"
	"fmt"
)

type BucketClient struct {
	c *Client
}

func (c *ObjectStorage) Bucket() *BucketClient {
	return &BucketClient{c.c}
}

type Bucket struct {
	ID        string
	Name      string
	Namespace string
	// AccessType is refreshed from the API so an out-of-band change made in the
	// console (e.g. custom -> private) surfaces as Terraform drift (#490). The
	// explicit json tag is deliberate: this field is state-critical, so it must
	// not rely on encoding/json implicit case-insensitive matching.
	AccessType      string `json:"accessType"`
	ConsoleAccess   *bool  `json:"consoleAccess"`
	VMIAccess       *bool  `json:"vmiAccess"`
	RetentionPeriod int64
	Versioning      string
	Endpoint        string
	TotalSize       string
	TotalSizeUnit   string
	TotalObjects    int64
	Tags            []struct {
		Key   string
		Value string
	}
	TotalObjectsDeleted string
	TotalSizeDeleted    string
}

func (c *BucketClient) List(ctx context.Context) ([]*Bucket, error) {
	r := c.c.newRequest("GET", "/storage/object/v1/buckets")
	resp, err := c.c.doRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	defer closeResponseBody(resp)
	if err := requireOK(resp); err != nil {
		return nil, err
	}

	var out []*Bucket
	if err := decodeBody(resp, &out); err != nil {
		return nil, err
	}

	return out, nil
}

// ListStrict behaves like List but requires a complete HTTP 200 answer: 206 is
// a partial listing and cannot prove an absence, and any other code (including
// 403) is an error rather than being mapped to an empty result. Callers using
// the listing as state-safety evidence must fail closed on anything else
// (#281).
func (c *BucketClient) ListStrict(ctx context.Context) ([]*Bucket, error) {
	r := c.c.newRequest("GET", "/storage/object/v1/buckets")
	resp, err := c.c.doRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	defer closeResponseBody(resp)
	if err := requireHttpCodes(resp, 200); err != nil {
		return nil, err
	}

	var out []*Bucket
	if err := decodeBody(resp, &out); err != nil {
		return nil, err
	}

	return out, nil
}

func (c *BucketClient) Read(ctx context.Context, name string) (*Bucket, error) {
	if name == "" {
		return nil, fmt.Errorf("bucket name must not be empty")
	}

	r := c.c.newRequest("GET", "/storage/object/v1/buckets/%s", name)
	resp, err := c.c.doRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	defer closeResponseBody(resp)
	if resp.StatusCode == 403 || resp.StatusCode == 404 {
		return nil, nil
	}
	// This read can supply the consents preserved by a whitelist write.
	if err := requireHttpCodes(resp, 200); err != nil {
		return nil, err
	}
	var out Bucket
	if err := decodeBody(resp, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// IPWhitelistEntry is one entry of `ipWhiteList`. It carries no description:
// an absent description keeps the one stored for the range, an empty string
// would clear it.
type IPWhitelistEntry struct {
	CIDR string `json:"cidr"`
}

type CreateBucketRequest struct {
	Name          string             `json:"name"`
	AccessType    string             `json:"accessType"`
	IPWhitelist   []IPWhitelistEntry `json:"ipWhiteList,omitempty"`
	ConsoleAccess *bool              `json:"consoleAccess,omitempty"`
	VMIAccess     *bool              `json:"vmiAccess,omitempty"`
}

func (c *BucketClient) Create(ctx context.Context, req *CreateBucketRequest) (string, error) {
	r := c.c.newRequest("POST", "/storage/object/v1/buckets")
	r.obj = req
	return c.c.doRequestAndReturnActivity(ctx, r)
}

func (c *BucketClient) Delete(ctx context.Context, name string) (string, error) {
	r := c.c.newRequest("DELETE", "/storage/object/v1/buckets/%s", name)
	return c.c.doRequestAndReturnActivity(ctx, r)
}

type UpdateWhitelistRequest struct {
	AccessType    string             `json:"accessType"`
	IPWhitelist   []IPWhitelistEntry `json:"ipWhiteList,omitempty"`
	ConsoleAccess *bool              `json:"consoleAccess,omitempty"`
	VMIAccess     *bool              `json:"vmiAccess,omitempty"`
}

// ListWhitelist returns the CIDRs the platform applies to a bucket. Only a
// complete HTTP 200 is accepted: a partial answer cannot stand as evidence (#281).
func (c *BucketClient) ListWhitelist(ctx context.Context, name string) ([]string, error) {
	r := c.c.newRequest("GET", "/storage/object/v1/buckets/%s/whitelist", name)
	resp, err := c.c.doRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	defer closeResponseBody(resp)
	if err := requireHttpCodes(resp, 200); err != nil {
		return nil, err
	}

	var out []string
	if err := decodeBody(resp, &out); err != nil {
		return nil, err
	}

	return out, nil
}

func (c *BucketClient) UpdateWhitelist(ctx context.Context, name string, req *UpdateWhitelistRequest) (string, error) {
	r := c.c.newRequest("PUT", "/storage/object/v1/buckets/%s/whitelist", name)
	r.obj = req
	return c.c.doRequestAndReturnActivity(ctx, r)
}

type UpdateVersioningRequest struct {
	Status string `json:"status"`
}

func (c *BucketClient) UpdateVersioning(ctx context.Context, name string, req *UpdateVersioningRequest) (string, error) {
	r := c.c.newRequest("PUT", "/storage/object/v1/buckets/%s/versioning", name)
	r.obj = req
	return c.c.doRequestAndReturnActivity(ctx, r)
}

type BucketACLEntry struct {
	ID   string
	Name string
	Role string
}

func (c *BucketClient) ListACLEntries(ctx context.Context, bucket string) ([]*BucketACLEntry, error) {
	r := c.c.newRequest("GET", "/storage/object/v1/buckets/%s/storage_accounts", bucket)
	resp, err := c.c.doRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	defer closeResponseBody(resp)
	if err := requireOK(resp); err != nil {
		return nil, err
	}

	var out []*BucketACLEntry
	if err := decodeBody(resp, &out); err != nil {
		return nil, err
	}

	return out, nil
}
