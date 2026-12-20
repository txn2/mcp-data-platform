// Package s3adapter adapts an mcp-s3 client to the portal.S3Client interface
// used by the portal handler for blob storage. It lives in its own package so
// the (self-contained) adapter mechanism does not count against the portal
// package's size budget.
package s3adapter

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	s3client "github.com/txn2/mcp-s3/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/objectobs"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// API is the subset of the mcp-s3 *client.Client the adapter calls.
// Declaring it as an interface (satisfied by the concrete client) lets the
// adapter be exercised with an in-memory fake in tests without standing up a
// real S3 endpoint.
type API interface {
	PutObjectStream(ctx context.Context, input *s3client.PutObjectStreamInput) (*s3client.PutObjectOutput, error)
	GetObject(ctx context.Context, bucket, key string) (*s3client.ObjectContent, error)
	GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (*s3client.ObjectContent, error)
	DeleteObject(ctx context.Context, bucket, key string) error
	ListObjects(
		ctx context.Context, bucket, prefix, delimiter string, maxKeys int32, continueToken string,
	) (*s3client.ListObjectsOutput, error)
	Close() error
}

// ObjectEntry names one object a listing returned. It carries only what a
// caller deciding about a directory needs, so the mcp-s3 client's own shape
// stays behind this adapter.
type ObjectEntry struct {
	Key  string
	Size int64
}

// ClientAdapter wraps an mcp-s3 Client to satisfy portal.S3Client. It is
// returned as a concrete type; callers assign it to a portal.S3Client-typed
// field, which Go satisfies structurally (no import back into portal).
//
// Every operation is observed (internal/objectobs) under the purpose the
// adapter was built for, unless the caller's context names another.
type ClientAdapter struct {
	client  API
	purpose string
}

// New creates a ClientAdapter backed by an mcp-s3 Client, reporting its
// operations as the portal's assets.
func New(client *s3client.Client) *ClientAdapter {
	return NewFor(client, observability.StoragePurposePortalAssets)
}

// NewFor creates a ClientAdapter reporting its operations under purpose (one
// of the observability.StoragePurpose* values).
func NewFor(client *s3client.Client, purpose string) *ClientAdapter {
	return &ClientAdapter{client: client, purpose: purpose}
}

// PutObject uploads data to the given bucket and key.
//
// It goes through the multipart uploader, as PutObjectStream does. A single
// PutObject sends the body as one signed chunk, and a backend that bounds a
// chunk refuses a large one: MinIO answers "chunk too big: choose chunk size
// <= 16MiB" (#1863, and #1631 for resource uploads). The uploader sends a body
// under one part size as one PutObject and a larger one in parts, so a small
// write costs what it did before.
func (a *ClientAdapter) PutObject(ctx context.Context, bucket, key string, data []byte, contentType string) error {
	_, err := objectobs.DoObject(ctx, a.purpose, objectobs.OpPut, objectobs.Object{Bucket: bucket, Key: key}, func(ctx context.Context) (int64, error) {
		_, err := a.client.PutObjectStream(ctx, &s3client.PutObjectStreamInput{
			Bucket:      bucket,
			Key:         key,
			Body:        bytes.NewReader(data),
			ContentType: contentType,
		})
		return int64(len(data)), err
	})
	if err != nil {
		return fmt.Errorf("s3 put: %w", err)
	}
	return nil
}

// PutObjectStream streams body to the given bucket and key, returning the
// number of bytes uploaded.
func (a *ClientAdapter) PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, contentType string) (int64, error) {
	// Count bytes as the transfer manager pulls them so callers learn the
	// uploaded size (the manager does not report it). Callers enforce any
	// size limit by wrapping body in a reader that errors past the limit;
	// the transfer manager aborts the incomplete multipart upload on that
	// read error.
	counter := &countingReader{r: body}
	_, err := objectobs.DoObject(ctx, a.purpose, objectobs.OpPut, objectobs.Object{Bucket: bucket, Key: key}, func(ctx context.Context) (int64, error) {
		_, err := a.client.PutObjectStream(ctx, &s3client.PutObjectStreamInput{
			Bucket:      bucket,
			Key:         key,
			Body:        counter,
			ContentType: contentType,
		})
		return counter.n, err
	})
	if err != nil {
		return counter.n, fmt.Errorf("s3 put stream: %w", err)
	}
	return counter.n, nil
}

// countingReader tallies the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	read, err := c.r.Read(p)
	c.n += int64(read)
	return read, err //nolint:wrapcheck // transparent pass-through of the wrapped reader's error
}

// GetObject fetches the object at the given bucket and key.
func (a *ClientAdapter) GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error) {
	var obj *s3client.ObjectContent
	_, err = objectobs.Do(ctx, a.purpose, objectobs.OpGet, bucket, func(ctx context.Context) (int64, error) {
		obj, err = a.client.GetObject(ctx, bucket, key)
		return 0, err
	})
	if err != nil {
		return nil, "", fmt.Errorf("s3 get: %w", err)
	}
	return obj.Body, obj.ContentType, nil
}

