//go:build integration

package whsource_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// TestStoreUpdate_RealDB_WritesOverWhatWasReadOnly: the whole record is
// written, so of two changes made from one reading the second is refused and
// the first stays as it is.
func TestStoreUpdate_RealDB_WritesOverWhatWasReadOnly(t *testing.T) {
	ctx, st := t.Context(), whsource.NewStore(testdb.New(t), nil)
	require.NoError(t, st.Create(ctx, whsource.Source{Name: "team-inbox", Connection: "scratch", Config: whsource.Config{RawRetentionDays: 1}}))
	read, err := st.Get(ctx, "team-inbox")
	require.NoError(t, err)

	first, second := read, read
	first.Config.RawRetentionDays, second.Enabled = 7, true
	first.UpdatedAt, err = st.Update(ctx, first)
	require.NoError(t, err)
	_, err = st.Update(ctx, second)
	require.ErrorIs(t, err, whsource.ErrChanged)
	now, err := st.Get(ctx, "team-inbox")
	require.NoError(t, err)
	assert.Equal(t, 7, now.Config.RawRetentionDays)
	assert.False(t, now.Enabled)

	first.Enabled = true
	_, err = st.Update(ctx, first)
	require.NoError(t, err, "the time an update answers is the one the next compares")
	read.Name = "none"
	_, err = st.Update(ctx, read)
	require.ErrorIs(t, err, whsource.ErrNotFound)
}
