package tableregister

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// CSV reading options (#3146): header and columns on a register.

func registerWith(t *testing.T, h *harness, req Request) (*Result, error) {
	t.Helper()
	req.Connection = "scratch"
	res, err := h.reg.Register(context.Background(), testCaller(), testSource(), req)
	settle(t, h, res)
	return res, err
}

// settle waits for the conversions a registration started (#3147) and reads
// the registration res answered back as it then stands.
func settle(t *testing.T, h *harness, res *Result) {
	t.Helper()
	h.reg.jobs.Wait()
	if res == nil {
		return
	}
	if got, err := h.store.Get(context.Background(), res.ID); err == nil {
		res.Registration = *got
	}
}

// headerlessBody is three columns with no header line.
const headerlessBody = "101,ACME-NW,4.5\n102,ACME-SE,3.0\n"

// TestRegister_HeaderFalseReadsEveryLineAsARow: with no names given the
// columns are col1.., the CREATE skips no line, and the choice is kept.
func TestRegister_HeaderFalseReadsEveryLineAsARow(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.objects.body = []byte(headerlessBody) })
	res, err := registerWith(t, h, Request{Header: new(false)})
	require.NoError(t, err)
	assert.Equal(t, []Column{{Name: "col1", Type: "VARCHAR"}, {Name: "col2", Type: "VARCHAR"}, {Name: "col3", Type: "VARCHAR"}}, res.Columns)
	assert.True(t, res.Headerless)
	assert.False(t, res.ColumnsGiven)
	assert.Empty(t, res.Warnings, "a caller who said header: false is not warned")
	ddl := h.trino.statements[len(h.trino.statements)-1]
	assert.NotContains(t, ddl, "skip_header_line_count", "the first line is a row")
	assert.Contains(t, ddl, "format = 'CSV'")
}

// TestRegister_ColumnsNameAHeaderlessFile: the names given are the table's,
// in order, and are kept on the record for the next version.
func TestRegister_ColumnsNameAHeaderlessFile(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.objects.body = []byte(headerlessBody) })
	res, err := registerWith(t, h, Request{Header: new(false), Columns: []string{"store_id", "vendor", "rebate"}})
	require.NoError(t, err)
	assert.Equal(t, []Column{{Name: "store_id", Type: "VARCHAR"}, {Name: "vendor", Type: "VARCHAR"}, {Name: "rebate", Type: "VARCHAR"}}, res.Columns)
	assert.True(t, res.ColumnsGiven)
	assert.Empty(t, res.ConvertedKey, "untyped names are read in place")

	// Given with a header, they replace the header's names.
	h2 := newHarness(t)
	res, err = registerWith(t, h2, Request{Columns: []string{"a", "b", "c"}})
	require.NoError(t, err)
	assert.Equal(t, "a", res.Registration.Columns[0].Name)
	assert.Contains(t, h2.trino.statements[len(h2.trino.statements)-1], "skip_header_line_count = 1")
}

// TestRegister_ColumnsRefusals: a count that does not match the file, a name
// or type the table cannot hold, and columns for a file that names its own.
func TestRegister_ColumnsRefusals(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.objects.body = []byte(headerlessBody) })
	_, err := registerWith(t, h, Request{Header: new(false), Columns: []string{"a", "b"}})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "2 column names were given and the file's first line has 3 fields")

	_, err = registerWith(t, h, Request{Columns: []string{"a", "A", "c"}})
	require.ErrorIs(t, err, ErrRefused)

	j := jsonlHarness(t, `{"a":1}`+"\n")
	_, err = j.reg.Register(context.Background(), testCaller(), jsonlSource(),
		Request{Connection: "scratch", Header: new(false)})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "for a CSV")
	assert.Empty(t, j.store.rows)
}

// TestRegister_AFirstLineThatLooksLikeDataWarns is decision 7: the file is
// read as asked -- the first line is the header -- and the answer warns,
// naming header: false. A caller who said header: true is not warned.
func TestRegister_AFirstLineThatLooksLikeDataWarns(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.objects.body = []byte("1,2,3\n4,5,6\n") })
	res, err := registerWith(t, h, Request{})
	require.NoError(t, err)
	require.Len(t, res.Warnings, 1)
	assert.Contains(t, res.Warnings[0], "header: false")
	assert.Contains(t, res.Warnings[0], "(1, 2, 3)")
	assert.False(t, res.Headerless, "a warning never changes the reading")

	h2 := newHarness(t, func(h *harness) { h.objects.body = []byte("1,2,3\n4,5,6\n") })
	res, err = registerWith(t, h2, Request{Header: new(true)})
	require.NoError(t, err)
	assert.Empty(t, res.Warnings)

	h3 := newHarness(t)
	res, err = registerWith(t, h3, Request{})
	require.NoError(t, err)
	assert.Empty(t, res.Warnings, "a header of names is not warned about")
}
