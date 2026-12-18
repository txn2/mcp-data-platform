package fileread

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/tableparquet"
	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

// memObjects is one object in a store: its whole and ranged reads, and the
// Parquet file a conversion writes.
type memObjects struct {
	body    []byte
	getErr  error
	noSize  bool
	puts    map[string][]byte
	putErr  error
	deletes []string
	delErr  error
}

func (m *memObjects) GetObject(_ context.Context, _, _ string) (body []byte, contentType string, err error) {
	if m.getErr != nil {
		return nil, "", m.getErr
	}
	return m.body, "", nil
}

func (m *memObjects) GetObjectRange(_ context.Context, _, _ string, off, n int64) (part []byte, size int64, err error) {
	if m.getErr != nil {
		return nil, 0, m.getErr
	}
	size = int64(len(m.body))
	if m.noSize {
		size = -1
	}
	if off >= int64(len(m.body)) {
		return nil, size, nil
	}
	return m.body[off:min(off+n, int64(len(m.body)))], size, nil
}

func (m *memObjects) PutObjectStream(_ context.Context, _, key string, body io.Reader, _ string) (int64, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return 0, fmt.Errorf("reading the body: %w", err)
	}
	if m.putErr != nil {
		return 0, m.putErr
	}
	if m.puts == nil {
		m.puts = map[string][]byte{}
	}
	m.puts[key] = b
	return int64(len(b)), nil
}

func (m *memObjects) DeleteObject(_ context.Context, _, key string) error {
	m.deletes = append(m.deletes, key)
	delete(m.puts, key)
	return m.delErr
}

// TestFormatOf covers the fallback: the stored content type decides, and a
// generic or absent one falls back to the key's extension, which is what a
// record written before detection carries (#1820 added JSON lines).
func TestFormatOf(t *testing.T) {
	tests := []struct {
		declared, key, want string
	}{
		{"text/csv", "x.bin", FormatCSV},
		{"text/csv; charset=utf-8", "x.bin", FormatCSV},
		{"application/csv", "x.bin", FormatCSV},
		{"text/html", "x.csv", ""},
		{"application/octet-stream", "x.csv", FormatCSV},
		{"text/plain", "x.CSV", FormatCSV},
		{"", "x.csv", FormatCSV},
		{"", "x.txt", ""},
		{"application/x-ndjson", "x.bin", FormatJSONLines},
		{"application/jsonl", "x.bin", FormatJSONLines},
		{"application/json", "x.json", ""},
		{"application/json", "x.jsonl", FormatJSONLines},
		{"application/json; charset=utf-8", "rows.NDJSON", FormatJSONLines},
		{"text/html", "x.jsonl", ""},
		{"text/plain", "x.jsonl", FormatJSONLines},
		{"", "x.NDJSON", FormatJSONLines},
		{"application/octet-stream", "rows.jsonl", FormatJSONLines},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, FormatOf(tt.declared, tt.key), "%q %q", tt.declared, tt.key)
	}
}

func TestFormatOf_Parquet(t *testing.T) {
	assert.Equal(t, FormatParquet, FormatOf(tableparquet.ContentType, "k/x.bin"))
	assert.Equal(t, FormatParquet, FormatOf("application/x-parquet", "k/x"))
	assert.Equal(t, FormatParquet, FormatOf("", "k/x.PARQUET"))
	assert.Equal(t, FormatParquet, FormatOf("application/octet-stream", "k/x.parquet"))
	assert.Equal(t, FormatParquet, FormatOf("text/plain", "k/x.parquet"),
		"a file named .parquet whose bytes are text is taken as Parquet and refused by its magic")
}

