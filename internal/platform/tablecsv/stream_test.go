package tablecsv

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rangeStore serves one object by range, counting the reads and the most bytes
// one read asked for, the way the S3 adapter's ranged read answers.
type rangeStore struct {
	body    []byte
	reads   int
	largest int64
	err     error
	empty   bool
}

func (s *rangeStore) GetObjectRange(_ context.Context, _, _ string, offset, length int64) (part []byte, size int64, err error) {
	s.reads++
	s.largest = max(s.largest, length)
	if s.err != nil {
		return nil, 0, s.err
	}
	if s.empty && offset > 0 {
		return nil, int64(len(s.body)), nil
	}
	end := min(offset+length, int64(len(s.body)))
	return s.body[offset:end], int64(len(s.body)), nil
}

func gzipped(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, err := w.Write(b)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// TestOpenStream_ReadsAFileLargerThanABlockInBlocks: a file several blocks
// long reads back whole, and no read asks for more than a block, which is the
// memory bound the conversion and the COPY rely on.
func TestOpenStream_ReadsAFileLargerThanABlockInBlocks(t *testing.T) {
	body := bytes.Repeat([]byte("a,b,c\n"), (streamBlock*2+100)/6)
	store := &rangeStore{body: body}
	s, err := OpenStream(context.Background(), store, "b", "k.csv", StreamOptions{})
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	assert.False(t, s.Gzipped)
	assert.EqualValues(t, len(body), s.Size)
	assert.Less(t, s.Consumed(), int64(streamBlock), "opening reads past no more than the probe")
	got, err := io.ReadAll(s)
	require.NoError(t, err)
	assert.Equal(t, body, got)
	assert.Equal(t, s.Size, s.Consumed(), "a read to the end has read past every byte")
	assert.LessOrEqual(t, store.largest, int64(streamBlock))
	assert.Equal(t, 4, store.reads, "the probe and three blocks")
}

// TestOpenStream_Gzip: a gzipped file is decompressed whatever it is named,
// from its magic, and forcing either reading is obeyed.
func TestOpenStream_Gzip(t *testing.T) {
	plain := []byte("id,name\n1,a\n2,b\n")
	packed := gzipped(t, plain)
	yes, no := true, false

	s, err := OpenStream(context.Background(), &rangeStore{body: packed}, "b", "k.bin", StreamOptions{})
	require.NoError(t, err)
	assert.True(t, s.Gzipped)
	got, err := io.ReadAll(s)
	require.NoError(t, err)
	assert.Equal(t, plain, got)
	require.NoError(t, s.Close())

	s, err = OpenStream(context.Background(), &rangeStore{body: packed}, "b", "k.csv.gz", StreamOptions{Gzip: &no})
	require.NoError(t, err)
	got, err = io.ReadAll(s)
	require.NoError(t, err)
	assert.Equal(t, packed, got, "false reads the bytes as stored")

	_, err = OpenStream(context.Background(), &rangeStore{body: plain}, "b", "k.csv.gz", StreamOptions{Gzip: &yes})
	require.ErrorIs(t, err, ErrNotGzip)

	// The magic with a broken header behind it is not gzip either.
	_, err = OpenStream(context.Background(), &rangeStore{body: []byte{0x1f, 0x8b, 0}}, "b", "k", StreamOptions{})
	require.ErrorIs(t, err, ErrNotGzip)
}

// TestStream_MaxBytes bounds the decompressed bytes: a file of exactly the
// bound reads to its end, one byte more is refused, and a small gzip that
// expands past the bound is refused while it is read.
func TestStream_MaxBytes(t *testing.T) {
	body := []byte("0123456789")
	s, err := OpenStream(context.Background(), &rangeStore{body: body}, "b", "k", StreamOptions{MaxBytes: 10})
	require.NoError(t, err)
	got, err := io.ReadAll(s)
	require.NoError(t, err)
	assert.Equal(t, body, got)

	s, err = OpenStream(context.Background(), &rangeStore{body: body}, "b", "k", StreamOptions{MaxBytes: 9})
	require.NoError(t, err)
	_, err = io.ReadAll(s)
	var tooLarge *TooLargeError
	require.ErrorAs(t, err, &tooLarge)
	assert.EqualValues(t, 9, tooLarge.Limit)
	assert.Contains(t, tooLarge.Error(), "9 bytes")

	bomb := gzipped(t, bytes.Repeat([]byte{'0'}, 1<<20))
	s, err = OpenStream(context.Background(), &rangeStore{body: bomb}, "b", "k.gz", StreamOptions{MaxBytes: 1 << 10})
	require.NoError(t, err)
	_, err = io.ReadAll(s)
	require.ErrorAs(t, err, &tooLarge)
}

// TestOpenStream_ReadFailures: a store that fails is named, and one that
// answers a range with nothing ends the read instead of spinning.
func TestOpenStream_ReadFailures(t *testing.T) {
	boom := errors.New("unreachable")
	_, err := OpenStream(context.Background(), &rangeStore{err: boom}, "b", "k", StreamOptions{})
	require.ErrorIs(t, err, boom)

	store := &rangeStore{body: bytes.Repeat([]byte("a"), streamBlock+10)}
	s, err := OpenStream(context.Background(), store, "b", "k", StreamOptions{})
	require.NoError(t, err)
	store.err = boom
	_, err = io.ReadAll(s)
	require.ErrorIs(t, err, boom)
	assert.Contains(t, err.Error(), "bytes 4194304-4194313")

	empty := &blockReader{ctx: context.Background(), store: &rangeStore{body: []byte("abcdef"), empty: true}, size: 6, next: 1}
	_, err = io.ReadAll(empty)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)

	n, err := (&blockReader{size: 0}).Read(nil)
	assert.Zero(t, n)
	require.ErrorIs(t, err, io.EOF)
}

