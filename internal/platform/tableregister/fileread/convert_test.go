package fileread

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

func gzipped(t *testing.T, s string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, err := w.Write([]byte(s))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// TestConvertObject: a CSV is written as a Parquet file at the key, with its
// rows and columns; a headerless one keeps its first line as a row.
func TestConvertObject(t *testing.T) {
	ctx := context.Background()
	store := &memObjects{body: []byte("id,name\n1,a\n2,b\n")}
	var read, total int64
	conv, err := ConvertObject(ctx, store, ConvertRequest{
		Bucket: "b", HeadKey: "d/x.csv", Key: "d/_tables/r/data.parquet", MaxBytes: 1 << 20,
		Progress: func(r, t int64) { read, total = r, t },
	})
	require.NoError(t, err)
	assert.EqualValues(t, 2, conv.Rows)
	assert.Equal(t, "id", conv.Columns[0].Name)
	assert.NotEmpty(t, store.puts["d/_tables/r/data.parquet"])
	assert.EqualValues(t, 16, total)
	assert.Equal(t, total, read, "the whole file was read")

	store = &memObjects{body: gzipped(t, "1,a\n2,b\n")}
	conv, err = ConvertObject(ctx, store, ConvertRequest{Bucket: "b", HeadKey: "d/x.csv.gz", Key: "k", MaxBytes: 1 << 20, Shape: Shape{Headerless: true}})
	require.NoError(t, err)
	assert.EqualValues(t, 2, conv.Rows)
	assert.Equal(t, "col1", conv.Columns[0].Name)

	typed, err := ParseColumnSpecs([]string{"id BIGINT", "ok BOOLEAN"})
	require.NoError(t, err)
	store = &memObjects{body: []byte("1,true\n2,\n")}
	conv, err = ConvertObject(ctx, store, ConvertRequest{Bucket: "b", HeadKey: "x.csv", Key: "k", MaxBytes: 1 << 20, Shape: Shape{Headerless: true, Given: typed}})
	require.NoError(t, err)
	assert.EqualValues(t, 2, conv.Rows)
}

// TestConvertObject_Refusals: the bound, a .gz name over bytes that are not
// gzip, a line the reader or a column's type refuses, and an empty file are
// each named; a failed upload leaves no file behind.
func TestConvertObject_Refusals(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		body  []byte
		key   string
		max   int64
		shape Shape
		want  string
	}{
		"over the bound":     {[]byte("id\n" + strings.Repeat("1\n", 100)), "x.csv", 40, Shape{}, "0 MB of CSV"},
		"not gzip":           {[]byte("id\n1\n"), "x.csv.gz", 1 << 20, Shape{}, "not gzip"},
		"a ragged line":      {[]byte("id,n\n1,a\n2\n"), "x.csv", 1 << 20, Shape{}, "line 3"},
		"a value not typed":  {[]byte("1\nx\n"), "x.csv", 1 << 20, Shape{Headerless: true, Given: []tablecsv.Column{{Name: "a", Type: "BOOLEAN"}}}, "line 2"},
		"an unreadable head": {[]byte("\"a\n"), "x.csv", 1 << 20, Shape{}, "line 1"},
		"names do not fit":   {[]byte("1,2\n"), "x.csv", 1 << 20, Shape{Given: []tablecsv.Column{{Name: "a", Type: "VARCHAR"}}}, "column names"},
		"a type unwritable":  {[]byte("1\n"), "x.csv", 1 << 20, Shape{Headerless: true, Given: []tablecsv.Column{{Name: "a", Type: "ARRAY("}}}, "the column"},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memObjects{body: tt.body}
			_, err := ConvertObject(ctx, store, ConvertRequest{Bucket: "b", HeadKey: tt.key, Key: "k", MaxBytes: tt.max, Shape: tt.shape})
			var refusal *RefusalError
			require.ErrorAs(t, err, &refusal)
			assert.Contains(t, err.Error(), tt.want)
			assert.Empty(t, store.puts)
		})
	}

	_, err := ConvertObject(ctx, &memObjects{body: nil}, ConvertRequest{Bucket: "b", HeadKey: "x.csv", Key: "k", MaxBytes: 1 << 20, Shape: Shape{}})
	require.ErrorIs(t, err, tablecsv.ErrEmptyHeader)

	store := &memObjects{body: []byte("id\n1\n"), putErr: errors.New("bucket gone")}
	_, err = ConvertObject(ctx, store, ConvertRequest{Bucket: "b", HeadKey: "x.csv", Key: "k", MaxBytes: 1 << 20, Shape: Shape{}})
	require.EqualError(t, err, "bucket gone")
	assert.Equal(t, []string{"k"}, store.deletes)

	_, err = ConvertObject(ctx, &memObjects{getErr: errors.New("reset")}, ConvertRequest{Bucket: "b", HeadKey: "x.csv", Key: "k", MaxBytes: 1 << 20, Shape: Shape{}})
	require.Error(t, err)
}

