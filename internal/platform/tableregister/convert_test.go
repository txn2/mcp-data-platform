package tableregister

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/parquet-go/parquet-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/tableparquet"
)

// Converting a CSV to Parquet as it registers (#3147).

// writableObjects is the object store with the writes a conversion makes: the
// files it uploads, by key, and the keys it removes.
type writableObjects struct {
	*fakeObjects
	mu      sync.Mutex
	puts    map[string][]byte
	deletes []string
	putErr  error
	delErr  error
}

func (w *writableObjects) PutObjectStream(_ context.Context, _, key string, body io.Reader, _ string) (int64, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return 0, fmt.Errorf("reading the body: %w", err)
	}
	if w.putErr != nil {
		return 0, w.putErr
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.puts[key] = b
	return int64(len(b)), nil
}

func (w *writableObjects) DeleteObject(_ context.Context, _, key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.deletes = append(w.deletes, key)
	if w.delErr != nil {
		return w.delErr
	}
	delete(w.puts, key)
	return nil
}

// convertHarness is the harness over a writable store, reading whole no file
// over maxBytes.
func convertHarness(t *testing.T, body []byte, maxBytes int64) (*harness, *writableObjects) {
	t.Helper()
	h := newHarness(t, func(h *harness) { h.objects.body = body })
	w := &writableObjects{fakeObjects: h.objects, puts: map[string][]byte{}}
	n := 0
	h.reg = New(Deps{
		Store: h.store, Trino: h.trino, Audit: h.audit,
		Objects:  map[string]ObjectReader{KindAsset: w, KindResource: w},
		Revisers: map[string]Reviser{KindAsset: h.reviser, KindResource: h.reviser},
		MaxBytes: maxBytes,
		NewID: func() (string, error) {
			n++
			return "reg_" + strconv.Itoa(n), nil
		},
	})
	return h, w
}

// parquetRows reads a converted file's rows as strings.
func parquetRows(t *testing.T, b []byte) [][]string {
	t.Helper()
	f, err := parquet.OpenFile(bytes.NewReader(b), int64(len(b)))
	require.NoError(t, err)
	var out [][]string
	for _, rg := range f.RowGroups() {
		rows := rg.Rows()
		buf := make([]parquet.Row, 16)
		for {
			n, err := rows.ReadRows(buf)
			for _, r := range buf[:n] {
				vals := make([]string, 0, len(r))
				for _, v := range r {
					if v.IsNull() {
						vals = append(vals, "<null>")
					} else {
						vals = append(vals, v.String())
					}
				}
				out = append(out, vals)
			}
			if errors.Is(err, io.EOF) {
				break
			}
			require.NoError(t, err)
		}
		require.NoError(t, rows.Close())
	}
	return out
}

const bigCSV = "store_id,vendor_code,rebate_pct\n101,ACME-NW,4.5\n102,ACME-SE,3.0\n103,ACME-SW,\n"

// TestRegister_ACSVOverTheBoundIsConverted is the criterion: a CSV larger than
// a registration reads whole is streamed into a Parquet file beside it, in a
// directory of the registration's own, and the table reads that file with
// every data line as a row.
func TestRegister_ACSVOverTheBoundIsConverted(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 16)
	res, err := registerWith(t, h, Request{})
	require.NoError(t, err)

	reg := res.Registration
	assert.Equal(t, FormatParquet, reg.Format)
	assert.Equal(t, "artifacts/u1/asset_1/_tables/reg_1/data.parquet", reg.ConvertedKey)
	assert.Equal(t, "s3://portal-assets/artifacts/u1/asset_1/_tables/reg_1/", reg.Location)
	assert.EqualValues(t, 3, res.Rows)
	assert.Equal(t, []Column{{Name: "store_id", Type: "VARCHAR"}, {Name: "vendor_code", Type: "VARCHAR"}, {Name: "rebate_pct", Type: "VARCHAR"}}, reg.Columns)
	assert.False(t, reg.IsStale("portal-assets", testSource().HeadKey), "a converted table is current with its file")

	ddl := h.trino.statements[len(h.trino.statements)-1]
	assert.Contains(t, ddl, "format = 'PARQUET'")
	assert.Contains(t, ddl, "_tables/reg_1/")

	file := w.puts[reg.ConvertedKey]
	require.NotEmpty(t, file)
	cols, _, err := tableparquet.Columns(bytes.NewReader(file), int64(len(file)))
	require.NoError(t, err)
	assert.Len(t, cols, 3)
	assert.Equal(t, [][]string{
		{"101", "ACME-NW", "4.5"}, {"102", "ACME-SE", "3.0"}, {"103", "ACME-SW", ""},
	}, parquetRows(t, file), "an empty VARCHAR stays empty, as the CSV reader reads it")

	stored, err := h.store.Get(context.Background(), reg.ID)
	require.NoError(t, err)
	assert.Equal(t, reg.ConvertedKey, stored.ConvertedKey)
}

