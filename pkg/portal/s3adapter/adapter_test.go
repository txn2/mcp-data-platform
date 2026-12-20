package s3adapter

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	s3client "github.com/txn2/mcp-s3/pkg/client"
)

// TestCountingReader verifies the counting reader the streaming-upload
// adapter uses to report bytes written tallies exactly the bytes pulled
// through it and transparently passes the underlying error/EOF.
func TestCountingReader(t *testing.T) {
	const payload = "hello, streaming world"
	cr := &countingReader{r: strings.NewReader(payload)}

	n, err := io.Copy(io.Discard, cr)
	if err != nil {
		t.Fatalf("io.Copy: %v", err)
	}
	if n != int64(len(payload)) {
		t.Errorf("io.Copy returned %d; want %d", n, len(payload))
	}
	if cr.n != int64(len(payload)) {
		t.Errorf("countingReader.n = %d; want %d", cr.n, len(payload))
	}
}

func TestCountingReader_PartialReads(t *testing.T) {
	cr := &countingReader{r: strings.NewReader("abcdef")}
	buf := make([]byte, 4)

	read1, _ := cr.Read(buf)
	if read1 != 4 || cr.n != 4 {
		t.Fatalf("first read = %d, n = %d; want 4, 4", read1, cr.n)
	}
	read2, _ := cr.Read(buf)
	if read2 != 2 || cr.n != 6 {
		t.Fatalf("second read = %d, n = %d; want 2, 6", read2, cr.n)
	}
	if _, err := cr.Read(buf); !errors.Is(err, io.EOF) {
		t.Errorf("third read err = %v; want io.EOF", err)
	}
}

// fakeS3API is an in-memory API for exercising the adapter without a real S3
// endpoint. It drains the streamed body so the test can assert the bytes that
// would have been uploaded and can inject
// an error per method to exercise the adapter's error-wrapping paths.
type fakeS3API struct {
	streamErr    error
	streamed     []byte
	streamedCT   string
	streamCalls  int
	streamBucket string
	streamKey    string

	getErr  error
	getBody []byte
	getCT   string

	delErr   error
	closeErr error

	listErr    error
	listOut    *s3client.ListObjectsOutput
	listPrefix string
	listDelim  string
	listMax    int32
}

func (f *fakeS3API) PutObjectStream(_ context.Context, in *s3client.PutObjectStreamInput) (*s3client.PutObjectOutput, error) {
	b, _ := io.ReadAll(in.Body) // drains through the adapter's countingReader
	f.streamCalls++
	f.streamBucket, f.streamKey = in.Bucket, in.Key
	f.streamed = b
	f.streamedCT = in.ContentType
	if f.streamErr != nil {
		return nil, f.streamErr
	}
	return &s3client.PutObjectOutput{ETag: "etag"}, nil
}

func (f *fakeS3API) GetObject(_ context.Context, _, _ string) (*s3client.ObjectContent, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return &s3client.ObjectContent{Body: f.getBody, ContentType: f.getCT}, nil
}

// GetObjectRange serves a slice of the fake object's body, reporting the whole
// body's length as the object's size the way the real client does.
func (f *fakeS3API) GetObjectRange(_ context.Context, _, _ string, offset, length int64) (*s3client.ObjectContent, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	end := min(offset+length, int64(len(f.getBody)))
	return &s3client.ObjectContent{Body: f.getBody[offset:end], Size: int64(len(f.getBody)), ETag: `"e1"`}, nil
}

//nolint:revive // argument-limit: the signature mirrors the mcp-s3 client's
func (f *fakeS3API) ListObjects(
	_ context.Context, _, prefix, delimiter string, maxKeys int32, _ string,
) (*s3client.ListObjectsOutput, error) {
	f.listPrefix, f.listDelim, f.listMax = prefix, delimiter, maxKeys
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.listOut != nil {
		return f.listOut, nil
	}
	return &s3client.ListObjectsOutput{}, nil
}

func (f *fakeS3API) DeleteObject(_ context.Context, _, _ string) error { return f.delErr }
func (f *fakeS3API) Close() error                                      { return f.closeErr }

