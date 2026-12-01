package appidentity

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/txn2/mcp-data-platform/pkg/oidcdiscovery"
)

// How long a provider's description and keys are kept, and how often an
// unknown key id may make them be read again.
const (
	keysTTL         = time.Hour
	keysRefreshWait = time.Minute
	maxKeysBytes    = 1 << 20
	clockLeeway     = time.Minute
)

// signingMethods are the algorithms a token may be signed with: asymmetric
// only, so a key the provider publishes can never be used as a shared
// secret, and never "none".
var signingMethods = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512"}

// providerKeys is one issuer's description and signing keys.
type providerKeys struct {
	doc     *oidcdiscovery.Document
	keys    map[string]any
	fetched time.Time
}

// keyCache reads and keeps each issuer's description and keys.
type keyCache struct {
	client *http.Client
	now    func() time.Time
	mu     sync.Mutex
	byIss  map[string]*providerKeys
}

func newKeyCache(client *http.Client, now func() time.Time) *keyCache {
	return &keyCache{client: client, now: now, byIss: map[string]*providerKeys{}}
}

// document is issuer's description, read when not held or past its time.
func (c *keyCache) document(ctx context.Context, issuer string) (*oidcdiscovery.Document, error) {
	pk, err := c.get(ctx, issuer, false)
	if err != nil {
		return nil, err
	}
	return pk.doc, nil
}

// key is the public key kid names, reading the keys again once when it is
// not among them and they were not read in the last minute.
func (c *keyCache) key(ctx context.Context, issuer, kid string) (any, error) {
	pk, err := c.get(ctx, issuer, false)
	if err != nil {
		return nil, err
	}
	if k, ok := pk.keys[kid]; ok {
		return k, nil
	}
	if c.now().Sub(pk.fetched) < keysRefreshWait {
		return nil, fmt.Errorf("the provider publishes no key %q", kid)
	}
	pk, err = c.get(ctx, issuer, true)
	if err != nil {
		return nil, err
	}
	if k, ok := pk.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("the provider publishes no key %q", kid)
}

func (c *keyCache) get(ctx context.Context, issuer string, force bool) (*providerKeys, error) {
	c.mu.Lock()
	pk := c.byIss[issuer]
	c.mu.Unlock()
	if pk != nil && !force && c.now().Sub(pk.fetched) < keysTTL {
		return pk, nil
	}
	doc, err := oidcdiscovery.Fetch(ctx, c.client, issuer)
	if err != nil {
		return nil, fmt.Errorf("reading the provider at %s: %w", issuer, err)
	}
	if strings.TrimSuffix(doc.Issuer, "/") != issuer {
		return nil, fmt.Errorf("the provider at %s describes itself as %q", issuer, doc.Issuer)
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return nil, fmt.Errorf("the provider at %s names no sign-in, token or key address", issuer)
	}
	keys, err := c.readKeys(ctx, doc.JWKSURI)
	if err != nil {
		return nil, err
	}
	pk = &providerKeys{doc: doc, keys: keys, fetched: c.now()}
	c.mu.Lock()
	c.byIss[issuer] = pk
	c.mu.Unlock()
	return pk, nil
}

// jwk is one key of a key set.
type jwk struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (c *keyCache) readKeys(ctx context.Context, uri string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("the provider's key address: %w", err)
	}
	resp, err := c.client.Do(req) // #nosec G704 -- the address the provider's own description names, through the egress guard
	if err != nil {
		return nil, fmt.Errorf("reading the provider's keys: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reading the provider's keys: the server answered %d", resp.StatusCode)
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxKeysBytes)).Decode(&set); err != nil {
		return nil, fmt.Errorf("reading the provider's keys: %w", err)
	}
	out := map[string]any{}
	for _, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if pub, err := k.public(); err == nil {
			out[k.Kid] = pub
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the provider publishes no signing key this platform reads (RSA or EC)")
	}
	return out, nil
}

func (k jwk) public() (any, error) {
	switch k.Kty {
	case "RSA":
		return k.rsa()
	case "EC":
		return k.ec()
	}
	return nil, errors.New("unknown key type")
}

func (k jwk) rsa() (*rsa.PublicKey, error) {
	n, err := b64Int(k.N)
	if err != nil {
		return nil, err
	}
	e, err := b64Int(k.E)
	if err != nil || !e.IsInt64() {
		return nil, errors.New("bad exponent")
	}
	return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
}

// The SEC 1 uncompressed point form: a 0x04 byte, then X and Y at the
// curve's size.
const (
	uncompressedPoint = 4
	bitsPerByte       = 8
)

// ec reads an elliptic curve key from its coordinates, refusing a point not
// on its curve.
func (k jwk) ec() (*ecdsa.PublicKey, error) {
	curves := map[string]elliptic.Curve{"P-256": elliptic.P256(), "P-384": elliptic.P384(), "P-521": elliptic.P521()}
	curve, ok := curves[k.Crv]
	if !ok {
		return nil, errors.New("unknown curve")
	}
	size := (curve.Params().BitSize + bitsPerByte - 1) / bitsPerByte
	point := []byte{uncompressedPoint}
	for _, c := range []string{k.X, k.Y} {
		raw, err := base64.RawURLEncoding.DecodeString(c)
		if err != nil || len(raw) > size {
			return nil, errors.New("bad key: a coordinate is not of its curve's size")
		}
		coord := make([]byte, size)
		copy(coord[size-len(raw):], raw)
		point = append(point, coord...)
	}
	key, err := ecdsa.ParseUncompressedPublicKey(curve, point)
	if err != nil {
		return nil, fmt.Errorf("bad key: %w", err)
	}
	return key, nil
}

func b64Int(s string) (*big.Int, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("bad key: %w", err)
	}
	return new(big.Int).SetBytes(raw), nil
}

// verify checks a token's signature against issuer's keys, its issuer, that
// its audience holds one of audiences, and its expiry, and returns its
// claims. The reason a token is refused never repeats the token.
func (c *keyCache) verify(ctx context.Context, issuer, token string, audiences []string) (jwt.MapClaims, error) {
	// A token another provider issued is named so before its key is looked
	// for: its kid is unknown here, which would otherwise read as a bad
	// signature. The unverified issuer is only compared, never trusted.
	unverified := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(token, unverified); err == nil {
		if iss, _ := unverified.GetIssuer(); iss != "" && iss != issuer {
			return nil, errors.New("the token was issued by another provider")
		}
	}
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return c.key(ctx, issuer, kid)
	}, jwt.WithValidMethods(signingMethods), jwt.WithIssuer(issuer), jwt.WithExpirationRequired(),
		jwt.WithLeeway(clockLeeway), jwt.WithIssuedAt(), jwt.WithTimeFunc(c.now))
	if err != nil {
		return nil, tokenRefusal(err)
	}
	aud, _ := claims.GetAudience()
	if !slices.ContainsFunc(aud, func(a string) bool { return slices.Contains(audiences, a) }) {
		return nil, errors.New("the token was issued for another audience")
	}
	return claims, nil
}

// tokenRefusal is why a token was refused, in words that name the check.
func tokenRefusal(err error) error {
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return errors.New("the token has expired")
	case errors.Is(err, jwt.ErrTokenInvalidIssuer):
		return errors.New("the token was issued by another provider")
	case errors.Is(err, jwt.ErrTokenSignatureInvalid), errors.Is(err, jwt.ErrTokenUnverifiable):
		return errors.New("the token's signature does not verify against the provider's keys")
	case errors.Is(err, jwt.ErrTokenMalformed):
		return errors.New("the token is not a signed token")
	}
	return errors.New("the token was refused")
}
