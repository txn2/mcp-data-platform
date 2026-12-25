package connoauth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/siteaddr"
)

// A sign-in belongs to the place a person signed in for (#3470): the addresses
// its token is sent to, the token endpoint its refresh token is sent to, the
// authorization server, and the certificates that are trusted on the way. The
// place is kept with the token and with a sign-in under way, and a token is
// neither sent nor renewed for a connection that has another one.

// place is a sign-in's place as it is stored.
type place struct {
	SentTo []string `json:"sent_to,omitempty"`
	Token  string   `json:"token"`
	Issuer string   `json:"issuer,omitempty"`
	CA     string   `json:"ca,omitempty"`
}

// Place is where a sign-in made with c belongs, to be stored with it. It holds
// no secret.
func (c Config) Place() string {
	p := place{Token: siteOf(c.TokenURL)}
	for _, at := range c.SentTo {
		if at != "" {
			p.SentTo = append(p.SentTo, siteOf(at))
		}
	}
	if c.Registration != nil {
		p.Issuer = c.Registration.Issuer
	}
	if ca := strings.TrimSpace(c.CABundlePEM); ca != "" {
		sum := sha256.Sum256([]byte(ca))
		p.CA = hex.EncodeToString(sum[:])
	}
	out, _ := json.Marshal(p)
	return string(out)
}

// Holds reports whether a sign-in stored with the place was may be used with
// c. The rule is the one a save keeps a secret by: another path at the same
// host is the same place, and so is https in place of http, an address less,
// and no certificates of its own. A sign-in stored by a release before 1.200
// has no place and is held; its next renewal gives it one.
func (c Config) Holds(was string) bool {
	if was == "" {
		return true
	}
	var from, to place
	if json.Unmarshal([]byte(was), &from) != nil || json.Unmarshal([]byte(c.Place()), &to) != nil {
		return false
	}
	for _, at := range to.SentTo {
		if !slices.ContainsFunc(from.SentTo, func(had string) bool { return covers(had, at) }) {
			return false
		}
	}
	return covers(from.Token, to.Token) && from.Issuer == to.Issuer && (to.CA == "" || to.CA == from.CA)
}

// siteOf is an address by its scheme, host and port, or a bare host, as it is
// dialed.
func siteOf(at string) string {
	if u, err := url.Parse(at); err == nil && u.Host != "" {
		return siteaddr.Of(u).String()
	}
	return siteaddr.Host(at)
}

func covers(had, at string) bool {
	if had == at {
		return true
	}
	from, err := url.Parse(had)
	to, err2 := url.Parse(at)
	return err == nil && err2 == nil && from.Host != "" && to.Host != "" && siteaddr.Of(from).Covers(siteaddr.Of(to))
}
