package wec

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Bucket is an object storage bucket. Bucket names are shared by everyone on
// the object store. SizeBytes is refreshed about hourly, so it lags new
// uploads; it and the other pointers are nil when WEC doesn't know them.
type Bucket struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	State      string `json:"state,omitempty"`
	SizeBytes  *int64 `json:"size_bytes"`
	QuotaGB    *int   `json:"quota_gb"`
	Encryption *bool  `json:"encryption"`
	Versioning *bool  `json:"versioning"`
	Created    string `json:"created,omitempty"`
}

// ListBuckets returns every bucket matching opts.
func (c *Client) ListBuckets(ctx context.Context, opts ListOptions) ([]Bucket, error) {
	return listAll[Bucket](ctx, c, "/buckets", opts)
}

// GetBucket reads one bucket by id.
func (c *Client) GetBucket(ctx context.Context, bucketID string) (*Bucket, error) {
	var b Bucket
	return &b, c.get(ctx, "/buckets/"+PathEscape(bucketID), nil, &b)
}

// ResolveBucketID turns a bucket name or id into its id.
func (c *Client) ResolveBucketID(ctx context.Context, bucket string) (string, error) {
	if IsID(bucket) {
		return bucket, nil
	}
	// All of them, not only this name: an unknown one is answered with the rest.
	buckets, err := c.ListBuckets(ctx, ListOptions{})
	if err != nil {
		return "", err
	}
	return resolve(buckets, bucket, "bucket", func(b Bucket) (string, string) { return b.ID, b.Name })
}

// CreateBucket is the body of POST /buckets. QuotaGB 0 leaves the API's default.
type CreateBucket struct {
	Name    string `json:"name"`
	QuotaGB int    `json:"quota_gb,omitempty"`
}

// CreateBucket makes a bucket. What it stores is billed, so it needs an idempotency key.
func (c *Client) CreateBucket(ctx context.Context, body CreateBucket, idemKey string) (*JobAccepted, error) {
	return c.machineAction(ctx, http.MethodPost, "/buckets", nil, body, idemKey)
}

// DeleteBucket deletes an empty bucket (id).
func (c *Client) DeleteBucket(ctx context.Context, bucketID string) (*JobAccepted, error) {
	return c.machineAction(ctx, http.MethodDelete, "/buckets/"+PathEscape(bucketID), nil, nil, "")
}

// BucketPrice is what bucket storage costs per GB stored.
type BucketPrice struct {
	PerGBMonth *float64 `json:"price_per_gb_month"`
	PerGBHour  *float64 `json:"price_per_gb_hour"`
}

// GetBucketPrice reads what bucket storage costs. It is nil when storage has no price.
func (c *Client) GetBucketPrice(ctx context.Context) (*BucketPrice, error) {
	var out struct {
		Bucket *BucketPrice `json:"bucket"`
	}
	err := c.get(ctx, "/prices", nil, &out)
	return out.Bucket, err
}

// ObjectLink is a signed URL for one object, valid until ExpiresAt: GET it
// to download the object, or PUT a file to it to upload one (Method says
// which). Anyone holding it can use it.
type ObjectLink struct {
	URL       string `json:"url"`
	Method    string `json:"method"`
	Key       string `json:"key"`
	ExpiresAt string `json:"expires_at"`
}

// DownloadLink signs a link to download key from a bucket (id). An expiry of
// 0 leaves the API's default.
func (c *Client) DownloadLink(ctx context.Context, bucketID, key string, expires time.Duration) (*ObjectLink, error) {
	q := url.Values{"key": {key}}
	if expires > 0 {
		q.Set("expires_in", strconv.Itoa(int(expires.Seconds())))
	}
	var link ObjectLink
	return &link, c.get(ctx, "/buckets/"+PathEscape(bucketID)+"/download-link", q, &link)
}

// UploadLink signs a link to upload key into a bucket (id). What is stored
// is billed, so it needs an idempotency key. An expiry of 0 leaves the API's
// default.
func (c *Client) UploadLink(ctx context.Context, bucketID, key string, expires time.Duration, idemKey string) (*ObjectLink, error) {
	body := map[string]any{"key": key}
	if expires > 0 {
		body["expires_in"] = int(expires.Seconds())
	}
	var link ObjectLink
	err := c.Do(ctx, http.MethodPost, "/buckets/"+PathEscape(bucketID)+"/upload-link", body, &link,
		&RequestOptions{IdempotencyKey: idemKey})
	return &link, err
}

// MaxUpload is the most one upload (a single PUT) can carry.
const MaxUpload = 5 << 30

// objectHTTP talks to the object store, not the API: the signed link is the
// authorization, so no API key goes with it, and a large file may take
// longer than any API call.
var objectHTTP = &http.Client{}

// PutObject uploads size bytes read from body to an upload link's URL.
func PutObject(ctx context.Context, link string, body io.Reader, size int64) error {
	if size == 0 {
		body = http.NoBody // otherwise an unknown length, sent chunked
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, link, body)
	if err != nil {
		return err
	}
	req.ContentLength = size
	resp, err := objectHTTP.Do(req)
	if err != nil {
		return withoutLink(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return parseObjectError(resp)
	}
	return nil
}

// GetObject opens a download link's URL. The caller reads the object from
// the body and closes it; size is -1 when the store doesn't say.
func GetObject(ctx context.Context, link string) (body io.ReadCloser, size int64, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept-Encoding", "identity") // the bytes as stored, never decompressed on the way
	resp, err := objectHTTP.Do(req)
	if err != nil {
		return nil, 0, withoutLink(err)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, 0, parseObjectError(resp)
	}
	return resp.Body, resp.ContentLength, nil
}

// withoutLink drops the URL net/http puts in its errors: a signed link works
// for anyone who reads it, so it must not reach a terminal or a log.
func withoutLink(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return fmt.Errorf("couldn't reach the object store: %w", u.Err)
	}
	return err
}

// ObjectError is the object store's refusal of a transfer, from its S3
// error document.
type ObjectError struct {
	Status  int
	Code    string // e.g. QuotaExceeded, AccessDenied, NoSuchKey
	Message string
}

func (e *ObjectError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the object store answered %d %s", e.Status, e.Code)
	}
	return e.Code + ": " + e.Message
}

func parseObjectError(resp *http.Response) *ObjectError {
	e := &ObjectError{Status: resp.StatusCode}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if xml.Unmarshal(data, e) != nil || e.Code == "" {
		e.Code, e.Message = http.StatusText(resp.StatusCode), ""
	}
	return e
}