// TestRegister_AGzippedCSVIsConvertedWhateverItsSize: the same rows from the
// .csv.gz, under the bound.
func TestRegister_AGzippedCSVIsConvertedWhateverItsSize(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte(bigCSV))
	require.NoError(t, gz.Close())
	h, w := convertHarness(t, buf.Bytes(), 0)
	src := testSource()
	src.HeadKey, src.ContentType = "artifacts/u1/asset_1/orders.csv.gz", "application/gzip"
	res, err := h.reg.Register(context.Background(), testCaller(), src, Request{Connection: "scratch"})
	require.NoError(t, err)
	assert.Equal(t, StateConverting, res.State, "the answer comes before the conversion")
	settle(t, h, res)
	assert.EqualValues(t, 3, res.Rows)
	assert.Len(t, parquetRows(t, w.puts[res.ConvertedKey]), 3)

	// A .gz whose bytes are not gzip is refused.
	h2, _ := convertHarness(t, []byte(bigCSV), 0)
	_, err = h2.reg.Register(context.Background(), testCaller(), src, Request{Connection: "scratch"})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "not gzip")
}

// TestRegister_TypedColumnsAreConverted: a typed column is one only Parquet
// holds, so the file is converted whatever its size, empty typed fields are
// null, and a value its type cannot hold is refused by its line.
func TestRegister_TypedColumnsAreConverted(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 0)
	res, err := registerWith(t, h, Request{Columns: []string{"store_id BIGINT", "vendor_code", "rebate_pct DOUBLE"}})
	require.NoError(t, err)
	assert.Equal(t, []Column{{Name: "store_id", Type: "BIGINT"}, {Name: "vendor_code", Type: "VARCHAR"}, {Name: "rebate_pct", Type: "DOUBLE"}}, res.Columns)
	rows := parquetRows(t, w.puts[res.ConvertedKey])
	require.Len(t, rows, 3)
	assert.Equal(t, "<null>", rows[2][2])
	assert.Contains(t, h.trino.statements[len(h.trino.statements)-1], `"store_id" BIGINT`)

	h2, w2 := convertHarness(t, []byte("id,flag,at\n1,true,2026-01-02 03:04:05\nx,false,\n"), 0)
	res, err = registerWith(t, h2, Request{Columns: []string{"id BIGINT", "flag BOOLEAN", "at TIMESTAMP"}})
	require.NoError(t, err)
	assert.Equal(t, StateFailed, res.State)
	assert.Contains(t, res.Error, "line 3", "the line a type refused is named on the record")
	assert.Empty(t, w2.puts, "a failed conversion leaves no file")
	assert.False(t, res.Created(), "no table was made")
}

// TestRegister_HeaderlessConversion: header false writes the first line as a
// row of the converted file too.
func TestRegister_HeaderlessConversion(t *testing.T) {
	h, w := convertHarness(t, []byte(headerlessBody), 4)
	res, err := registerWith(t, h, Request{Header: new(false)})
	require.NoError(t, err)
	assert.EqualValues(t, 2, res.Rows)
	assert.Equal(t, "col1", res.Columns[0].Name)
	assert.Len(t, parquetRows(t, w.puts[res.ConvertedKey]), 2)

	h2, _ := convertHarness(t, []byte("1,2\n3,4\n"), 4)
	res, err = registerWith(t, h2, Request{})
	require.NoError(t, err)
	require.Len(t, res.Warnings, 1, "a converted file warns as one read in place does")
}

