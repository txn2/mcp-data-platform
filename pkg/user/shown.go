package user

import (
	"cmp"
	"strings"
)

// UnconfirmedDomain is the domain of the address the platform makes for a
// person whose identity provider has not confirmed the one it stated. It is
// auth.UnverifiedEmailDomain, which this package cannot import; a test holds
// the two together.
const UnconfirmedDomain = "unverified.local"

// notConfirmed follows the name of such a person wherever one is read.
const notConfirmed = " (address not confirmed)"

// Unconfirmed reports whether an address is one the platform made for a person
// whose own is not confirmed. Nobody has ever seen it and no mail reaches it,
// so it is written nowhere a person reads.
func Unconfirmed(email string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(email)), "@"+UnconfirmedDomain)
}

// Shown is how a person is written: their name, or their address when nobody
// gave one. A person whose address is not confirmed is said to be so.
func Shown(name, email string) string {
	if Unconfirmed(email) {
		return cmp.Or(strings.TrimSuffix(name, notConfirmed), "Somebody") + notConfirmed
	}
	return cmp.Or(name, email)
}
