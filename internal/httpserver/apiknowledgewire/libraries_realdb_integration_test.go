//go:build integration

package apiknowledgewire

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// The newer versions of a vendor's library are told to somebody who can open
// its catalog, and to nobody else (#3422).
func TestCodeLibraries_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, stmt := range []string{
		`INSERT INTO api_catalogs (id, name, version, display_name) VALUES ('vectorline', 'vectorline', 'v1', 'Vectorline')`,
		`INSERT INTO vendor_automations (catalog_id, name, version, kind, description, source, source_hash, current) VALUES
			('vectorline', 'batching', 1, 'library', 'First.', 'one', 'a', false), ('vectorline', 'batching', 2, 'library', 'Faster.', 'two', 'b', true),
			('vectorline', 'embed', 1, 'template', 'A template.', 'three', 'c', true)`,
	} {
		_, err := db.ExecContext(t.Context(), stmt)
		require.NoError(t, err)
	}
	f := testFeature(t)
	f.store = &apiknowledge.Store{DB: db}
	libs := f.CodeLibraries()
	as := func(role string) *access.User { return &access.User{Email: "dana@example.com", Roles: []string{role}} }

	got, err := libs.Versions(access.ContextWithUser(t.Context(), as("dp_eng")), "vectorline/batching")
	require.NoError(t, err)
	require.Len(t, got.Versions, 2)
	assert.True(t, got.Trusted && got.Seen)
	assert.Equal(t, 2, got.Versions[0].Version, "newest first")
	assert.Equal(t, "Faster.", got.Versions[0].Description)

	got, err = libs.Versions(access.ContextWithUser(t.Context(), as("dp_sales")), "vectorline/batching")
	require.NoError(t, err)
	assert.Empty(t, got.Versions)
	assert.Empty(t, got.Vendor, "not even whose it is")
	assert.False(t, got.Seen)

	source, err := libs.Source(t.Context(), "vectorline/batching", 1)
	require.NoError(t, err)
	assert.Equal(t, "one", source)
	_, err = libs.Source(t.Context(), "vectorline/batching", 0)
	require.ErrorIs(t, err, scriptlib.ErrNotFound)
	_, err = libs.Source(t.Context(), "vectorline/embed", 1)
	require.ErrorIs(t, err, scriptlib.ErrNotFound, "a template is no library")
	assert.Nil(t, (*Feature)(nil).CodeLibraries())
}