func TestKeyForAndConvertedLocations(t *testing.T) {
	assert.Equal(t, "a/v1/_tables/r1/data.parquet", KeyFor("a/v1/x.csv", "r1"))
	assert.Equal(t, "_tables/r1/data.parquet", KeyFor("x.csv", "r1"))
	assert.True(t, IsConvertedLocation("s3://b/d/_tables/reg_1/", "s3://b/d/"))
	assert.False(t, IsConvertedLocation("s3://b/d/", "s3://b/d/"))
	assert.False(t, IsConvertedLocation("s3://b/d/_tables/reg_1/x/", "s3://b/d/"))
	assert.False(t, IsConvertedLocation("s3://b/e/_tables/reg_1/", "s3://b/d/"))
}

func TestCSVValue(t *testing.T) {
	ts, _ := tabletype.Parse("TIMESTAMP")
	boolean, _ := tabletype.Parse("BOOLEAN")
	varchar, _ := tabletype.Parse("VARCHAR")
	bigint, _ := tabletype.Parse("BIGINT")

	v, err := csvValue(boolean, " TRUE ")
	require.NoError(t, err)
	assert.Equal(t, true, v)
	_, err = csvValue(boolean, "maybe")
	require.Error(t, err)

	for _, s := range []string{"2026-01-02 03:04:05", "2026-01-02T03:04:05", "2026-01-02T03:04:05Z", "2026-01-02"} {
		_, err := csvValue(ts, s)
		require.NoError(t, err, s)
	}
	_, err = csvValue(ts, "yesterday")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"yesterday"`, "a short value is named whole")

	// A refusal is stored, logged and audited, so a long field is cut, never
	// carried whole into it.
	long := strings.Repeat("x", 1<<20)
	for _, typ := range []tabletype.Type{ts, boolean} {
		_, err = csvValue(typ, long)
		require.Error(t, err)
		assert.Less(t, len(err.Error()), 200, "the refusal repeats a bounded excerpt of the field")
		assert.Contains(t, err.Error(), "...")
	}

	v, err = csvValue(varchar, "")
	require.NoError(t, err)
	assert.Equal(t, "", v)
	v, err = csvValue(bigint, " ")
	require.NoError(t, err)
	assert.Nil(t, v)
	_, err = csvValue(varchar, "\xff")
	require.Error(t, err)
}

// TestHead: the first record is read without the rest, decompressed as the
// name says; an empty file has no header and a first line the reader cannot
// read is refused.
func TestHead(t *testing.T) {
	ctx := context.Background()
	rec, err := Head(ctx, &memObjects{body: []byte("id,name\n1,a\n")}, "b", "x.csv")
	require.NoError(t, err)
	assert.Equal(t, []string{"id", "name"}, rec)
	rec, err = Head(ctx, &memObjects{body: gzipped(t, "a,b\n")}, "b", "x.csv.gz")
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, rec)

	_, err = Head(ctx, &memObjects{body: []byte("\n")}, "b", "x.csv")
	require.ErrorIs(t, err, tablecsv.ErrEmptyHeader)
	_, err = Head(ctx, &memObjects{body: []byte("\"a\n")}, "b", "x.csv")
	isRefusal(t, err)
	_, err = Head(ctx, &memObjects{body: []byte("a,b\n")}, "b", "x.csv.gz")
	isRefusal(t, err)
}
