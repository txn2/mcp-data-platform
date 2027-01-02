package asker

import (
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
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

// A key opens a person's own chats only where they made it for themselves.
func TestAKeyIsTheirOwnWhereTheyMadeIt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // a mock
	ctx := access.ContextWithUser(t.Context(), &access.User{Email: "Kim@example.com", AuthType: middleware.AuthTypeAPIKey, APIKeyID: "k1"})
	for _, own := range []bool{true, false} {
		mock.ExpectQuery("FROM api_keys").WithArgs("k1", "kim@example.com").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(own))
		got, err := Of(ctx, db)
		require.NoError(t, err)
		assert.Equal(t, Asker{Email: "kim@example.com", Themselves: own, With: AProgram}, got)
	}
	mock.ExpectQuery("FROM api_keys").WillReturnError(errors.New("no database"))
	got, err := Of(ctx, db)
	require.ErrorContains(t, err, "reading who made an API key")
	assert.False(t, got.Themselves, "not their own while nobody can say")
	require.NoError(t, mock.ExpectationsWereMet())
}

// An automation and a tool other than manage_chat are refused, whoever they run for.
func TestAnotherToolIsRefused(t *testing.T) {
	ctx := access.ContextWithUser(t.Context(), &access.User{Email: "kim@example.com", AuthType: middleware.AuthTypeOAuth})
	_, err := Of(selfcall.MarkTool(ctx), nil)
	assert.ErrorIs(t, err, ErrByTool)
	_, err = Of(WithVia(selfcall.MarkTool(ctx), Via{AuthType: middleware.AuthTypeOAuth}), nil)
	assert.NoError(t, err, "manage_chat says that it is the one")
}
