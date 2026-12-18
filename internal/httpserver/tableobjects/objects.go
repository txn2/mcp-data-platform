// Package tableobjects adapts the shared S3 adapter to the object reads and
// writes a table registration makes: the reads it describes a file through and
// the Parquet file a conversion writes and removes (#3147).
package tableobjects

import (
	"context"
	"io"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
)

// The registrar reads, and a conversion to Parquet writes (#3147), through
// the shared S3 adapter; these adapt its shapes to the registrar's.

// BlobWriter is the half of the shared S3 adapter a conversion to Parquet
// writes and removes its file through (#3147).
type BlobWriter interface {
	PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, contentType string) (int64, error)
	DeleteObject(ctx context.Context, bucket, key string) error
}

// ObjectReadWriter is the reader with the writes a conversion makes, so the
// registrar finds fileread.Store on it.
type ObjectReadWriter struct {
	ObjectAdapter
	Writer BlobWriter
}

// PutObjectStream uploads a converted file as it is written.
func (a ObjectReadWriter) PutObjectStream(
	ctx context.Context, bucket, key string, body io.Reader, contentType string,
) (int64, error) {
	return a.Writer.PutObjectStream(ctx, bucket, key, body, contentType) //nolint:wrapcheck // transparent pass-through
}

// DeleteObject removes a converted file.
func (a ObjectReadWriter) DeleteObject(ctx context.Context, bucket, key string) error {
	return a.Writer.DeleteObject(ctx, bucket, key) //nolint:wrapcheck // transparent pass-through
}

// BlobStore is the half of the shared S3 adapter the registrar reads through.
// Naming it as an interface is what lets the adapter be exercised without
// standing up an S3 endpoint.
type BlobStore interface {
	GetObject(ctx context.Context, bucket, key string) ([]byte, string, error)
	GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) ([]byte, int64, error)
	ListDirectory(ctx context.Context, bucket, prefix string) ([]s3adapter.ObjectEntry, bool, error)
}

// ObjectAdapter converts the S3 adapter's listing entries into the
// registrar's, which is the whole of the impedance between them.
type ObjectAdapter struct {
	Client BlobStore
}

// GetObject reads an object's bytes.
func (a ObjectAdapter) GetObject(
	ctx context.Context, bucket, key string,
) (body []byte, contentType string, err error) {
	return a.Client.GetObject(ctx, bucket, key) //nolint:wrapcheck // transparent pass-through
}

// GetObjectRange reads part of an object and reports its whole size.
func (a ObjectAdapter) GetObjectRange(
	ctx context.Context, bucket, key string, offset, length int64,
) (body []byte, size int64, err error) {
	return a.Client.GetObjectRange(ctx, bucket, key, offset, length) //nolint:wrapcheck // transparent pass-through
}

// ListDirectory lists the objects directly under a prefix.
func (a ObjectAdapter) ListDirectory(
	ctx context.Context, bucket, prefix string,
) ([]tableregister.ObjectEntry, bool, error) {
	entries, truncated, err := a.Client.ListDirectory(ctx, bucket, prefix)
	if err != nil {
		return nil, false, err //nolint:wrapcheck // transparent pass-through
	}
	out := make([]tableregister.ObjectEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, tableregister.ObjectEntry{Key: e.Key, Size: e.Size})
	}
	return out, truncated, nil
}
