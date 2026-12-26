//go:build integration

package tablelist

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
)

func TestDetail_OfWhatIsNoFileOfTheLibrary_RealDB(t *testing.T) {
	s, v := seed(t), member("alice@example.com")
	run(t, s.DB, `UPDATE portal_assets SET description = 'What people said' WHERE id = 'ast_1'`)
	d, err := s.Detail(t.Context(), v, "stuck", request(t, s, ""))
	require.NoError(t, err)
	assert.Equal(t, []string{"What people said", "jsonl"}, []string{d.Description, d.Format})

	d, err = s.Detail(t.Context(), v, "hook", request(t, s, ""))
	require.NoError(t, err)
	assert.Empty(t, d.Description+d.Format, "events are no file")
	assert.Contains(t, d.SQL, "scratch.uploads.webhook_orders")
	assert.Contains(t, d.SQL, "\nLIMIT 100")
	assert.NotContains(t, d.SQL, "SELECT store")

	d, err = s.Detail(t.Context(), v, "silent", request(t, s, ""))
	require.NoError(t, err)
	assert.Equal(t, []tablecsv.Column{}, d.Declared, "a table that was never made says no columns, not null")
}

func TestDetail_SaysWhoChangedIt_RealDB(t *testing.T) {
	s, v := seed(t), member("alice@example.com")
	d, err := s.Detail(t.Context(), v, "ok", request(t, s, ""))
	require.NoError(t, err)
	assert.Nil(t, d.ChangedAt)
	run(t, s.DB, `UPDATE table_registrations SET revision = 4, changed_by = 'bob@example.com', changed_at = NOW() WHERE id = 'ok'`)
	d, err = s.Detail(t.Context(), v, "ok", request(t, s, ""))
	require.NoError(t, err)
	assert.Equal(t, []string{"4", "bob@example.com"}, []string{d.BaseVersion, d.ChangedBy})
	assert.NotNil(t, d.ChangedAt)
}

func TestHolderOfAName_RealDB(t *testing.T) {
	s := seed(t)
	at := tableregister.Target{Connection: "main", Catalog: "scratch", Schema: "uploads", Table: "answers"}
	by, id, err := s.Holder(t.Context(), at)
	require.NoError(t, err)
	assert.Equal(t, []string{"bob@example.com", "stuck"}, []string{by, id})
	at.Connection = "finance"
	by, id, err = s.Holder(t.Context(), at)
	require.NoError(t, err)
	assert.Empty(t, by+id, "the same name on another connection is free")
}

func TestNamesOfNothing_RealDB(t *testing.T) {
	s := seed(t)
	rows, err := s.Rows(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, rows)
	names, err := s.FileNames(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, names)
}

// A database that does not answer is not a table that is not there, a name
// that is free or a table that nothing uses.
func TestAFailingDatabase_RealDB(t *testing.T) {
	s, v := seed(t), member("alice@example.com")
	all := request(t, s, "")
	require.NoError(t, s.DB.Close())
	for name, read := range map[string]func() error{
		"list":   func() error { _, err := s.Read(t.Context(), v, all); return err },
		"detail": func() error { _, err := s.Detail(t.Context(), v, "ok", all); return err },
		"uses":   func() error { _, err := s.UsedBy(t.Context(), v, "stores"); return err },
		"holder": func() error {
			_, _, err := s.Holder(t.Context(), tableregister.Target{Connection: "main", Catalog: "scratch", Schema: "uploads", Table: "answers"})
			return err
		},
		"rows":  func() error { _, err := s.Rows(t.Context(), []string{"ok"}); return err },
		"names": func() error { _, err := s.FileNames(t.Context(), []Source{{Kind: "asset", ID: "ast_1"}}); return err },
	} {
		err := read()
		require.Error(t, err, name)
		assert.NotErrorIs(t, err, ErrNoTable, name)
	}
}