// TestRegister_ConversionBounds: the CSV a conversion reads is bounded,
// decompressed; a line the reader cannot read is named; a deployment whose
// store cannot write converts nothing.
func TestRegister_ConversionBounds(t *testing.T) {
	// A plain CSV past the bound is refused at once: its size is known.
	h0, _ := convertHarness(t, []byte(bigCSV), 4)
	h0.reg.deps.MaxConvertBytes = func(context.Context) int64 { return 40 }
	_, err := h0.reg.Register(context.Background(), testCaller(), testSource(), Request{Connection: "scratch"})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "split it")
	assert.Empty(t, h0.store.rows, "nothing is recorded")

	// A gzipped one is known to be past it only once it has been read that far.
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte(bigCSV))
	require.NoError(t, gz.Close())
	h, w := convertHarness(t, buf.Bytes(), 4)
	h.reg.deps.MaxConvertBytes = func(context.Context) int64 { return 40 }
	src := testSource()
	src.HeadKey = "artifacts/u1/asset_1/orders.csv.gz"
	res, err := h.reg.Register(context.Background(), testCaller(), src, Request{Connection: "scratch"})
	require.NoError(t, err)
	settle(t, h, res)
	assert.Equal(t, StateFailed, res.State)
	assert.Contains(t, res.Error, "a conversion reads")
	assert.Contains(t, res.Error, "Admin > Settings > Resources")
	assert.Empty(t, w.puts)
	assert.Contains(t, w.deletes, "artifacts/u1/asset_1/_tables/reg_1/data.parquet")

	h2, _ := convertHarness(t, []byte("a,b\n1,2\n3\n"), 4)
	res, err = registerWith(t, h2, Request{})
	require.NoError(t, err)
	assert.Contains(t, res.Error, "line 3")

	// A first line the conversion would refuse is refused before it runs.
	h2b, _ := convertHarness(t, []byte("a,b\n1,2\n"), 4)
	_, err = registerWith(t, h2b, Request{Header: new(false), Columns: []string{"a"}})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "column names")

	h3 := newHarness(t, func(h *harness) { h.objects.body = []byte(bigCSV) })
	h3.reg.deps.MaxBytes = 4
	_, err = registerWith(t, h3, Request{})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "cannot convert")

	h4, w4 := convertHarness(t, []byte(bigCSV), 4)
	w4.putErr = errors.New("bucket gone")
	res, err = registerWith(t, h4, Request{})
	require.NoError(t, err)
	assert.Equal(t, StateFailed, res.State)
	assert.Contains(t, res.Error, "converting the file", "the platform's own failure is named as its own")

	h5, _ := convertHarness(t, []byte("\n"), 4)
	_, err = registerWith(t, h5, Request{})
	require.ErrorIs(t, err, ErrEmptyHeader)
}

// TestRegister_TheConvertedFileGoesWithItsTable: a CREATE that fails removes
// the file it would have read, a replacement removes its predecessor's, and
// an unregister removes the table's.
func TestRegister_TheConvertedFileGoesWithItsTable(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	h.trino.errFor = func(sql string) error {
		if strings.HasPrefix(sql, "CREATE TABLE") {
			return errors.New("coordinator refused")
		}
		return nil
	}
	failed, err := registerWith(t, h, Request{})
	require.NoError(t, err)
	assert.Equal(t, StateFailed, failed.State)
	assert.Contains(t, failed.Error, "coordinator refused")
	assert.Empty(t, w.puts, "the file no table reads is removed")

	h2, w2 := convertHarness(t, []byte(bigCSV), 4)
	first, err := registerWith(t, h2, Request{})
	require.NoError(t, err)
	second, err := registerWith(t, h2, Request{})
	require.NoError(t, err)
	assert.NotEqual(t, first.ConvertedKey, second.ConvertedKey)
	assert.NotContains(t, w2.puts, first.ConvertedKey, "the replaced table's file is removed")
	assert.Contains(t, w2.puts, second.ConvertedKey)

	require.NoError(t, h2.reg.Unregister(context.Background(), testCaller(), second.ID, "mcp"))
	assert.Empty(t, w2.puts)

	h3, w3 := convertHarness(t, []byte(bigCSV), 4)
	_, err = registerWith(t, h3, Request{})
	require.NoError(t, err)
	h3.reg.UnregisterAllForSource(context.Background(), KindAsset, testSource().ID)
	assert.Empty(t, w3.puts)
}

