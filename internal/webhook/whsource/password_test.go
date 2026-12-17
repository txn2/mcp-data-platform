package whsource

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMailboxWaitingForItsPassword pins #3129: a mailbox source may name the
// person who sets its password in place of carrying it, and cannot be
// enabled until they have.
func TestMailboxWaitingForItsPassword(t *testing.T) {
	src := imapSource().WithDefaults()
	src.Name, src.Auth.Secret, src.Auth.SecretSetter, src.Enabled = "team-inbox", "", "lee@example.com", false
	require.NoError(t, Validate(src))
	assert.True(t, src.WaitsForPassword())

	src.Enabled = true
	err := Validate(src)
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, "team-inbox has no password. lee@example.com sets it from their Profile page, or an administrator enters it in Edit.", err.Error())

	src.Auth.SecretSetter = ""
	require.ErrorContains(t, Validate(src), "or name the person who sets it as auth.secret_setter")

	for _, bad := range []string{"lee", "a@b@c", "lee @example.com", "<lee@example.com>", "a@example.com,b@example.com"} {
		src.Auth.SecretSetter, src.Enabled = bad, false
		require.ErrorContains(t, Validate(src), "auth.secret_setter must be one person's email address", bad)
	}

	src.Auth.Secret, src.Auth.SecretSetter, src.Enabled = "app-password", "lee@example.com", true
	require.NoError(t, Validate(src), "once set it may be enabled")
	assert.False(t, src.WaitsForPassword())
	http := Source{Config: Config{Input: InputHTTP}}
	assert.False(t, http.WaitsForPassword())
}
