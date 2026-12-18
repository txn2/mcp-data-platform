package tableobjects

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
)

// fakeBlobs stands in for the shared S3 adapter.
type fakeBlobs struct {
	body      []byte
	entries   []s3adapter.ObjectEntry
	truncated bool
	err       error
}

func (f *fakeBlobs) GetObject(context.Context, string, string) (body []byte, contentType string, err error) {
	if f.err != nil {
		return nil, "", f.err
	}
	return f.body, "text/csv", nil
}

func (f *fakeBlobs) GetObjectRange(
	_ context.Context, _, _ string, offset, length int64,
) (body []byte, size int64, err error) {
	if f.err != nil {
		return nil, 0, f.err
	}
	end := min(offset+length, int64(len(f.body)))
	return f.body[offset:end], int64(len(f.body)), nil
}

func (f *fakeBlobs) ListDirectory(
	context.Context, string, string,
) (entries []s3adapter.ObjectEntry, truncated bool, err error) {
	return f.entries, f.truncated, f.err
}

// fakeBlobWriter records what a conversion writes and removes.
type fakeBlobWriter struct {
	put     string
	deleted string
}

func (f *fakeBlobWriter) PutObjectStream(_ context.Context, _, key string, body io.Reader, _ string) (int64, error) {
	b, err := io.ReadAll(body)
	f.put = key + "=" + string(b)
	return int64(len(b)), err
}

func (f *fakeBlobWriter) DeleteObject(_ context.Context, _, key string) error {
	f.deleted = key
	return nil
}

// TestObjectReadWriter: the registrar finds the conversion's writes on the
// adapter it is given (#3147), and they reach the S3 client unchanged.
func TestObjectReadWriter(t *testing.T) {
	w := &fakeBlobWriter{}
	var reader tableregister.ObjectReader = ObjectReadWriter{Client: &fakeBlobs{}, Writer: w}
	writer, ok := reader.(fileread.Store)
	require.True(t, ok)
	n, err := writer.PutObjectStream(context.Background(), "b", "k", strings.NewReader("abc"), "application/vnd.apache.parquet")
	require.NoError(t, err)
	assert.EqualValues(t, 3, n)
	assert.Equal(t, "k=abc", w.put)
	require.NoError(t, writer.DeleteObject(context.Background(), "b", "k"))
	assert.Equal(t, "k", w.deleted)
}

// TestObjectReaderAdapter is the whole of the impedance between the shared S3
// adapter's listing shape and the registrar's, including the truncation flag,
// which must never be read as "nothing else is there".
func TestObjectReaderAdapter(t *testing.T) {
	blobs := &fakeBlobs{
		body: []byte("a,b\n"),
		entries: []s3adapter.ObjectEntry{
			{Key: "d/content.csv", Size: 128},
			{Key: "d/notes.txt", Size: 12},
		},
	}
	adapter := ObjectAdapter{Client: blobs}

	body, ct, err := adapter.GetObject(context.Background(), "b", "d/content.csv")
	require.NoError(t, err)
	assert.Equal(t, "a,b\n", string(body))
	assert.Equal(t, "text/csv", ct)

	got, truncated, err := adapter.ListDirectory(context.Background(), "b", "d/")
	require.NoError(t, err)
	assert.False(t, truncated)
	assert.Equal(t, []tableregister.ObjectEntry{
		{Key: "d/content.csv", Size: 128},
		{Key: "d/notes.txt", Size: 12},
	}, got)

	blobs.truncated = true
	_, truncated, err = adapter.ListDirectory(context.Background(), "b", "d/")
	require.NoError(t, err)
	assert.True(t, truncated, "a page boundary is reported, never read as the end")
}

func TestObjectReaderAdapter_Errors(t *testing.T) {
	boom := errors.New("s3 unreachable")
	adapter := ObjectAdapter{Client: &fakeBlobs{err: boom}}

	_, _, err := adapter.GetObject(context.Background(), "b", "k")
	assert.ErrorIs(t, err, boom)

	_, _, err = adapter.ListDirectory(context.Background(), "b", "d/")
	assert.ErrorIs(t, err, boom)
}

// TestObjectAdapterReadsARange: a ranged read passes through to the store,
// answering the part asked for and the whole object's size.
func TestObjectAdapterReadsARange(t *testing.T) {
	a := ObjectAdapter{Client: &fakeBlobs{body: []byte("id,name\n1,a\n")}}
	part, size, err := a.GetObjectRange(context.Background(), "b", "k", 3, 4)
	require.NoError(t, err)
	assert.Equal(t, "name", string(part))
	assert.EqualValues(t, len("id,name\n1,a\n"), size)
}
