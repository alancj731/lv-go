package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrInvalidToken = errors.New("invalid access token")

type Verifier struct {
	baseURL, anonKey, issuer string
	client                   *http.Client
	mu                       sync.Mutex
	keys                     map[string]any
	fetched                  time.Time
}
type header struct {
	Algorithm string `json:"alg"`
	KeyID     string `json:"kid"`
}
type claims struct {
	Issuer      string         `json:"iss"`
	Subject     string         `json:"sub"`
	Role        string         `json:"role"`
	Audience    any            `json:"aud"`
	Expires     int64          `json:"exp"`
	NotBefore   int64          `json:"nbf"`
	AppMetadata map[string]any `json:"app_metadata"`
}
type jwks struct {
	Keys []struct{ Kty, Kid, Alg, N, E, X, Y, Crv string } `json:"keys"`
}

func New(baseURL, anonKey string) *Verifier {
	return &Verifier{baseURL: strings.TrimRight(baseURL, "/"), anonKey: anonKey, issuer: strings.TrimRight(baseURL, "/") + "/auth/v1", client: &http.Client{Timeout: 5 * time.Second}}
}

type Identity struct {
	UserID  pgtype.UUID
	IsAdmin bool
}

func (v *Verifier) Verify(ctx context.Context, raw string) (pgtype.UUID, error) {
	identity, err := v.VerifyIdentity(ctx, raw)
	return identity.UserID, err
}

func (v *Verifier) VerifyIdentity(ctx context.Context, raw string) (Identity, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return Identity{}, ErrInvalidToken
	}
	var h header
	if decode(parts[0], &h) != nil {
		return Identity{}, ErrInvalidToken
	}
	if h.Algorithm == "HS256" {
		return v.verifyIdentityWithAuth(ctx, raw)
	}
	var c claims
	if decode(parts[1], &c) != nil {
		return Identity{}, ErrInvalidToken
	}
	key, err := v.key(ctx, h.KeyID, true)
	if err != nil {
		return Identity{}, ErrInvalidToken
	}
	signed := []byte(parts[0] + "." + parts[1])
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Identity{}, ErrInvalidToken
	}
	digest := sha256.Sum256(signed)
	valid := false
	switch k := key.(type) {
	case *rsa.PublicKey:
		valid = h.Algorithm == "RS256" && rsa.VerifyPKCS1v15(k, cryptoHash(), digest[:], sig) == nil
	case *ecdsa.PublicKey:
		if h.Algorithm == "ES256" && len(sig) == 64 {
			valid = ecdsa.Verify(k, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
		}
	}
	if !valid || !validClaims(c, v.issuer, time.Now()) {
		return Identity{}, ErrInvalidToken
	}
	id, err := uuidx.Parse(c.Subject)
	if err != nil {
		return Identity{}, ErrInvalidToken
	}
	return Identity{UserID: id, IsAdmin: IsAdminMetadata(c.AppMetadata)}, nil
}

// IsAdminMetadata reports whether Supabase app_metadata grants administrator
// access. app_metadata is writable only with the service-role key, so it is
// trustworthy once the surrounding token has been verified. Exported so callers
// that read app_metadata from the GoTrue Admin API apply the same rule.
func IsAdminMetadata(metadata map[string]any) bool {
	if metadata == nil {
		return false
	}
	role, _ := metadata["role"].(string)
	admin, _ := metadata["is_admin"].(bool)
	return role == "admin" || admin
}

// cryptoHash is kept separate to make the accepted algorithm explicit.
func cryptoHash() crypto.Hash { return crypto.SHA256 }

func validClaims(c claims, issuer string, now time.Time) bool {
	if c.Issuer != issuer || c.Role != "authenticated" || c.Expires <= now.Unix() || c.Subject == "" {
		return false
	}
	if c.NotBefore > 0 && c.NotBefore > now.Unix() {
		return false
	}
	return audienceOK(c.Audience)
}
func audienceOK(a any) bool {
	if a == nil {
		return true
	}
	switch x := a.(type) {
	case string:
		return x == "authenticated"
	case []any:
		for _, v := range x {
			if v == "authenticated" {
				return true
			}
		}
	}
	return false
}
func decode(s string, d any) error {
	b, e := base64.RawURLEncoding.DecodeString(s)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, d)
}

func (v *Verifier) key(ctx context.Context, kid string, refresh bool) (any, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if k := v.keys[kid]; k != nil && time.Since(v.fetched) < 10*time.Minute {
		return k, nil
	}
	if !refresh {
		return nil, ErrInvalidToken
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, v.baseURL+"/auth/v1/.well-known/jwks.json", nil)
	res, e := v.client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("jwks status %d", res.StatusCode)
	}
	var set jwks
	if json.NewDecoder(res.Body).Decode(&set) != nil {
		return nil, ErrInvalidToken
	}
	keys := map[string]any{}
	for _, j := range set.Keys {
		switch j.Kty {
		case "RSA":
			n, _ := base64.RawURLEncoding.DecodeString(j.N)
			eb, _ := base64.RawURLEncoding.DecodeString(j.E)
			if len(n) > 0 && len(eb) > 0 {
				e := 0
				for _, b := range eb {
					e = e<<8 | int(b)
				}
				keys[j.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: e}
			}
		case "EC":
			if j.Crv == "P-256" {
				x, _ := base64.RawURLEncoding.DecodeString(j.X)
				y, _ := base64.RawURLEncoding.DecodeString(j.Y)
				if len(x) > 0 && len(y) > 0 {
					keys[j.Kid] = &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
				}
			}
		}
	}
	v.keys = keys
	v.fetched = time.Now()
	return keys[kid], nil
}

func (v *Verifier) verifyIdentityWithAuth(ctx context.Context, raw string) (Identity, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, v.baseURL+"/auth/v1/user", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	req.Header.Set("apikey", v.anonKey)
	res, e := v.client.Do(req)
	if e != nil {
		return Identity{}, ErrInvalidToken
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return Identity{}, ErrInvalidToken
	}
	var u struct {
		ID          string         `json:"id"`
		Role        string         `json:"role"`
		AppMetadata map[string]any `json:"app_metadata"`
	}
	if json.NewDecoder(res.Body).Decode(&u) != nil || u.ID == "" {
		return Identity{}, ErrInvalidToken
	}
	id, err := uuidx.Parse(u.ID)
	if err != nil {
		return Identity{}, ErrInvalidToken
	}
	return Identity{UserID: id, IsAdmin: IsAdminMetadata(u.AppMetadata)}, nil
}

func InternalTokenOK(got, want string) bool {
	return len(got) == len(want) && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
