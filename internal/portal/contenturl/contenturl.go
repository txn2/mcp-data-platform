// Package contenturl mints and checks the expiring, signed URL that reads one
// version of a portal asset without a portal session (#1848).
//
// An application that embeds the platform hands a browser a link to a report a
// script wrote. A share link is the wrong tool for that: it outlives the need,
// and it names the asset rather than the version the application showed. A
// signed URL names one version, carries its own expiry, and is checked with an
// HMAC under a key derived from the browser-session signing key, so every
// replica verifies what any replica minted and nothing is stored.
package contenturl

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Path is where a signed URL is served; the token follows it.
const Path = "/api/v1/portal/content/"

// KeyLabel derives this package's key from the browser-session signing key,
// so a token minted here is never valid as any other signed value.
const KeyLabel = "asset-content-url"

// TTL bounds.
const (
	DefaultTTL = 5 * time.Minute
	MaxTTL     = 24 * time.Hour
)

// ErrExpired refuses a token past its expiry; ErrInvalid one that is malformed
// or was not signed with this key.
var (
	ErrExpired = errors.New("this link has expired")
	ErrInvalid = errors.New("this link is not valid")
)

// A token's payload is asset|version|expiry, the numbers in decimal, and
// |once for a token used once (#2847).
const (
	tokenFields = 3
	onceFields  = 4
	// onceAt is where a single-use token's id sits in its payload.
	onceAt    = 3
	decimal   = 10
	int64Bits = 64
)

// Target is what a token reads: one version of an asset, or a managed
// resource (#2847, under its own key, where Version is 0 for the file as it is
// when it is read).
type Target struct {
	ID      string
	Version int
	Expires time.Time
	// Once names a token that is good for one use, which its reader records
	// by this id; empty for a token good until it expires.
	Once string
}

// Sign returns the token for one version, valid until expires.
func Sign(key []byte, t Target) string {
	payload := t.ID + "|" + strconv.Itoa(t.Version) + "|" + strconv.FormatInt(t.Expires.Unix(), decimal)
	if t.Once != "" {
		payload += "|" + t.Once
	}
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(mac(key, payload))
}

// Verify checks a token and returns the version it names. A token signed with
// another key, or altered, is ErrInvalid; a genuine one past its expiry is
// ErrExpired.
func Verify(key []byte, token string, now time.Time) (Target, error) {
	payloadPart, macPart, ok := strings.Cut(token, ".")
	if !ok {
		return Target{}, ErrInvalid
	}
	payload, err := base64.RawURLEncoding.DecodeString(payloadPart)
	if err != nil {
		return Target{}, ErrInvalid
	}
	sum, err := base64.RawURLEncoding.DecodeString(macPart)
	if err != nil || !hmac.Equal(sum, mac(key, string(payload))) {
		return Target{}, ErrInvalid
	}
	parts := strings.Split(string(payload), "|")
	if len(parts) != tokenFields && (len(parts) != onceFields || parts[onceAt] == "") {
		return Target{}, ErrInvalid
	}
	version, vErr := strconv.Atoi(parts[1])
	unix, uErr := strconv.ParseInt(parts[2], decimal, int64Bits)
	if vErr != nil || uErr != nil || parts[0] == "" {
		return Target{}, ErrInvalid
	}
	t := Target{ID: parts[0], Version: version, Expires: time.Unix(unix, 0)}
	if len(parts) == onceFields {
		t.Once = parts[onceAt]
	}
	if !now.Before(t.Expires) {
		return t, ErrExpired
	}
	return t, nil
}

// ClampTTL holds a requested lifetime to (0, MaxTTL], taking the default for
// none.
func ClampTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return DefaultTTL
	}
	return min(ttl, MaxTTL)
}

// Params reads a mint request's version (default: current) and ttl in
// seconds, the lifetime clamped by ClampTTL. A malformed value is an error
// naming the parameter.
func Params(q url.Values, current int) (version int, ttl time.Duration, err error) {
	version = current
	if raw := q.Get("version"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return 0, 0, errors.New("version must be a version number")
		}
		version = n
	}
	if raw := q.Get("ttl"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return 0, 0, errors.New("ttl must be a whole number of seconds")
		}
		ttl = time.Duration(n) * time.Second
	}
	return version, ClampTTL(ttl), nil
}

// Minter signs a default-lifetime link to one asset version under base, the
// portal's public address. It is nil where there is no key to sign with, which
// is what a surface handing out links reads as "hand out none".
func Minter(key []byte, base string) func(assetID string, version int) (string, time.Time) {
	if key == nil {
		return nil
	}
	return func(assetID string, version int) (string, time.Time) {
		expires := time.Now().Add(DefaultTTL).Truncate(time.Second)
		return base + Path + Sign(key, Target{ID: assetID, Version: version, Expires: expires}), expires
	}
}

func mac(key []byte, payload string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(payload)) // a hash.Hash never returns an error
	return m.Sum(nil)
}
