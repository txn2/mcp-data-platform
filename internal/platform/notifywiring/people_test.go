package notifywiring

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// userRows is the user directory; only what the wiring reads is implemented.
type userRows struct {
	user.Store
	rows []user.User
	err  error
}

func (u userRows) Get(_ context.Context, email string) (*user.User, error) {
	for _, r := range u.rows {
		if r.Email == email {
			return &r, u.err
		}
	}
	return nil, user.ErrNotFound
}

func (u userRows) List(context.Context, user.Filter) ([]user.User, int, error) {
	return u.rows, len(u.rows), u.err
}

// noShares is a share store where nothing is shared but with the given
// people.
type noShares struct {
	portal.ShareStore
	with []string
	// persona is a persona the asset is shared with, when set.
	persona string
}

func (n noShares) ListByAsset(_ context.Context, id string) ([]portaldomain.Share, error) {
	out := make([]portaldomain.Share, 0, len(n.with))
	for _, email := range n.with {
		out = append(out, portaldomain.Share{ID: "s", AssetID: id, SharedWithEmail: email, Permission: portaldomain.PermissionViewer})
	}
	if n.persona != "" {
		out = append(out, portaldomain.Share{ID: "p", AssetID: id, SharedWithPersona: n.persona, Permission: portaldomain.PermissionViewer})
	}
	return out, nil
}

func (noShares) GetActiveShareForTarget(context.Context, string, string, string, string) (*portaldomain.Share, error) {
	return nil, nil //nolint:nilnil // no share
}

func (noShares) GetUserAssetPermissionViaCollection(context.Context, string, string, string) (portaldomain.SharePermission, error) {
	return "", nil
}

func peopleDeps(t *testing.T) Deps {
	t.Helper()
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "admin", Roles: []string{"admin"}},
		{Name: "analyst", Roles: []string{"analyst"}, MessagePeople: true},
		{Name: "viewer", Roles: []string{"viewer"}},
	} {
		require.NoError(t, reg.Register(p))
	}
	resolver := people.NewResolver(nil)
	resolver.Set(people.Snapshot{
		Aliases:  map[string]string{"d@old.example.com": "dana@example.com"},
		Assigned: map[string][]string{"sam@example.com": {"admin"}},
		NoAccess: map[string]bool{"left@example.com": true},
	})
	return Deps{
		Users: userRows{rows: []user.User{
			{Email: "dana@example.com", FirstName: "Dana", Roles: []string{"viewer"}},
			{Email: "owner@example.com", Roles: []string{"viewer"}},
			{Email: "sam@example.com", Roles: []string{"viewer"}},
			{Email: "left@example.com", Roles: []string{"admin"}},
		}},
		People: resolver, Personas: reg, AdminPersona: "admin",
		Assets: stubAssetStore{asset: &portaldomain.Asset{ID: "a1", OwnerID: "u9", OwnerEmail: "owner@example.com"}},
		Shares: noShares{},
	}
}

func TestDirectory_PeopleAsTheySignIn(t *testing.T) {
	ctx := context.Background()
	dir := directoryOf(peopleDeps(t))

	u, err := dir.Get(ctx, "d@old.example.com")
	require.NoError(t, err)
	assert.Equal(t, "dana@example.com", u.Email, "another address they sign in with finds the person")

	for _, gone := range []string{"left@example.com", "who@example.com"} {
		_, err = dir.Get(ctx, gone)
		require.ErrorIs(t, err, user.ErrNotFound, gone)
	}
	found, total, err := dir.List(ctx, user.Filter{Query: "example"})
	require.NoError(t, err)
	assert.Len(t, found, 3)
	assert.Equal(t, 3, total)
	for _, p := range found {
		assert.NotEqual(t, "left@example.com", p.Email, "someone set to No access is not named")
	}
	assert.Nil(t, directoryOf(Deps{}))

	_, _, err = directoryOf(Deps{Users: userRows{err: errors.New("down")}}).List(ctx, user.Filter{})
	assert.Error(t, err)
}

// Who can open an asset is decided as if each person signed in now: the
// owner, and nobody without a share or an account. An administrator by an
// assigned persona holds no grant, and the portal refuses them the asset, so
// they cannot open it either (#3100); a share to that persona opens it.
func TestCanOpen_AsThePersonWouldSignIn(t *testing.T) {
	deps := peopleDeps(t)
	open := canOpenOf(deps, directoryOf(deps))
	require.NotNil(t, open)
	for email, want := range map[string]bool{
		"owner@example.com": true,
		"sam@example.com":   false,
		"dana@example.com":  false,
		"left@example.com":  false,
		"who@example.com":   false,
	} {
		assert.Equal(t, want, open(context.Background(), email, "a1"), email)
	}
	deps.Shares = noShares{with: []string{"dana@example.com", "left@example.com"}}
	open = canOpenOf(deps, directoryOf(deps))
	assert.True(t, open(context.Background(), "dana@example.com", "a1"), "a share opens it")
	assert.False(t, open(context.Background(), "left@example.com", "a1"), "a share does not, for someone set to No access")
	deps.Shares = noShares{persona: "admin"}
	open = canOpenOf(deps, directoryOf(deps))
	assert.True(t, open(context.Background(), "sam@example.com", "a1"), "a share to the persona assigned to them opens it")
	assert.False(t, open(context.Background(), "dana@example.com", "a1"), "and not for someone of another persona")
	assert.Nil(t, canOpenOf(Deps{}, nil))
	deps.Personas = nil
	assert.True(t, canOpenOf(deps, directoryOf(deps))(context.Background(), "owner@example.com", "a1"))
}

func TestMessagingAndGrants_AbsentPiecesStayAbsent(t *testing.T) {
	assert.Nil(t, messagingOf(nil))
	allowed := messagingOf(peopleDeps(t).Personas)
	assert.True(t, allowed("analyst"))
	assert.False(t, allowed("viewer"))
	assert.Nil(t, grantsOf(nil))
	assert.NotNil(t, grantsOf(noShares{}))
}
