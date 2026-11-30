// Package supabase is a small client for Supabase Storage: it uploads an
// object to one bucket and creates short-lived signed download URLs for it.
package supabase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxErrorBody caps how much of a failed response is kept in a StatusError.
const maxErrorBody = 200

// StatusError is a non-2xx answer from Supabase Storage.
type StatusError struct {
	Status int
	Body   string // at most the first 200 bytes of the response body
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("supabase storage answered status %d: %s", e.Status, e.Body)
}

// Client talks to the Storage API of one Supabase project, for one bucket.
type Client struct {
	storageURL string // {project URL}/storage/v1
	serviceKey string
	bucket     string
	http       *http.Client
}

// New returns a Client for the project at baseURL (no trailing slash), using
// the secret service key and the named bucket. The client sets no timeout of
// its own: callers bound each call with a context deadline.
func New(baseURL, serviceKey, bucket string) *Client {
	return &Client{
		storageURL: baseURL + "/storage/v1",
		serviceKey: serviceKey,
		bucket:     bucket,
		http:       &http.Client{},
	}
}

// Upload stores size bytes read from body at objectPath, replacing any object
// already there. The body is streamed, never buffered whole.
func (c *Client) Upload(ctx context.Context, objectPath, contentType string, size int64, body io.Reader) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.storageURL+"/object/"+c.escapedObject(objectPath), body)
	if err != nil {
		return fmt.Errorf("build upload request: %w", err)
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-upsert", "true")

	resp, err := c.do(req)
	if err != nil {
		return fmt.Errorf("upload object: %w", err)
	}
	defer resp.Body.Close()
	// Drain the small answer so the connection can be reused.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	return nil
}

// SignedURL returns a URL that downloads objectPath, under the file name
// downloadName, without credentials until expiresIn has passed.
func (c *Client) SignedURL(ctx context.Context, objectPath string, expiresIn time.Duration, downloadName string) (string, error) {
	payload, err := json.Marshal(map[string]int64{"expiresIn": int64(expiresIn / time.Second)})
	if err != nil {
		return "", fmt.Errorf("encode sign request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.storageURL+"/object/sign/"+c.escapedObject(objectPath), bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build sign request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.do(req)
	if err != nil {
		return "", fmt.Errorf("sign object: %w", err)
	}
	defer resp.Body.Close()

	var signed struct {
		SignedURL string `json:"signedURL"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&signed); err != nil {
		return "", fmt.Errorf("decode sign response: %w", err)
	}
	if !strings.HasPrefix(signed.SignedURL, "/") {
		return "", errors.New("sign object: the response has no signed URL path")
	}
	sep := "&"
	if !strings.Contains(signed.SignedURL, "?") {
		sep = "?"
	}
	return c.storageURL + signed.SignedURL + sep + "download=" + url.QueryEscape(downloadName), nil
}

// do sends req with the service key and turns a non-2xx answer into a
// *StatusError. On success the caller closes the response body.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+c.serviceKey)
	req.Header.Set("apikey", c.serviceKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		excerpt, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, &StatusError{Status: resp.StatusCode, Body: string(excerpt)}
	}
	return resp, nil
}

// escapedObject returns "{bucket}/{objectPath}" with every segment escaped.
func (c *Client) escapedObject(objectPath string) string {
	segments := strings.Split(objectPath, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return url.PathEscape(c.bucket) + "/" + strings.Join(segments, "/")
}
