// Package storage signs short-lived download URLs for private Supabase Storage objects.
package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBucket holds call recordings written by the post-call pipeline.
const DefaultBucket = "call-recordings"

type Client struct {
	baseURL    string
	serviceKey string
	bucket     string
	http       *http.Client
}

// New returns nil when Supabase Storage is not configured, so callers can treat
// recordings as unavailable rather than failing at startup.
func New(supabaseURL, serviceKey, bucket string) *Client {
	supabaseURL = strings.TrimRight(strings.TrimSpace(supabaseURL), "/")
	serviceKey = strings.TrimSpace(serviceKey)
	if bucket = strings.TrimSpace(bucket); bucket == "" {
		bucket = DefaultBucket
	}
	if supabaseURL == "" || serviceKey == "" {
		return nil
	}
	return &Client{baseURL: supabaseURL, serviceKey: serviceKey, bucket: bucket, http: &http.Client{Timeout: 10 * time.Second}}
}

func (c *Client) Bucket() string {
	if c == nil {
		return ""
	}
	return c.bucket
}

// SignedURL returns a time-limited download URL for an object key inside the bucket.
func (c *Client) SignedURL(ctx context.Context, objectKey string, ttl time.Duration) (string, error) {
	if c == nil {
		return "", fmt.Errorf("supabase storage is not configured")
	}
	objectKey = strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if objectKey == "" {
		return "", fmt.Errorf("object key is required")
	}
	seconds := int(ttl.Seconds())
	if seconds <= 0 {
		return "", fmt.Errorf("expiry must be positive")
	}
	body, err := json.Marshal(map[string]int{"expiresIn": seconds})
	if err != nil {
		return "", err
	}
	endpoint := c.baseURL + "/storage/v1/object/sign/" + url.PathEscape(c.bucket) + "/" + escapeKey(objectKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.serviceKey)
	req.Header.Set("Authorization", "Bearer "+c.serviceKey)
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("supabase storage request failed")
	}
	defer res.Body.Close()
	var payload struct {
		SignedURL string `json:"signedURL"`
	}
	decodeErr := json.NewDecoder(res.Body).Decode(&payload)
	if res.StatusCode == http.StatusNotFound {
		return "", fmt.Errorf("recording object is missing")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("supabase storage signing failed with status %d", res.StatusCode)
	}
	if decodeErr != nil || strings.TrimSpace(payload.SignedURL) == "" {
		return "", fmt.Errorf("supabase storage returned an invalid signing response")
	}
	signed := payload.SignedURL
	if strings.HasPrefix(signed, "http://") || strings.HasPrefix(signed, "https://") {
		return signed, nil
	}
	return c.baseURL + "/storage/v1/" + strings.TrimLeft(signed, "/"), nil
}

// Remove permanently deletes objects from the bucket. Supabase accepts the full
// object keys in the "prefixes" field and ignores keys that are already gone,
// so a retried account purge succeeds.
func (c *Client) Remove(ctx context.Context, objectKeys []string) error {
	if c == nil {
		return fmt.Errorf("supabase storage is not configured")
	}
	keys := make([]string, 0, len(objectKeys))
	for _, key := range objectKeys {
		if key = strings.TrimLeft(strings.TrimSpace(key), "/"); key != "" {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	body, err := json.Marshal(map[string][]string{"prefixes": keys})
	if err != nil {
		return err
	}
	endpoint := c.baseURL + "/storage/v1/object/" + url.PathEscape(c.bucket)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.serviceKey)
	req.Header.Set("Authorization", "Bearer "+c.serviceKey)
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("supabase storage request failed")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("supabase storage deletion failed with status %d", res.StatusCode)
	}
	return nil
}

// escapeKey percent-escapes each path segment while keeping the separators intact.
func escapeKey(key string) string {
	parts := strings.Split(key, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