// TestFollow_AConvertedTableIsConvertedAgain: a new version of the file is
// converted into its own directory for each following registration, the old
// file is removed, and a later version under the bound is read in place.
func TestFollow_AConvertedTableIsConvertedAgain(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	res, err := registerWith(t, h, Request{Follow: true})
	require.NoError(t, err)
	old := res.ConvertedKey

	src := h.moveHead(bigCSV + "104,ACME-N,1.0\n")
	out := h.reg.FollowSource(context.Background(), src, 2)
	require.Len(t, out, 1)
	assert.True(t, out[0].Converting, "%+v", out[0])
	assert.Contains(t, out[0].Sentence(), "reads the version before until the conversion is done")
	h.reg.jobs.Wait()
	stored, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.State)
	assert.EqualValues(t, 4, stored.Rows)
	assert.Equal(t, "artifacts/u1/asset_1/v2/_tables/reg_1/data.parquet", stored.ConvertedKey)
	assert.Equal(t, "s3://portal-assets/artifacts/u1/asset_1/v2/_tables/reg_1/", stored.Location)
	assert.Len(t, parquetRows(t, w.puts[stored.ConvertedKey]), 4)
	assert.NotContains(t, w.puts, old)

	// The same version again moves nothing.
	out = h.reg.FollowSource(context.Background(), src, 2)
	require.Len(t, out, 1)
	assert.True(t, out[0].Followed)

	// A version under the bound is read in place, and the copy goes.
	h.reg.deps.MaxBytes = 1 << 20
	src3 := src
	src3.HeadKey = "artifacts/u1/asset_1/v3/content.csv"
	h.objects.entries = append(h.objects.entries, ObjectEntry{Key: src3.HeadKey})
	out = h.reg.FollowSource(context.Background(), src3, 3)
	require.Len(t, out, 1)
	assert.True(t, out[0].Followed, "%+v", out[0])
	stored, err = h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.ConvertedKey)
	assert.Equal(t, FormatCSV, stored.Format)
	assert.Empty(t, w.puts)
}

// TestFollow_KeepsHowTheFileIsRead: a headerless registration with names
// follows with those names; one whose new version has another field count
// stays behind with the reason.
func TestFollow_KeepsHowTheFileIsRead(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.objects.body = []byte(headerlessBody) })
	res, err := registerWith(t, h, Request{Follow: true, Header: new(false), Columns: []string{"a", "b", "c"}})
	require.NoError(t, err)

	src := h.moveHead("201,X,1\n")
	out := h.reg.FollowSource(context.Background(), src, 2)
	require.Len(t, out, 1)
	assert.True(t, out[0].Followed, "%+v", out[0])
	assert.False(t, out[0].ColumnsChanged)
	assert.NotContains(t, h.trino.statements[len(h.trino.statements)-1], "skip_header_line_count")

	src = h.moveHead("201,X\n")
	src.HeadKey = "artifacts/u1/asset_1/v3/content.csv"
	h.objects.entries = append(h.objects.entries, ObjectEntry{Key: src.HeadKey})
	out = h.reg.FollowSource(context.Background(), src, 3)
	require.Len(t, out, 1)
	assert.False(t, out[0].Followed)
	stored, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.Contains(t, stored.FollowError, "3 column names were given")

	// A header-read registration over a version with an empty first line is
	// failed by that, and only that.
	h2 := newHarness(t)
	_ = registerFollowing(t, h2, true)
	src = h2.moveHead(",\n1,2\n")
	out = h2.reg.FollowSource(context.Background(), src, 2)
	require.Len(t, out, 1)
	assert.False(t, out[0].Followed)
}

// TestFollow_AFailedMoveRemovesTheNewCopy: a CREATE that fails after a new
// version was converted leaves the table on its old copy, and the new copy,
// which nothing reads, is removed.
func TestFollow_AFailedMoveRemovesTheNewCopy(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	res, err := registerWith(t, h, Request{Follow: true})
	require.NoError(t, err)
	old := res.ConvertedKey

	src := h.moveHead(bigCSV + "104,ACME-N,1.0\n")
	h.trino.errFor = func(sql string) error {
		if strings.HasPrefix(sql, "CREATE TABLE") && strings.Contains(sql, "/v2/") {
			return errors.New("coordinator refused")
		}
		return nil
	}
	out := h.reg.FollowSource(context.Background(), src, 2)
	require.Len(t, out, 1)
	assert.False(t, out[0].Followed)
	h.reg.jobs.Wait()
	assert.Contains(t, w.puts, old, "the table still reads its copy")
	assert.NotContains(t, w.puts, "artifacts/u1/asset_1/v2/_tables/reg_1/data.parquet")
	stored, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.Equal(t, old, stored.ConvertedKey)
	assert.Equal(t, StateFailed, stored.State)
	assert.Contains(t, stored.FollowError, "coordinator refused")
}

// TestRemoveConverted: nothing to remove, a store that cannot remove, and a
// removal that fails are each left alone; the failure is logged.
func TestRemoveConverted(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	w.delErr = errors.New("denied")
	h.reg.removeConverted(context.Background(), KindAsset, "s3://b/d/", "")
	h.reg.removeConverted(context.Background(), "unknown", "s3://b/d/", "k")
	h.reg.removeConverted(context.Background(), KindAsset, "s3://b/d/", "k")
	assert.Equal(t, []string{"k"}, w.deletes)
}
