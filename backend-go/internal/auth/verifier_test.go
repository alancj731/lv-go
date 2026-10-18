package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

func signedToken(t *testing.T, key *rsa.PrivateKey, issuer string, exp int64) string {
	return signedTokenWithMetadata(t, key, issuer, exp, nil)
}

func signedTokenWithMetadata(t *testing.T, key *rsa.PrivateKey, issuer string, exp int64, metadata map[string]any) string {
	t.Helper()
	encode := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	header := encode(map[string]any{"alg": "RS256", "kid": "test"})
	payload := encode(map[string]any{"iss": issuer, "sub": "123e4567-e89b-42d3-a456-426614174000", "role": "authenticated", "aud": "authenticated", "exp": exp, "app_metadata": metadata})
	digest := sha256.Sum256([]byte(header + "." + payload))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return header + "." + payload + "." + base64.RawURLEncoding.EncodeToString(signature)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestVerifyJWKS(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	exponent := big.NewInt(int64(key.PublicKey.E)).Bytes()
	body, _ := json.Marshal(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "test", "alg": "RS256", "n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(exponent)}}})
	v := New("http://supabase.test", "anon")
	v.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
	})}
	id, err := v.Verify(context.Background(), signedToken(t, key, "http://supabase.test/auth/v1", time.Now().Add(time.Hour).Unix()))
	if err != nil || !id.Valid {
		t.Fatalf("verify failed: %v", err)
	}
	if _, err = v.Verify(context.Background(), signedToken(t, key, "http://supabase.test/auth/v1", time.Now().Add(-time.Hour).Unix())); err == nil {
		t.Fatal("expired token accepted")
	}
	identity, err := v.VerifyIdentity(context.Background(), signedTokenWithMetadata(t, key, "http://supabase.test/auth/v1", time.Now().Add(time.Hour).Unix(), map[string]any{"role": "admin"}))
	if err != nil || !identity.IsAdmin || !identity.UserID.Valid {
		t.Fatalf("admin identity failed: identity=%+v err=%v", identity, err)
	}
}
func TestInternalToken(t *testing.T) {
	if !InternalTokenOK("same", "same") || InternalTokenOK("wrong", "same") {
		t.Fatal("constant-time comparison returned wrong result")
	}
}
