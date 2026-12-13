package resource

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// retype is the type a file filed under the wrong one is changed to in place
// (#3025): an SVG an extract filed as text/plain, or a file an upload link
// typed from its declaration. It is checked against the file's stored bytes
// and its name with the rule a create's declaration meets, so a type the name
// and the bytes both contradict is refused -- an image/svg+xml on a PNG -- and
// a denied type is refused as it is at the door. No new version of the bytes
// is written: the type is the row's, not the content's.
//
// It returns the type to store, spelled as the platform spells it, or a
// validationError naming why the type was refused.
func retype(ctx context.Context, deps Deps, res *Resource, declared string) (string, error) {
	declared = strings.TrimSpace(declared)
	norm := contenttype.Normalize(declared)
	if norm == "" {
		return "", &validationError{msg: fmt.Sprintf("content_type %q is not a media type", declared)}
	}
	if err := ValidateMIMEType(norm); err != nil {
		return "", &validationError{msg: err.Error()}
	}
	prefix, err := storedPrefix(ctx, deps, res)
	if err != nil {
		return "", err
	}
	if got := contenttype.DetectFile(norm, res.Filename, prefix); got != norm {
		return "", &validationError{msg: fmt.Sprintf("content_type %s does not match %s: its name and its "+
			"contents are both %s, so it stays %s", norm, res.Filename, got, res.MIMEType)}
	}
	return norm, nil
}

// storedPrefix is the head of a file's stored bytes, as much of it as type
// detection reads: a range read where the store can do one, so a large file
// is not read whole to check its type.
func storedPrefix(ctx context.Context, deps Deps, res *Resource) ([]byte, error) {
	if deps.S3Client == nil {
		return nil, errors.New("blob storage is not configured, so the file's contents cannot be checked")
	}
	if rr, ok := deps.S3Client.(blobserve.RangeReader); ok {
		body, _, err := rr.GetObjectRange(ctx, deps.S3Bucket, res.S3Key, 0, contenttype.StructuredSniffLen)
		if err == nil {
			return body, nil
		}
	}
	body, _, err := deps.S3Client.GetObject(ctx, deps.S3Bucket, res.S3Key)
	if err != nil {
		return nil, fmt.Errorf("reading the file to check its type: %w", err)
	}
	if len(body) > contenttype.StructuredSniffLen {
		body = body[:contenttype.StructuredSniffLen]
	}
	return body, nil
}
