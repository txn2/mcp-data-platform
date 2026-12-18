package fileread

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

// headerColumns is the columns a CSV's header declares, read the way a
// registration that leaves header out reads them.
func headerColumns(t *testing.T, body []byte) ([]tablecsv.Column, error) {
	t.Helper()
	record, err := FirstRecord(body)
	if err != nil {
		return nil, err
	}
	return Columns(Shape{}, record)
}

// TestHeaderColumns covers what a real exported CSV actually looks like:
// a trailing comma, a repeated name, a BOM from a spreadsheet tool, quoted
// fields. A file is what it is, and a table that refuses to exist over an
// ordinary one helps nobody.
func TestHeaderColumns(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"plain", "store_id,vendor_code\n1,a\n", []string{"store_id", "vendor_code"}},
		{"trailing comma names the column positionally", "a,b,\n", []string{"a", "b", "column_3"}},
		{"repeated names are disambiguated", "id,id,id\n", []string{"id", "id_2", "id_3"}},
		{"case-insensitive collision", "ID,id\n", []string{"ID", "id_2"}},
		{"a BOM is not part of the first name", "\ufeffstore_id,b\n", []string{"store_id", "b"}},
		// The quoting is what makes this ONE field, which is the half being
		// pinned here. The comma itself does not survive into the name: Hive
		// stores a table's column list comma-separated and refuses a name
		// holding one, so the name this used to produce could never reach a
		// table (#1774).
		{
			"a quoted comma is one field, and the comma is dropped from the name",
			`"last, first",age` + "\n",
			[]string{"last first", "age"},
		},
		{"surrounding space is trimmed", " a , b \n", []string{"a", "b"}},
		{"a ragged file still has a header", "a,b\n1\n2,3,4\n", []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cols, err := headerColumns(t, []byte(tt.input))
			require.NoError(t, err)
			got := make([]string, 0, len(cols))
			for _, c := range cols {
				got = append(got, c.Name)
				assert.Equal(t, "VARCHAR", c.Type,
					"Hive CSV admits no other type, so nothing may declare one")
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestHeaderColumns_Refusals(t *testing.T) {
	_, err := headerColumns(t, nil)
	assert.ErrorIs(t, err, tablecsv.ErrEmptyHeader, "an empty file has no header")

	// encoding/csv skips a leading blank line, so the first non-blank line is
	// the header, which is what a file written with a trailing newline before
	// its content means.
	cols, err := headerColumns(t, []byte("\nstore_id,vendor\n1,a\n"))
	require.NoError(t, err)
	assert.Equal(t, "store_id", cols[0].Name)

	// A line of nothing but separators is not a header of unnamed columns.
	_, err = headerColumns(t, []byte(",,\n1,2,3\n"))
	assert.ErrorIs(t, err, tablecsv.ErrEmptyHeader)

	// A first line this wide is a line of data far more often than a header.
	wide := strings.Repeat("a,", MaxColumns+1)
	_, err = headerColumns(t, []byte(wide+"\n"))
	require.Error(t, err)
	isRefusal(t, err)
	assert.Contains(t, err.Error(), "more than the 512")
}

// TestHeaderColumns_AMarkBeforeAQuotedField is the shape #1774 was filed
// for. The mark is the first bytes of the first field, so encoding/csv reads
// <mark>"Post ID" as an unquoted field carrying a bare quote and fails on line
// 1 -- and every error was answered as "the file has no header row", about a
// header the file has.
func TestHeaderColumns_AMarkBeforeAQuotedField(t *testing.T) {
	cols, err := headerColumns(t, append([]byte{0xEF, 0xBB, 0xBF},
		[]byte("\"Post ID\",\"Page ID\",\"Title\"\np1,pg1,Hello\n")...))
	require.NoError(t, err)

	names := make([]string, 0, len(cols))
	for _, c := range cols {
		names = append(names, c.Name)
	}
	assert.Equal(t, []string{"Post ID", "Page ID", "Title"}, names)
}

// TestHeaderColumns_AnUnparseableHeaderNamesTheParseError. A file with
// nothing in it has no header row; one whose first line the reader could not
// parse has one, and the two must not be answered with the same sentence.
func TestHeaderColumns_AnUnparseableHeaderNamesTheParseError(t *testing.T) {
	_, err := headerColumns(t, []byte("a,he said \"hi\"\n1,2\n"))
	require.Error(t, err)

	isRefusal(t, err)
	assert.NotErrorIs(t, err, tablecsv.ErrEmptyHeader)
	assert.Contains(t, err.Error(), "the file's first line could not be read as a CSV header")
	assert.Contains(t, err.Error(), "bare \" in non-quoted-field")

	_, empty := headerColumns(t, nil)
	assert.ErrorIs(t, empty, tablecsv.ErrEmptyHeader, "and a file with nothing in it still says that")
}
