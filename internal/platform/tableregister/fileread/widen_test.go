package fileread

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/parquet-go/parquet-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

// A Parquet file storing unsigned integers is copied with them widened (#3173).

type unsignedRow struct {
	ID    int64  `parquet:"id"`
	Count uint32 `parquet:"count"`
}

func unsignedFile(t *testing.T, rows ...unsignedRow) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := parquet.NewGenericWriter[unsignedRow](&buf)
	_, err := w.Write(rows)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// TestConvertObject_AParquetFileWithUnsignedColumns: the columns say what the
// file stores, the copy holds the values, and the progress reaches the whole.
func TestConvertObject_AParquetFileWithUnsignedColumns(t *testing.T) {
	ctx := context.Background()
	file := unsignedFile(t, unsignedRow{1, math.MaxUint32}, unsignedRow{2, 7})
	want := []tablecsv.Column{{Name: "id", Type: "BIGINT"}, {Name: "count", Type: "BIGINT", StoredAs: "UINT32"}}

	cols, _, err := ParquetColumns(ctx, &memObjects{body: file}, "b", "k")
	require.NoError(t, err)
	assert.Equal(t, want, cols)
	assert.True(t, Unsigned(cols))

	store := &memObjects{body: file}
	var read, total int64
	conv, err := ConvertObject(ctx, store, ConvertRequest{
		Bucket: "b", HeadKey: "d/x.parquet", Key: "k", Format: FormatParquet, MaxBytes: 1 << 20,
		Progress: func(r, t int64) { read, total = r, t },
	})
	require.NoError(t, err)
	assert.Equal(t, want, conv.Columns)
	assert.EqualValues(t, 2, conv.Rows)
	assert.EqualValues(t, len(file), total)
	assert.Equal(t, total, read, "the whole file was read")

	again, _, err := ParquetColumns(ctx, &memObjects{body: store.puts["k"]}, "b", "k")
	require.NoError(t, err)
	assert.False(t, Unsigned(again))
}

// TestConvertObject_AParquetFileThatCannotBeCopied: a file over the bound, one
// that is not Parquet, a read or an upload that failed: each is the file's
// fault or the platform's, and none leaves a copy behind.
func TestConvertObject_AParquetFileThatCannotBeCopied(t *testing.T) {
	ctx := context.Background()
	file := unsignedFile(t, unsignedRow{1, 2}, unsignedRow{2, 7})
	repeated := make([]unsignedRow, 50_000)
	packed := bytes.Buffer{}
	w := parquet.NewGenericWriter[unsignedRow](&packed, parquet.Compression(&parquet.Zstd))
	_, err := w.Write(repeated)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	require.Less(t, packed.Len(), 64<<10)

	convert := func(store *memObjects, limit int64) error {
		_, err := ConvertObject(ctx, store, ConvertRequest{Bucket: "b", HeadKey: "x.parquet", Key: "k", Format: FormatParquet, MaxBytes: limit})
		assert.Empty(t, store.puts)
		return err
	}
	for name, tt := range map[string]struct {
		body  []byte
		limit int64
		want  string
	}{
		"a file over the bound":      {file, 10, "Admin > Settings > Resources"},
		"columns over it, unpacked":  {packed.Bytes(), 64 << 10, "Admin > Settings > Resources"},
		"bytes that are not Parquet": {[]byte("id,count\n1,2\n"), 1 << 20, "named or typed as Parquet"},
	} {
		err := convert(&memObjects{body: tt.body}, tt.limit)
		var refusal *RefusalError
		require.ErrorAs(t, err, &refusal, name)
		assert.Contains(t, err.Error(), tt.want, name)
	}

	require.EqualError(t, convert(&memObjects{getErr: errors.New("reset")}, 1<<20), "reset")
	require.ErrorContains(t, convert(&memObjects{body: file, noSize: true}, 1<<20), "how large")
	store := &memObjects{body: file, putErr: errors.New("bucket gone")}
	require.EqualError(t, convert(store, 1<<20), "bucket gone")
	assert.Equal(t, []string{"k"}, store.deletes)
}

// TestParquetError_IsBounded: a refusal names a column, and a file names one at
// any length: what is repeated is cut.
func TestParquetError_IsBounded(t *testing.T) {
	err := parquetError(&rangeReader{}, errors.New(strings.Repeat("x", 1<<20)+"\n"))
	assert.Less(t, len(err.Error()), parquetExcerpt+10)
	assert.EqualError(t, parquetError(&rangeReader{err: errors.New("reset")}, errors.New("other")), "reset")
}

// TestSink_KeepsWhyAWriteFailed tells an upload that stopped from a refusal.
func TestSink_KeepsWhyAWriteFailed(t *testing.T) {
	s := &sink{w: stopped{}}
	_, err := s.Write([]byte("x"))
	assert.EqualError(t, err, "stopped")
	assert.EqualError(t, s.err, "stopped")
}

type stopped struct{}

func (stopped) Write([]byte) (int, error) { return 0, errors.New("stopped") }
