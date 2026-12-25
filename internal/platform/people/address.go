package people

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	// maxStatedPart is how much of a stated address its stand-in shows.
	maxStatedPart = 40
	// standInBytes is how much of the hash of the user id a stand-in has.
	standInBytes = 10
)

// settled is the one place that decides whether an address may stand for a
// person. An identity provider that states an address as not verified says that
// it may be somebody else's, so the person gets an address of their own
// instead: one made from their user id, that nobody else has and that receives
// no mail. Every owner, share, team, approval and list then compares that one
// and needs no check of its own. What they own under their user id stays
// theirs. UnverifiedEmail keeps the address that was stated, to tell them.
//
// A provider that sends no such claim is trusted, except with an address of a
// domain the platform makes addresses in.
func settled(info *middleware.UserInfo) *middleware.UserInfo {
	if info == nil || info.Email == "" || !fromProvider(info) || !statedUnverified(info) && !ours(info.Email) {
		return info
	}
	c := *info
	c.SignedInEmail, c.UnverifiedEmail = info.Email, info.Email
	c.Email = standIn(info.Email, info.UserID)
	c.Claims = maps.Clone(info.Claims)
	if c.Claims == nil {
		c.Claims = map[string]any{}
	}
	c.Claims[claimEmailVerified] = false
	// What an automation reads of its caller is the address they act under.
	for _, name := range []string{"preferred_username", "upn"} {
		if said, _ := c.Claims[name].(string); normalize(said) == normalize(info.Email) {
			delete(c.Claims, name)
		}
	}
	c.Claims[claimEmail] = c.Email
	return &c
}

// fromProvider reports whether an identity provider stated the address.
func fromProvider(info *middleware.UserInfo) bool {
	switch info.AuthType {
	case middleware.AuthTypeAPIKey, middleware.AuthTypeScript, middleware.AuthTypeAnonymous, middleware.AuthTypeNoop:
		return false
	}
	return true
}

// statedUnverified reports whether the claims say in so many words that the
// address is not verified; some providers send the claim as a string.
func statedUnverified(info *middleware.UserInfo) bool {
	switch v := info.Claims[claimEmailVerified].(type) {
	case bool:
		return !v
	case string:
		return !strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return false
}

// silent reports whether the claims do not say whether the address is
// verified.
func silent(info *middleware.UserInfo) bool {
	_, said := info.Claims[claimEmailVerified]
	return !said
}

// ours reports whether an address is in a domain only the platform makes
// addresses in.
func ours(email string) bool {
	address := normalize(email)
	domain := address[strings.LastIndex(address, "@")+1:]
	return domain == auth.SyntheticEmailDomain || domain == auth.UnverifiedEmailDomain
}

// standIn is the address of a person whose own is not verified. It shows what
// was stated to whoever reads it, and the user id makes it theirs alone.
func standIn(stated, userID string) string {
	sum := sha256.Sum256([]byte(userID))
	shown := strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '.'
	}, normalize(stated)), ".")
	for strings.Contains(shown, "..") {
		shown = strings.ReplaceAll(shown, "..", ".")
	}
	if len(shown) > maxStatedPart {
		shown = strings.TrimRight(shown[:maxStatedPart], ".")
	}
	if shown != "" {
		shown += "-"
	}
	return shown + hex.EncodeToString(sum[:standInBytes]) + "@" + auth.UnverifiedEmailDomain
}