func TestS3ClientAdapter_PutObjectStream(t *testing.T) {
	fake := &fakeS3API{}
	adapter := &ClientAdapter{client: fake}

	const payload = "streamed-export-bytes"
	n, err := adapter.PutObjectStream(context.Background(), "bucket", "key", strings.NewReader(payload), "application/json")
	if err != nil {
		t.Fatalf("PutObjectStream: %v", err)
	}
	if n != int64(len(payload)) {
		t.Errorf("returned size = %d; want %d", n, len(payload))
	}
	if string(fake.streamed) != payload {
		t.Errorf("streamed bytes = %q; want %q", fake.streamed, payload)
	}
	if fake.streamedCT != "application/json" {
		t.Errorf("content type = %q; want application/json", fake.streamedCT)
	}
}

func TestNew(t *testing.T) {
	// New wraps a concrete *s3client.Client; passing nil is enough to cover the
	// constructor and confirm it returns a usable, non-nil adapter.
	if got := New(nil); got == nil {
		t.Fatal("New returned nil")
	}
}

// A buffered write goes through the multipart uploader, the one path that
// splits a body a backend would refuse as a single chunk (#1863). The bytes,
// the address and the type all arrive there intact.
func TestS3ClientAdapter_PutObject(t *testing.T) {
	fake := &fakeS3API{}
	adapter := &ClientAdapter{client: fake}

	err := adapter.PutObject(context.Background(), "bucket", "key", []byte("payload"), "text/plain")
	if err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if fake.streamCalls != 1 {
		t.Fatalf("PutObject reached the multipart uploader %d times; want 1", fake.streamCalls)
	}
	if fake.streamBucket != "bucket" || fake.streamKey != "key" {
		t.Errorf("PutObject address = %q/%q; want bucket/key", fake.streamBucket, fake.streamKey)
	}
	if string(fake.streamed) != "payload" || fake.streamedCT != "text/plain" {
		t.Errorf("PutObject body/CT = %q/%q; want payload/text/plain", fake.streamed, fake.streamedCT)
	}
}

func TestS3ClientAdapter_PutObject_Error(t *testing.T) {
	fake := &fakeS3API{streamErr: errors.New("s3 unavailable")}
	adapter := &ClientAdapter{client: fake}

	err := adapter.PutObject(context.Background(), "bucket", "key", []byte("x"), "text/plain")
	if err == nil || !strings.Contains(err.Error(), "s3 put") {
		t.Errorf("PutObject error = %v; want it wrapped with 's3 put'", err)
	}
}

func TestS3ClientAdapter_GetObject(t *testing.T) {
	fake := &fakeS3API{getBody: []byte("contents"), getCT: "application/json"}
	adapter := &ClientAdapter{client: fake}

	body, ct, err := adapter.GetObject(context.Background(), "bucket", "key")
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	if string(body) != "contents" || ct != "application/json" {
		t.Errorf("GetObject = %q/%q; want contents/application/json", body, ct)
	}
}

func TestS3ClientAdapter_GetObject_Error(t *testing.T) {
	fake := &fakeS3API{getErr: errors.New("missing")}
	adapter := &ClientAdapter{client: fake}

	if _, _, err := adapter.GetObject(context.Background(), "bucket", "key"); err == nil ||
		!strings.Contains(err.Error(), "s3 get") {
		t.Errorf("GetObject error = %v; want it wrapped with 's3 get'", err)
	}
}

func TestS3ClientAdapter_DeleteObject(t *testing.T) {
	adapter := &ClientAdapter{client: &fakeS3API{}}
	if err := adapter.DeleteObject(context.Background(), "bucket", "key"); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}

	failing := &ClientAdapter{client: &fakeS3API{delErr: errors.New("denied")}}
	if err := failing.DeleteObject(context.Background(), "bucket", "key"); err == nil ||
		!strings.Contains(err.Error(), "s3 delete") {
		t.Errorf("DeleteObject error = %v; want it wrapped with 's3 delete'", err)
	}
}

func TestS3ClientAdapter_Close(t *testing.T) {
	adapter := &ClientAdapter{client: &fakeS3API{}}
	if err := adapter.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	failing := &ClientAdapter{client: &fakeS3API{closeErr: errors.New("boom")}}
	if err := failing.Close(); err == nil || !strings.Contains(err.Error(), "closing s3 client") {
		t.Errorf("Close error = %v; want it wrapped with 'closing s3 client'", err)
	}
}

