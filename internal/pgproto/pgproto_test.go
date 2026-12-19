package pgproto

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The verifier is the one PostgreSQL computes for the password from the salt
// it carries, and neither repeats the password.
func TestNewPassword(t *testing.T) {
	password, verifier, err := NewPassword()
	require.NoError(t, err)
	raw, err := base64.RawURLEncoding.DecodeString(password)
	require.NoError(t, err)
	assert.Len(t, raw, 32)
	assert.NotContains(t, verifier, password)

	parts := strings.Split(verifier, "$")
	require.Len(t, parts, 3)
	assert.Equal(t, "SCRAM-SHA-256", parts[0])
	iterations, salt64, _ := strings.Cut(parts[1], ":")
	assert.Equal(t, "4096", iterations)
	salt, err := base64.StdEncoding.DecodeString(salt64)
	require.NoError(t, err)
	salted, err := pbkdf2.Key(sha256.New, password, salt, 4096, sha256.Size)
	require.NoError(t, err)
	mac := hmac.New(sha256.New, salted)
	_, _ = mac.Write([]byte("Client Key"))
	stored := sha256.Sum256(mac.Sum(nil))
	mac = hmac.New(sha256.New, salted)
	_, _ = mac.Write([]byte("Server Key"))
	enc := base64.StdEncoding.EncodeToString
	assert.Equal(t, enc(stored[:])+":"+enc(mac.Sum(nil)), parts[2])

	other, _, err := NewPassword()
	require.NoError(t, err)
	assert.NotEqual(t, password, other)
}

func TestCondition(t *testing.T) {
	assert.Equal(t, "query_canceled", Condition("57014"))
	// What a migration meets: something it names is not there, or is in the way.
	assert.Equal(t, "undefined_object", Condition("42704"))
	assert.Equal(t, "dependent_objects_still_exist", Condition("2BP01"))
	assert.Empty(t, Condition("XX999"))
}

func TestMajor(t *testing.T) {
	for version, want := range map[string]int{"17.6": 17, "18beta1": 18, "16.4 (Debian 16.4-1)": 16, "17": 17} {
		got, err := Major(version)
		require.NoError(t, err, version)
		assert.Equal(t, want, got)
	}
	_, err := Major("unknown")
	require.Error(t, err)
}
