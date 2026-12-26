//go:build integration

package appstore

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Everything an application's pages edit refuses a save that began from an
// earlier version, and names who saved since (#3369, #3370, #3376, #3377).
func TestSavesNoticeEachOther_RealDB(t *testing.T) {
	db := testdb.New(t)
	s, ctx := New(db), context.Background()
	made := &application.Application{Name: "versions", OwnerEmail: owner, CreatedBy: owner}
	require.NoError(t, s.Create(ctx, made))
	read := func() *application.Application {
		t.Helper()
		a, err := s.Get(ctx, made.ID)
		require.NoError(t, err)
		return a
	}
	variable := func() string {
		t.Helper()
		vars, err := s.Variables(ctx, made.ID)
		require.NoError(t, err)
		return application.VariableVersion(vars, "MODE")
	}

	for name, c := range map[string]struct {
		version func() string
		save    func(ctx context.Context, by, value string) error
	}{
		"record": {
			version: func() string { return read().Version },
			save: func(ctx context.Context, by, value string) error {
				a := read()
				a.Description, a.ChangedBy = value, by
				return s.Update(ctx, a)
			},
		},
		"contract": {
			version: func() string { return read().Version },
			save: func(ctx context.Context, by, value string) error {
				before := read()
				err := s.SetContract(ctx, made.ID, len(value), by)
				if after := read(); err == nil {
					assert.Equal(t, []any{len(value), before.OwnerEmail, before.Description}, []any{after.ContractVersion, after.OwnerEmail, after.Description})
				}
				return err
			},
		},
		"rules": {
			version: func() string { return read().Environments[0].Version },
			save: func(ctx context.Context, by, value string) error {
				who := map[bool]string{true: "people", false: "anyone"}[strings.HasPrefix(value, "first")]
				return s.SetEnvironmentRules(ctx, made.ID, "prod", application.EnvironmentRules{WhoMayRelease: &who}, by)
			},
		},
		"secret connections": {
			version: func() string { return application.SecretConnectionsVersion(read().SecretConnections) },
			save: func(ctx context.Context, by, value string) error {
				return s.SetSecretConnections(ctx, made.ID, []string{value}, by)
			},
		},
		"variable": {
			version: variable,
			save: func(ctx context.Context, by, value string) error {
				return s.SaveVariable(ctx, made.ID, application.VariableChange{Name: "MODE", Set: map[string]string{"": value, "prod": value}, By: by})
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			opened := c.version()
			require.NoError(t, c.save(basedon.With(ctx, opened), "first@example.com", "first"))
			assert.NotEqual(t, opened, c.version())

			err := c.save(basedon.With(ctx, opened), "second@example.com", "second")
			var stale *basedon.StaleError
			require.ErrorAs(t, err, &stale)
			assert.Equal(t, "first@example.com", stale.By)
			assert.False(t, stale.At.IsZero())

			require.NoError(t, c.save(basedon.With(ctx, c.version()), "second@example.com", "second"))
			require.NoError(t, c.save(ctx, "agent@example.com", "third"), "a client that knows no version saves as before")
		})
	}

	require.NoError(t, s.SaveVariable(ctx, made.ID, application.VariableChange{Name: "MODE", Set: map[string]string{"": "x"}, Remove: []string{"prod", "none"}, By: owner}))
	vars, err := s.Variables(ctx, made.ID)
	require.NoError(t, err)
	require.Len(t, vars, 1)
	assert.Equal(t, "x", vars[0].Value)

	app, site, err := s.NameHeld(ctx, "versions")
	require.NoError(t, err)
	assert.Equal(t, []bool{true, false}, []bool{app, site})
	app, site, err = s.NameHeld(ctx, "versions-free")
	require.NoError(t, err)
	assert.Equal(t, []bool{false, false}, []bool{app, site})
}
