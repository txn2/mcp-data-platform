package alertwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/settingsapi"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// directoryUsers holds one confirmed person in ops; reading anyone else is
// not found, and broken@ fails.
type directoryUsers struct{ user.Store }

func (directoryUsers) List(context.Context, user.Filter) ([]user.User, int, error) {
	return []user.User{{Email: "ana@example.com", Roles: []string{"ops-role"}}}, 1, nil
}

func (directoryUsers) Get(_ context.Context, email string) (*user.User, error) {
	switch email {
	case "ana@example.com":
		return &user.User{Email: email}, nil
	case "broken@example.com":
		return nil, errors.New("directory down")
	}
	return nil, user.ErrNotFound
}

// TestRecipientDirectory is the preview's reading of the registry and the
// directory (#2909): every persona by name with its people, an address the
// directory does not hold reported as having no account, and a read that
// fails never reported as one.
func TestRecipientDirectory(t *testing.T) {
	pr := persona.NewRegistry()
	require.NoError(t, pr.Register(&persona.Persona{Name: "ops", DisplayName: "Operations", Roles: []string{"ops-role"}}))
	require.NoError(t, pr.Register(&persona.Persona{Name: "analyst", DisplayName: "Analyst", Roles: []string{"an"}}))
	d := newRecipientDirectory(pr, directoryUsers{})
	require.NotNil(t, d)
	ctx := context.Background()
	assert.Equal(t, []settingsapi.PersonaOption{
		{Name: "analyst", DisplayName: "Analyst"},
		{Name: "ops", DisplayName: "Operations", People: 1},
	}, d.Personas(ctx))
	assert.True(t, d.HasAccount(ctx, "ana@example.com"))
	assert.False(t, d.HasAccount(ctx, "vendor@partner.example"))
	assert.True(t, d.HasAccount(ctx, "broken@example.com"), "a failed read is not a missing account")

	assert.Nil(t, newRecipientDirectory(nil, directoryUsers{}))
	assert.Nil(t, newRecipientDirectory(pr, nil))
}