func TestS3ClientAdapter_PutObjectStream_Error(t *testing.T) {
	fake := &fakeS3API{streamErr: errors.New("s3 unavailable")}
	adapter := &ClientAdapter{client: fake}

	n, err := adapter.PutObjectStream(context.Background(), "bucket", "key", strings.NewReader("data"), "text/plain")
	if err == nil {
		t.Fatal("want error from failed stream upload")
	}
	if !strings.Contains(err.Error(), "s3 put stream") {
		t.Errorf("error = %v; want it wrapped with 's3 put stream'", err)
	}
	// The adapter still reports the bytes that were pulled before failure.
	if n != int64(len("data")) {
		t.Errorf("returned size = %d; want %d", n, len("data"))
	}
}

func TestS3ClientAdapter_ListDirectory(t *testing.T) {
	fake := &fakeS3API{listOut: &s3client.ListObjectsOutput{
		Objects: []s3client.ObjectInfo{
			// A store that materializes directory markers returns the prefix
			// itself; it is not an object anything reads.
			{Key: "artifacts/u1/a1/", Size: 0},
			{Key: "artifacts/u1/a1/content.csv", Size: 128},
			{Key: "artifacts/u1/a1/notes.txt", Size: 12},
		},
	}}
	adapter := &ClientAdapter{client: fake}

	entries, truncated, err := adapter.ListDirectory(context.Background(), "bucket", "artifacts/u1/a1/")
	if err != nil {
		t.Fatalf("ListDirectory: %v", err)
	}
	if truncated {
		t.Error("truncated = true; want false for a listing that fit")
	}
	want := []ObjectEntry{
		{Key: "artifacts/u1/a1/content.csv", Size: 128},
		{Key: "artifacts/u1/a1/notes.txt", Size: 12},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Errorf("entries = %v; want %v", entries, want)
	}

	// The delimiter is what keeps a subdirectory's contents out of the answer,
	// which is what makes this listing match what Hive sees under an external
	// location (#1327).
	if fake.listDelim != "/" {
		t.Errorf("delimiter = %q; want %q", fake.listDelim, "/")
	}
	if fake.listPrefix != "artifacts/u1/a1/" {
		t.Errorf("prefix = %q; want the directory", fake.listPrefix)
	}
	if fake.listMax != maxDirectoryEntries {
		t.Errorf("maxKeys = %d; want %d", fake.listMax, maxDirectoryEntries)
	}
}

// TestS3ClientAdapter_ListDirectory_Truncated pins that a page boundary is
// reported rather than read as "nothing else is there".
func TestS3ClientAdapter_ListDirectory_Truncated(t *testing.T) {
	fake := &fakeS3API{listOut: &s3client.ListObjectsOutput{
		Objects:     []s3client.ObjectInfo{{Key: "d/one.csv", Size: 1}},
		IsTruncated: true,
	}}
	adapter := &ClientAdapter{client: fake}

	_, truncated, err := adapter.ListDirectory(context.Background(), "bucket", "d/")
	if err != nil {
		t.Fatalf("ListDirectory: %v", err)
	}
	if !truncated {
		t.Error("truncated = false; want the page boundary reported")
	}
}

func TestS3ClientAdapter_ListDirectory_Error(t *testing.T) {
	adapter := &ClientAdapter{client: &fakeS3API{listErr: errors.New("s3 unavailable")}}

	if _, _, err := adapter.ListDirectory(context.Background(), "bucket", "d/"); err == nil ||
		!strings.Contains(err.Error(), "s3 list") {
		t.Errorf("error = %v; want it wrapped with 's3 list'", err)
	}
}

// TestGetObjectRange passes the range through and reports the object's whole
// size, so a registration reads a Parquet footer without the file (#1833).
func TestGetObjectRange(t *testing.T) {
	fake := &fakeS3API{getBody: []byte("0123456789")}
	a := &ClientAdapter{client: fake}
	body, size, err := a.GetObjectRange(context.Background(), "b", "k", 6, 4)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "6789" || size != 10 {
		t.Errorf("got %q of %d; want \"6789\" of 10", body, size)
	}
	part, err := a.GetObjectPart(context.Background(), "b", "k", 0, 4)
	if err != nil || string(part.Body) != "0123" || part.Size != 10 || part.ETag != `"e1"` {
		t.Errorf("GetObjectPart = %+v, %v", part, err)
	}
	fake.getErr = errors.New("boom")
	if _, _, err := a.GetObjectRange(context.Background(), "b", "k", 0, 1); err == nil {
		t.Error("a store error is returned")
	}
}
