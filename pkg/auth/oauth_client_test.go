package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// A token is refused once the client it was issued to is revoked (#2958), and
// one whose client cannot be read signs no one in.
func TestOAuthJWTAuthenticator_ClientRevoked(t *testing.T) {
	key, issuer := []byte("test-signing-key-at-least-32-bytes-long"), "https://oauth.example.com"
	asked := ""
	var revoked bool
	var storeErr error
	a, err := NewOAuthJWTAuthenticator(OAuthJWTConfig{
		Issuer: issuer, SigningKey: key,
		ClientRevoked: func(_ context.Context, id string) (bool, error) { asked = id; return revoked, storeErr },
	})
	require.NoError(t, err)
	token := func(clientID string) context.Context {
		claims := jwt.MapClaims{"iss": issuer, "sub": "jane", "aud": issuer, "exp": time.Now().Add(time.Hour).Unix()}
		if clientID != "" {
			claims["client_id"] = clientID
		}
		signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
		require.NoError(t, err)
		return WithToken(context.Background(), signed)
	}

	info, err := a.Authenticate(token("gemini"))
	require.NoError(t, err)
	assert.Equal(t, "jane", info.UserID)
	assert.Equal(t, "gemini", asked)

	_, err = a.Authenticate(token(""))
	require.Error(t, err, "a token that names no client cannot be revoked, so it is not accepted")

	revoked = true
	_, err = a.Authenticate(token("gemini"))
	require.ErrorIs(t, err, errClientRevoked)
	assert.Equal(t, opsobs.AuthReasonRevoked, AttemptReason(err))

	revoked, storeErr = false, errors.New("down")
	info, err = a.Authenticate(token("gemini"))
	require.ErrorIs(t, err, middleware.ErrValidationUnavailable)
	assert.Nil(t, info)
}
