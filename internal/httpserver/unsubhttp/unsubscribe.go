// Package unsubhttp serves the no-login unsubscribe endpoint linked from every
// notification email footer and named by the RFC 8058 List-Unsubscribe header.
//
// It also mints and verifies the HMAC token that link carries, so the one place
// that decides a token is valid is the one place that acts on it. What it
// changes are the ordinary email choices of the address the token names, for
// the email's category or for every one (#2906): off, one email a day, and
// back again (#3533). It changes email only; the Inbox keeps receiving.
package unsubhttp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// unsubMACLabel domain-separates the unsubscribe MAC from any other use of
// the key material.
const unsubMACLabel = "notification-unsubscribe:"

// UnsubToken returns the opaque token an email footer's unsubscribe link
// carries for recipient. The token binds the address with an HMAC so only a
// holder of the emailed link can opt that address out; it deliberately never
// expires, since a stale footer link that stops working strands exactly the
// recipient the link exists for. It grants nothing but that address's email
// choices, which are keyed by bare email, so it works identically for account
// holders and recipients with no account (#1001).
func UnsubToken(key []byte, email string) string {
	email = canonicalEmail(email)
	return base64.RawURLEncoding.EncodeToString([]byte(email)) + "." +
		base64.RawURLEncoding.EncodeToString(unsubMAC(key, email))
}

// VerifyUnsubToken validates tok and returns the recipient address it was
// minted for. ok is false for a malformed token or a MAC mismatch.
func VerifyUnsubToken(key []byte, tok string) (email string, ok bool) {
	emailPart, macPart, found := strings.Cut(tok, ".")
	if !found {
		return "", false
	}
	emailBytes, err := base64.RawURLEncoding.DecodeString(emailPart)
	if err != nil {
		return "", false
	}
	mac, err := base64.RawURLEncoding.DecodeString(macPart)
	if err != nil {
		return "", false
	}
	email = canonicalEmail(string(emailBytes))
	if !hmac.Equal(mac, unsubMAC(key, email)) {
		return "", false
	}
	return email, true
}

// unsubMAC computes the HMAC binding an address to the unsubscribe action.
func unsubMAC(key []byte, email string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(unsubMACLabel + email))
	return mac.Sum(nil)
}

// canonicalEmail lowercases and trims an address so minting and verification
// agree with the preference store's keying.
func canonicalEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
