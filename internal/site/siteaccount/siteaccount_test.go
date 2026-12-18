package siteaccount

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func lee(_ context.Context, email string) bool { return email == "lee@example.com" }

func TestAnswer(t *testing.T) {
	ctx := context.Background()
	known := Answer(ctx, lee, &site.Grant{Email: "lee@example.com", Level: site.LevelView})
	assert.Equal(t, new(true), known.AccountExists)
	assert.Empty(t, known.Note)
	assert.Equal(t, "lee@example.com", known.Email, "the grant as stored")

	unknown := Answer(ctx, lee, &site.Grant{Email: "jo@example.org"})
	assert.Equal(t, new(false), unknown.AccountExists)
	assert.Contains(t, unknown.Note, "jo@example.org has not signed in to the platform yet")

	assert.Equal(t, new(false), Answer(ctx, nil, &site.Grant{Email: "lee@example.com"}).AccountExists, "no directory claims no account")
	persona := Answer(ctx, lee, &site.Grant{Persona: "analyst"})
	assert.Nil(t, persona.AccountExists)
	assert.Empty(t, persona.Note)
	assert.Nil(t, Answer(ctx, lee, nil).Grant)
}

func TestNotSignedIn(t *testing.T) {
	ctx := context.Background()
	grants := []site.Grant{{Email: "lee@example.com"}, {Persona: "analyst"}, {Email: "jo@example.org"}, {Email: "jo@example.org"}}
	assert.Equal(t, []string{"jo@example.org"}, NotSignedIn(ctx, lee, grants))
	assert.Equal(t, []string{"lee@example.com", "jo@example.org"}, NotSignedIn(ctx, nil, grants))
	assert.Equal(t, []string{}, NotSignedIn(ctx, lee, nil))
}