// GetObjectRange reads length bytes of an object from offset, and reports the
// object's whole size. A Parquet file's columns are in a footer at its end, so
// a registration reads a few kilobytes of a file of any size (#1833).
func (a *ClientAdapter) GetObjectRange(
	ctx context.Context, bucket, key string, offset, length int64,
) (body []byte, size int64, err error) {
	obj, err := a.GetObjectPart(ctx, bucket, key, offset, length)
	if err != nil {
		return nil, 0, err
	}
	return obj.Body, obj.Size, nil
}

// GetObjectPart is GetObjectRange with the object's entity tag beside its whole
// size, by which a reader of several parts tells that all of them are of one
// object (#3197).
func (a *ClientAdapter) GetObjectPart(
	ctx context.Context, bucket, key string, offset, length int64,
) (obj *s3client.ObjectContent, err error) {
	_, err = objectobs.Do(ctx, a.purpose, objectobs.OpGetRange, bucket, func(ctx context.Context) (int64, error) {
		obj, err = a.client.GetObjectRange(ctx, bucket, key, offset, length)
		return 0, err
	})
	if err != nil {
		return nil, fmt.Errorf("s3 get range: %w", err)
	}
	return obj, nil
}

// maxDirectoryEntries caps a directory listing. A registration only needs to
// know whether anything sits beside the object it points at and what that is,
// so a directory with more entries than this is already refused several times
// over; the cap keeps a caller from paging a bucket that turned out to be one
// flat prefix.
const maxDirectoryEntries = 100

// ListDirectory returns the objects directly under prefix, excluding anything
// in a subdirectory below it.
//
// The delimiter is what makes this a directory listing rather than a prefix
// walk, and it matches what Trino's Hive connector sees: with
// hive.recursive-directories false, an external location holds exactly the
// objects returned here. A truncated listing is reported as such so a caller
// never reads "no more entries" out of a page boundary.
func (a *ClientAdapter) ListDirectory(
	ctx context.Context, bucket, prefix string,
) (entries []ObjectEntry, truncated bool, err error) {
	var out *s3client.ListObjectsOutput
	_, err = objectobs.Do(ctx, a.purpose, objectobs.OpList, bucket, func(ctx context.Context) (int64, error) {
		out, err = a.client.ListObjects(ctx, bucket, prefix, "/", maxDirectoryEntries, "")
		return 0, err
	})
	if err != nil {
		return nil, false, fmt.Errorf("s3 list: %w", err)
	}
	entries = make([]ObjectEntry, 0, len(out.Objects))
	for _, obj := range out.Objects {
		// The prefix itself comes back as a zero-length key on stores that
		// materialize directory markers. It is not an object anything reads.
		if obj.Key == prefix {
			continue
		}
		entries = append(entries, ObjectEntry{Key: obj.Key, Size: obj.Size})
	}
	return entries, out.IsTruncated, nil
}

// walkPageSize is how many keys one page of a Walk asks for, the most S3
// returns.
const walkPageSize = 1000

// WalkedObject is one object a Walk read.
type WalkedObject struct {
	Key          string
	Size         int64
	LastModified time.Time
}

// Walk lists every object under prefix, page by page with no delimiter, and
// calls fn for each. Each page is one observed list operation. It stops at the
// first error, fn's included.
func (a *ClientAdapter) Walk(ctx context.Context, bucket, prefix string, fn func(WalkedObject) error) error {
	token := ""
	for {
		var out *s3client.ListObjectsOutput
		_, err := objectobs.Do(ctx, a.purpose, objectobs.OpList, bucket, func(ctx context.Context) (int64, error) {
			var err error
			out, err = a.client.ListObjects(ctx, bucket, prefix, "", walkPageSize, token)
			return 0, err
		})
		if err != nil {
			return fmt.Errorf("s3 walk: %w", err)
		}
		for _, obj := range out.Objects {
			if err := fn(WalkedObject{Key: obj.Key, Size: obj.Size, LastModified: obj.LastModified}); err != nil {
				return err
			}
		}
		if !out.IsTruncated || out.NextContinueToken == "" {
			return nil
		}
		token = out.NextContinueToken
	}
}

// DeleteObject removes the object at the given bucket and key.
func (a *ClientAdapter) DeleteObject(ctx context.Context, bucket, key string) error {
	_, err := objectobs.DoObject(ctx, a.purpose, objectobs.OpDelete, objectobs.Object{Bucket: bucket, Key: key}, func(ctx context.Context) (int64, error) {
		return 0, a.client.DeleteObject(ctx, bucket, key)
	})
	if err != nil {
		return fmt.Errorf("s3 delete: %w", err)
	}
	return nil
}

// Close releases the underlying client.
func (a *ClientAdapter) Close() error {
	if err := a.client.Close(); err != nil {
		return fmt.Errorf("closing s3 client: %w", err)
	}
	return nil
}