// TestOpenStream_DropsTheByteOrderMark: a spreadsheet's BOM is not part of
// the first value, gzipped or not, and a file shorter than one reads whole.
func TestOpenStream_DropsTheByteOrderMark(t *testing.T) {
	for _, body := range [][]byte{[]byte(bomUTF8 + "id\n1\n"), gzipped(t, []byte(bomUTF8+"id\n1\n"))} {
		s, err := OpenStream(context.Background(), &rangeStore{body: body}, "b", "k", StreamOptions{})
		require.NoError(t, err)
		got, err := io.ReadAll(s)
		require.NoError(t, err)
		assert.Equal(t, "id\n1\n", string(got))
	}
	s, err := OpenStream(context.Background(), &rangeStore{body: []byte("a")}, "b", "k", StreamOptions{})
	require.NoError(t, err)
	got, err := io.ReadAll(s)
	require.NoError(t, err)
	assert.Equal(t, "a", string(got))
}

func TestIsGzipName(t *testing.T) {
	assert.True(t, IsGzipName("orders.csv.gz"))
	assert.True(t, IsGzipName("ORDERS.CSV.GZ"))
	assert.False(t, IsGzipName("orders.csv"))
}

// TestBlocks_ReadsTheObjectAsHeld: the byte-order mark and the compression are
// the file's own bytes, only the size asked for is read, and an object that
// ends before it is cut short rather than complete.
func TestBlocks_ReadsTheObjectAsHeld(t *testing.T) {
	held := append([]byte("\ufeff"), gzipped(t, []byte("a,b\n1,2\n"))...)
	got, err := io.ReadAll(Blocks(context.Background(), &rangeStore{body: held}, "b", "k", int64(len(held))))
	require.NoError(t, err)
	assert.Equal(t, held, got)

	got, err = io.ReadAll(Blocks(context.Background(), &rangeStore{body: held}, "b", "k", 5))
	require.NoError(t, err)
	assert.Equal(t, held[:5], got)

	_, err = io.ReadAll(Blocks(context.Background(), &rangeStore{body: held, empty: true}, "b", "k", int64(len(held))+1))
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}
