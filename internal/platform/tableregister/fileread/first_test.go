package fileread

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

func TestFirstRecords(t *testing.T) {
	t.Parallel()
	file := &memObjects{body: []byte("\xef\xbb\xbfid,total\n1,10\n2,20\n3,30\n")}
	got, err := FirstRecords(t.Context(), file, "b", "f.csv", 3)
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"id", "total"}, {"1", "10"}, {"2", "20"}}, got)
	got, err = FirstRecords(t.Context(), file, "b", "f.csv", 50)
	require.NoError(t, err)
	assert.Len(t, got, 4, "a file with fewer rows has fewer")

	got, err = FirstRecords(t.Context(), &memObjects{body: []byte("id,total\n1,10\n2,\"20\n")}, "b", "f.csv", 50)
	isRefusal(t, err)
	assert.Len(t, got, 2, "what stands before the line that is no CSV can be shown")
	_, err = FirstRecords(t.Context(), &memObjects{getErr: errors.New("down")}, "b", "f.csv", 5)
	require.Error(t, err)
	var refused *RefusalError
	assert.NotErrorAs(t, err, &refused, "a store that is down is not the fault of the file")
}

func TestCheckValues(t *testing.T) {
	t.Parallel()
	typed := Shape{Given: []tablecsv.Column{{Name: "id", Type: "BIGINT"}, {Name: "day", Type: "DATE"}}}
	bare := typed
	bare.Headerless = true
	for name, c := range map[string]struct {
		shape  Shape
		body   string
		line   int
		column string
	}{
		"every value fits":           {typed, "id,day\n1,2026-12-24\n,\n", 0, ""},
		"a header is not a value":    {typed, "number,date\n1,2026-12-24\n", 0, ""},
		"the first line is a row":    {bare, "one,2026-12-24\n", 1, "id"},
		"a value further down":       {typed, "id,day\n1,2026-12-24\n2,tomorrow\n", 3, "day"},
		"a row with too few values":  {typed, "id,day\n1\n2,tomorrow\n", 0, ""},
		"more than it looks through": {typed, "id,day\n" + strings.Repeat("1,2026-12-24\n", checkedRows) + "x,x\n", 0, ""},
	} {
		err := CheckValues(t.Context(), &memObjects{body: []byte(c.body)}, "b", "f.csv", c.shape)
		if c.line == 0 {
			assert.NoError(t, err, name)
			continue
		}
		var refused *RefusalError
		require.ErrorAs(t, err, &refused, name)
		assert.Equal(t, c.line, refused.Line, name)
		assert.Equal(t, c.column, refused.Column, name)
	}
	isRefusal(t, CheckValues(t.Context(), &memObjects{body: []byte("id\n1\n")}, "b", "f.csv", typed))
}

func TestCheckColumns(t *testing.T) {
	t.Parallel()
	got, err := CheckColumns([]tablecsv.Column{{Name: "id", Type: "bigint"}, {Name: "note"}})
	require.NoError(t, err)
	assert.Equal(t, []tablecsv.Column{{Name: "id", Type: "BIGINT"}, {Name: "note", Type: tablecsv.ColumnType}}, got)
	for name, c := range map[string]struct {
		columns []tablecsv.Column
		column  string
	}{
		"no name":            {[]tablecsv.Column{{Name: ""}}, ""},
		"no type":            {[]tablecsv.Column{{Name: "id", Type: "money"}}, "id"},
		"one a CSV has not":  {[]tablecsv.Column{{Name: "ids", Type: "ARRAY(BIGINT)"}}, "ids"},
		"two apart by case":  {[]tablecsv.Column{{Name: "id"}, {Name: "ID"}}, ""},
		"a name with a coma": {[]tablecsv.Column{{Name: "a,b"}}, "a,b"},
	} {
		_, err := CheckColumns(c.columns)
		var refused *RefusalError
		require.ErrorAs(t, err, &refused, name)
		assert.Equal(t, c.column, refused.Column, name)
	}
}
