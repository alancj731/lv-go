// Package supabaseadmin talks to the Supabase GoTrue Admin API with the
// service-role key so the platform can inspect and remove auth identities.
package supabaseadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	serviceKey string
	http       *http.Client
}

// User carries only the fields the platform acts on. app_metadata is read to
// decide whether the identity is an administrator.
type User struct {
	ID          string         `json:"id"`
	Email       string         `json:"email"`
	AppMetadata map[string]any `json:"app_metadata"`
}

// New returns nil when Supabase is not configured, so callers can treat auth
// administration as unavailable rather than failing at startup.
func New(supabaseURL, serviceKey string) *Client {
	supabaseURL = strings.TrimRight(strings.TrimSpace(supabaseURL), "/")
	serviceKey = strings.TrimSpace(serviceKey)
	if supabaseURL == "" || serviceKey == "" {
		return nil
	}
	return &Client{baseURL: supabaseURL, serviceKey: serviceKey, http: &http.Client{Timeout: 10 * time.Second}}
}

// ErrNotFound reports that no auth identity exists for the requested id.
var ErrNotFound = fmt.Errorf("auth user not found")

// GetUser reads a single auth identity.
func (c *Client) GetUser(ctx context.Context, id string) (User, error) {
	res, err := c.do(ctx, http.MethodGet, id)
	if err != nil {
		return User{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return User{}, ErrNotFound
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return User{}, fmt.Errorf("supabase auth lookup failed with status %d", res.StatusCode)
	}
	var u User
	if err := json.NewDecoder(res.Body).Decode(&u); err != nil {
		return User{}, fmt.Errorf("supabase auth returned an invalid user response")
	}
	return u, nil
}

// DeleteUser permanently removes an auth identity. Supabase cascades the
// deletion into public.users, so every owned row must already be gone.
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	res, err := c.do(ctx, http.MethodDelete, id)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	// A missing identity means the deletion already happened, so retries succeed.
	if res.StatusCode == http.StatusNotFound {
		return nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("supabase auth deletion failed with status %d", res.StatusCode)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, id string) (*http.Response, error) {
	if c == nil {
		return nil, fmt.Errorf("supabase auth administration is not configured")
	}
	if id = strings.TrimSpace(id); id == "" {
		return nil, fmt.Errorf("user id is required")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+"/auth/v1/admin/users/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("apikey", c.serviceKey)
	req.Header.Set("Authorization", "Bearer "+c.serviceKey)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("supabase auth request failed")
	}
	return res, nil
}
