package tableparquet

import (
	"bytes"
	"errors"
	"testing"

	"github.com/parquet-go/parquet-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

// TestStreamWriter_CutsRowGroupsAsItWrites: a file of more rows than a row
// group holds is written as several groups, so no more than one is held in
// memory, and every row reads back under the declared columns (#3147).
func TestStreamWriter_CutsRowGroupsAsItWrites(t *testing.T) {
	cols := []tabletype.Column{
		{Name: "id", Type: tabletype.Type{Kind: tabletype.Bigint}},
		{Name: "name", Type: tabletype.Type{Kind: tabletype.Varchar}},
	}
	var out bytes.Buffer
	w, err := NewStreamWriter(&out, cols)
	require.NoError(t, err)
	const rows = streamGroupRows*2 + 7
	for i := range rows {
		require.NoError(t, w.WriteRow([]any{int64(i), "row"}))
	}
	require.NoError(t, w.Close())
	assert.EqualValues(t, rows, w.Rows())

	f, err := parquet.OpenFile(bytes.NewReader(out.Bytes()), int64(out.Len()))
	require.NoError(t, err)
	assert.Len(t, f.RowGroups(), 3, "two full groups and the rest")
	assert.EqualValues(t, rows, f.NumRows())

	got, _, err := Columns(bytes.NewReader(out.Bytes()), int64(out.Len()))
	require.NoError(t, err)
	assert.Equal(t, cols, got)
}

// TestStreamWriter_Refusals: a name the reader cannot read back, a type no
// file can hold, a value its column cannot hold, and a write that fails.
func TestStreamWriter_Refusals(t *testing.T) {
	_, err := NewStreamWriter(&bytes.Buffer{}, []tabletype.Column{
		{Name: "a", Type: tabletype.Type{Kind: tabletype.Varchar}},
		{Name: "A", Type: tabletype.Type{Kind: tabletype.Varchar}},
	})
	require.Error(t, err)

	w, err := NewStreamWriter(&bytes.Buffer{}, []tabletype.Column{{Name: "n", Type: tabletype.Type{Kind: tabletype.Bigint}}})
	require.NoError(t, err)
	require.Error(t, w.WriteRow([]any{"not a number"}))

	w, err = NewStreamWriter(failingWriter{}, []tabletype.Column{{Name: "s", Type: tabletype.Type{Kind: tabletype.Varchar}}})
	require.NoError(t, err)
	for range 3 {
		_ = w.WriteRow([]any{"x"})
	}
	require.ErrorContains(t, w.Close(), "closing the Parquet file")
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }
