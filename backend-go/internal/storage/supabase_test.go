package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewRequiresConfiguration(t *testing.T) {
	if New("", "service-key", "call-recordings") != nil {
		t.Fatal("expected nil client without a Supabase URL")
	}
	if New("https://ref.supabase.co", "  ", "call-recordings") != nil {
		t.Fatal("expected nil client without a service key")
	}
	if got := New("https://ref.supabase.co/", "service-key", "").Bucket(); got != DefaultBucket {
		t.Fatalf("bucket = %q, want %q", got, DefaultBucket)
	}
}

func TestSignedURLBuildsAbsoluteURL(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"signedURL":"/object/sign/call-recordings/user/call.mp3?token=abc"}`))
	}))
	defer srv.Close()

	url, err := New(srv.URL, "service-key", "call-recordings").SignedURL(context.Background(), "/user/2026/08/call id.mp3", 5*time.Minute)
	if err != nil {
		t.Fatalf("SignedURL: %v", err)
	}
	if want := srv.URL + "/storage/v1/object/sign/call-recordings/user/call.mp3?token=abc"; url != want {
		t.Fatalf("url = %q, want %q", url, want)
	}
	if want := "/storage/v1/object/sign/call-recordings/user/2026/08/call%20id.mp3"; gotPath != want {
		t.Fatalf("request path = %q, want %q", gotPath, want)
	}
	if gotAuth != "Bearer service-key" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if gotBody["expiresIn"] != 300 {
		t.Fatalf("expiresIn = %d, want 300", gotBody["expiresIn"])
	}
}

func TestSignedURLKeepsAbsoluteResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"signedURL":"https://cdn.example.com/object/sign/x?token=abc"}`))
	}))
	defer srv.Close()

	url, err := New(srv.URL, "service-key", "call-recordings").SignedURL(context.Background(), "user/call.mp3", time.Minute)
	if err != nil {
		t.Fatalf("SignedURL: %v", err)
	}
	if url != "https://cdn.example.com/object/sign/x?token=abc" {
		t.Fatalf("url = %q", url)
	}
}

func TestSignedURLErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "missing"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
		case strings.Contains(r.URL.Path, "broken"):
			_, _ = w.Write([]byte(`{"signedURL":""}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	client := New(srv.URL, "service-key", "call-recordings")

	for _, tc := range []struct{ name, key string }{
		{"missing object", "missing.mp3"},
		{"invalid response", "broken.mp3"},
		{"server error", "boom.mp3"},
	} {
		if _, err := client.SignedURL(context.Background(), tc.key, time.Minute); err == nil {
			t.Fatalf("%s: expected an error", tc.name)
		}
	}
	if _, err := client.SignedURL(context.Background(), " ", time.Minute); err == nil {
		t.Fatal("expected an error for an empty object key")
	}
	if _, err := client.SignedURL(context.Background(), "user/call.mp3", 0); err == nil {
		t.Fatal("expected an error for a non-positive expiry")
	}
	var unconfigured *Client
	if _, err := unconfigured.SignedURL(context.Background(), "user/call.mp3", time.Minute); err == nil {
		t.Fatal("expected an error when storage is not configured")
	}
}
