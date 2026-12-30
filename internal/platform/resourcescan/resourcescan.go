// Package resourcescan has the files of a project's discussions scanned for
// viruses before they are kept (#3595).
package resourcescan

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Scanner is the deployment's file scanner.
type Scanner interface {
	AdmitFile(ctx context.Context, source string, f filescan.File) error
}

// rangeReader is storage that reads part of an object.
type rangeReader interface {
	GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (body []byte, size int64, err error)
}

// UncleanError is a file of a discussion the scanner did not find clean.
type UncleanError struct{ reason string }

func (e *UncleanError) Error() string { return e.reason }

// Refused is the status and the words the caller is answered with.
func (e *UncleanError) Refused() (status int, msg string) {
	return http.StatusUnprocessableEntity, e.reason
}

// Discussion judges the stored content of a file in the discussions of a
// project (#3595), a new one and each version after it: whoever attached a file
// may replace it, so scanning only the first would let anything follow. A file
// anywhere else is taken as it is. It is nil without a scanner.
func Discussion(scanner Scanner, blobs resource.S3Client, bucket string) func(context.Context, *resource.Resource) error {
	if scanner == nil || blobs == nil {
		return nil
	}
	return func(ctx context.Context, res *resource.Resource) error {
		if res.Scope != resource.ScopeProject || !strings.HasPrefix(res.Path, libscope.Discussions+"/") {
			return nil
		}
		err := scanner.AdmitFile(ctx, filescan.SourceDiscussion, storedFile(blobs, bucket, res))
		if refused, ok := errors.AsType[*filescan.RefusedError](err); ok {
			return &UncleanError{reason: refused.Error()}
		}
		if err != nil {
			return fmt.Errorf("scanning a file of a discussion: %w", err)
		}
		return nil
	}
}

// storedFile is the content of res as a scan reads it, a part at a time where
// storage can.
func storedFile(blobs resource.S3Client, bucket string, res *resource.Resource) filescan.File {
	return filescan.File{Name: res.Filename, Size: res.SizeBytes, Part: func(ctx context.Context, offset, length int64) ([]byte, error) {
		if ranges, ok := blobs.(rangeReader); ok {
			body, _, err := ranges.GetObjectRange(ctx, bucket, res.S3Key, offset, length)
			if err != nil {
				return nil, fmt.Errorf("reading the stored file: %w", err)
			}
			return body, nil
		}
		body, _, err := blobs.GetObject(ctx, bucket, res.S3Key)
		if err != nil {
			return nil, fmt.Errorf("reading the stored file: %w", err)
		}
		if offset+length > int64(len(body)) {
			return nil, filescan.ErrChanged
		}
		return body[offset : offset+length], nil
	}}
}
