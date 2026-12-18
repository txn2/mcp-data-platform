package fileread

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

func isRefusal(t *testing.T, err error) {
	t.Helper()
	var refusal *RefusalError
	assert.ErrorAs(t, err, &refusal)
}

func TestParseColumnSpecs(t *testing.T) {
	cols, err := ParseColumnSpecs([]string{" id BIGINT", "amount decimal(10,2)", "name", "at TIMESTAMP"})
	require.NoError(t, err)
	assert.Equal(t, []tablecsv.Column{
		{Name: "id", Type: "BIGINT"},
		{Name: "amount", Type: "DECIMAL(10,2)"},
		{Name: "name", Type: "VARCHAR"},
		{Name: "at", Type: "TIMESTAMP(6)"},
	}, cols)

	none, err := ParseColumnSpecs(nil)
	require.NoError(t, err)
	assert.Nil(t, none)

	for _, bad := range [][]string{{"id ARRAY(VARCHAR)"}, {"id NOTATYPE"}, {""}, {"a", "A"}} {
		_, err := ParseColumnSpecs(bad)
		isRefusal(t, err)
	}
	many := make([]string, MaxColumns+1)
	for i := range many {
		many[i] = "c" + strconv.Itoa(i)
	}
	_, err = ParseColumnSpecs(many)
	isRefusal(t, err)
}

func TestShapeOfAndRecorded(t *testing.T) {
	no := false
	s, err := ShapeOf(&no, []string{"a BIGINT"})
	require.NoError(t, err)
	assert.True(t, s.Headerless)
	assert.True(t, s.HeaderAsked)
	assert.True(t, s.Typed())

	s, err = ShapeOf(nil, nil)
	require.NoError(t, err)
	assert.False(t, s.Headerless || s.HeaderAsked || s.Typed())
	_, err = ShapeOf(nil, []string{"a NOPE"})
	isRefusal(t, err)

	require.NoError(t, s.For(FormatJSONLines), "a shape that asks nothing suits any format")
	no2 := false
	asked, err := ShapeOf(&no2, nil)
	require.NoError(t, err)
	isRefusal(t, asked.For(FormatParquet))
	require.NoError(t, asked.For(FormatCSV))

	rec := Recorded(true, true, []tablecsv.Column{{Name: "a", Type: "BIGINT"}})
	assert.True(t, rec.Headerless)
	assert.True(t, rec.Typed())
	assert.Empty(t, Recorded(false, false, []tablecsv.Column{{Name: "a", Type: "VARCHAR"}}).Given,
		"columns read from a header are read again from the next version")
}

func TestLooksLikeData(t *testing.T) {
	for _, tt := range []struct {
		record []string
		want   bool
	}{
		{[]string{"1", "2", "3"}, true},
		{[]string{"2024-01-31", "west", "north"}, true},
		{[]string{"ann@example.com", "Ann"}, true},
		{[]string{"https://example.com", "x"}, true},
		{[]string{"id", "1,234.5", "9"}, true},
		{[]string{"store_id", "vendor_code"}, false},
		{[]string{"", " "}, false},
		{[]string{"name", "email @"}, false},
	} {
		assert.Equal(t, tt.want, looksLikeData(tt.record), "%v", tt.record)
	}
}

func TestWarning(t *testing.T) {
	long := strings.Repeat("9", 60)
	w := Warning(Shape{}, []string{long, "1", "2", "3"})
	assert.Contains(t, w, "…")
	assert.Contains(t, w, "header: false")
	assert.Empty(t, Warning(Shape{HeaderAsked: true}, []string{"1", "2"}), "a caller who said header: true has looked")
	assert.Empty(t, Warning(Shape{}, []string{"id", "name"}))
}

func TestColumns(t *testing.T) {
	_, err := Columns(Shape{}, make([]string, MaxColumns+1))
	isRefusal(t, err)
	_, err = Columns(Shape{}, []string{"", " "})
	require.ErrorIs(t, err, tablecsv.ErrEmptyHeader)

	cols, err := Columns(Shape{Headerless: true}, []string{"1", "2"})
	require.NoError(t, err)
	assert.Equal(t, []string{"col1", "col2"}, []string{cols[0].Name, cols[1].Name})

	given := []tablecsv.Column{{Name: "a", Type: "VARCHAR"}}
	_, err = Columns(Shape{Given: given}, []string{"1", "2"})
	isRefusal(t, err)
	cols, err = Columns(Shape{Given: given}, []string{"1"})
	require.NoError(t, err)
	assert.Equal(t, given, cols)

	cols, err = Columns(Shape{}, []string{"id", "id"})
	require.NoError(t, err)
	assert.Len(t, cols, 2)
}

func TestFirstRecord(t *testing.T) {
	_, err := FirstRecord(nil)
	require.ErrorIs(t, err, tablecsv.ErrEmptyHeader)
	_, err = FirstRecord([]byte("\"a,b\n"))
	isRefusal(t, err)
	assert.Contains(t, err.Error(), "could not be read as a CSV header")
	rec, err := FirstRecord([]byte("\xef\xbb\xbfid,name\n1,a\n"))
	require.NoError(t, err)
	assert.Equal(t, []string{"id", "name"}, rec)
}