// TestRangeReader_ReadsAtAnOffset pins the ReaderAt the footer is read
// through: a short read at the end is io.EOF, and the first store failure is
// kept so a refusal and a failed read are told apart.
func TestRangeReader_ReadsAtAnOffset(t *testing.T) {
	objects := &memObjects{body: []byte("0123456789")}
	r := &rangeReader{ctx: context.Background(), objects: objects, bucket: "b", key: "k"}

	buf := make([]byte, 4)
	n, err := r.ReadAt(buf, 2)
	require.NoError(t, err)
	assert.Equal(t, "2345", string(buf[:n]))

	n, err = r.ReadAt(buf, 8)
	assert.Equal(t, 2, n)
	assert.ErrorIs(t, err, io.EOF)

	n, err = r.ReadAt(nil, 0)
	assert.Zero(t, n)
	assert.NoError(t, err)

	objects.getErr = errors.New("connection reset")
	_, err = r.ReadAt(buf, 0)
	require.Error(t, err)
	_, _ = r.ReadAt(buf, 0)
	assert.EqualError(t, r.err, "connection reset", "the first failure is the one kept")
}

// TestParquetColumns: a footer's columns are read by range; a file that is not
// Parquet is a refusal, a read the store failed is a ReadError, and a store
// that cannot answer the size probe is read whole.
func TestParquetColumns(t *testing.T) {
	ctx := context.Background()
	varchar, _ := tabletype.Parse("VARCHAR")
	bigint, _ := tabletype.Parse("BIGINT")
	file, err := tableparquet.Write([]tabletype.Column{{Name: "id", Type: bigint}, {Name: "name", Type: varchar}},
		[][]any{{int64(1), "a"}})
	require.NoError(t, err)

	cols, size, err := ParquetColumns(ctx, &memObjects{body: file}, "b", "k")
	require.NoError(t, err)
	assert.Equal(t, "id", cols[0].Name)
	assert.Equal(t, "BIGINT", cols[0].Type)
	assert.False(t, Unsigned(cols), "a file storing no unsigned integer is read as it is")
	assert.EqualValues(t, len(file), size)

	cols, size, err = ParquetColumns(ctx, &memObjects{body: file, noSize: true}, "b", "k")
	require.NoError(t, err)
	assert.Len(t, cols, 2)
	assert.EqualValues(t, len(file), size)

	_, _, err = ParquetColumns(ctx, &memObjects{body: []byte("id,name\n")}, "b", "k")
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, err.Error(), "named or typed as Parquet")

	_, _, err = ParquetColumns(ctx, &memObjects{getErr: errors.New("reset")}, "b", "k")
	var read *ReadError
	require.ErrorAs(t, err, &read)
	assert.EqualError(t, err, "reset", "a read error says what the store said")
	assert.EqualError(t, errors.Unwrap(err), "reset")
}

func TestSizeAndJSONLinesColumns(t *testing.T) {
	size, err := Size(context.Background(), &memObjects{body: []byte("0123456789")}, "b", "k")
	require.NoError(t, err)
	assert.EqualValues(t, 10, size)

	cols, err := JSONLinesColumns([]byte(`{"id":1,"name":"a"}` + "\n"))
	require.NoError(t, err)
	assert.Len(t, cols, 2)
	_, err = JSONLinesColumns([]byte("not json\n"))
	var refusal *RefusalError
	assert.ErrorAs(t, err, &refusal)
}

func TestBodyColumns(t *testing.T) {
	cols, warning, err := BodyColumns(FormatCSV, []byte("1,2\n3,4\n"), Shape{})
	require.NoError(t, err)
	assert.Len(t, cols, 2)
	assert.Contains(t, warning, "looks like data")

	cols, warning, err = BodyColumns(FormatJSONLines, []byte(`{"a":1}`+"\n"), Shape{})
	require.NoError(t, err)
	assert.Len(t, cols, 1)
	assert.Empty(t, warning)

	_, _, err = BodyColumns(FormatCSV, nil, Shape{})
	assert.Error(t, err)
}

// TestRemove: a converted file is deleted from the bucket its location names;
// a delete that fails is left, and logged.
func TestRemove(t *testing.T) {
	store := &memObjects{}
	Remove(context.Background(), store, "s3://b/d/_tables/r/", "d/_tables/r/data.parquet")
	assert.Equal(t, []string{"d/_tables/r/data.parquet"}, store.deletes)
	store.delErr = errors.New("denied")
	Remove(context.Background(), store, "s3://b/d/", "k")
	assert.Len(t, store.deletes, 2)
}
