package unsubhttp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var unsubKey = []byte("unsubscribe-test-key-32-bytes-ok")

func TestUnsubTokenRoundTrip(t *testing.T) {
	tok := UnsubToken(unsubKey, "Bob@Example.com ")
	email, ok := VerifyUnsubToken(unsubKey, tok)
	require.True(t, ok)
	assert.Equal(t, "bob@example.com", email, "the token canonicalizes to the prefs store's keying")
}

func TestVerifyUnsubTokenRejectsForgery(t *testing.T) {
	tok := UnsubToken(unsubKey, "bob@example.com")

	_, ok := VerifyUnsubToken([]byte("a-different-key-32-bytes-long!!!"), tok)
	assert.False(t, ok, "a token minted under another key must not verify")

	_, ok = VerifyUnsubToken(unsubKey, tok+"x")
	assert.False(t, ok)

	_, ok = VerifyUnsubToken(unsubKey, "no-separator")
	assert.False(t, ok)

	_, ok = VerifyUnsubToken(unsubKey, "!!!.###")
	assert.False(t, ok, "undecodable segments must not verify")

	// Swapping in a different address under the same MAC must fail.
	other := UnsubToken(unsubKey, "carol@example.com")
	_, macPart, _ := strings.Cut(tok, ".")
	otherEmailPart, _, _ := strings.Cut(other, ".")
	_, ok = VerifyUnsubToken(unsubKey, otherEmailPart+"."+macPart)
	assert.False(t, ok)
}
