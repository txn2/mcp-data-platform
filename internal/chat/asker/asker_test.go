package asker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

func TestWhatAnAssistantIsCalled(t *testing.T) {
	for said, want := range map[string]string{
		"":                       AnAssistant,
		" \x00\n ":               AnAssistant,
		"An API key":             AnAssistant, // it does not pass for a program
		" Claude\x00 Code ":      "Claude Code",
		strings.Repeat("é", 100): strings.Repeat("é", maxClient),
	} {
		assert.Equal(t, want, clientName(said), "%q", said)
	}
}

// Who it is takes no database where no API key is asked about.
func TestWhoAsks(t *testing.T) {
	_, err := Of(t.Context(), nil)
	assert.ErrorIs(t, err, ErrNoAddress)
	as := func(authType string) Asker {
		got, err := Of(access.ContextWithUser(t.Context(), &access.User{Email: " Kim@Example.com ", AuthType: authType}), nil)
		assert.NoError(t, err)
		return got
	}
	assert.Equal(t, Asker{Email: "kim@example.com", Themselves: true}, as(middleware.AuthTypeOAuth))
	assert.Equal(t, Asker{Email: "kim@example.com", With: AProgram}, as(middleware.AuthTypeAPIKey), "a key of the configuration")
	assert.False(t, as("something new").Themselves)

	ctx := access.ContextWithUser(t.Context(), &access.User{Email: "kim@example.com", AuthType: middleware.AuthTypeAPIKey})
	got, err := Of(WithVia(ctx, Via{Client: "Claude", AuthType: middleware.AuthTypeOAuth, GoesOn: true}), nil)
	assert.NoError(t, err)
	assert.Equal(t, Asker{Email: "kim@example.com", Themselves: true, With: "Claude", GoesOn: true}, got, "how the caller of the tool signed in counts")
	assert.True(t, got.Assistant())
	assert.False(t, as(middleware.AuthTypeOAuth).Assistant())
}
