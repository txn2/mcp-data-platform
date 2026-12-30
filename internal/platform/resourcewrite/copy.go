package resourcewrite

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// MetadataCopiedFrom is the version metadata a copy names its source under, as
// the source's reference: an id, which tells a reader who cannot see the source
// nothing about where it is.
const MetadataCopiedFrom = "copied_from"

// copyChunk is how much of a file one read of a copy holds.
const copyChunk = 8 << 20

// Copy files a copy of a stored file at another address (#2946): the caller
// reads the source and may write the target, which is what a download and an
// upload need. It returns the version the copy is.
//
// With no index named, a new copy takes its source's policy, and whether a
// writer chose it, capped by the rules at the new address (#3192). One
// recorded onto a file already there leaves that file's policy as it is, as a
// replacement does.
func (w *Writer) Copy(
	ctx context.Context, sourceID string, to toolkit.ResourceCopy, claims resource.Claims,
) (*resource.Resource, int, error) {
	src, err := w.Get(ctx, sourceID, claims)
	if err != nil {
		return nil, 0, err
	}
	p, err := w.copyTarget(ctx, src, to, claims)
	if err != nil {
		return nil, 0, err
	}
	if err := resource.ValidateMIMEType(src.MIMEType); err != nil {
		return nil, 0, fmt.Errorf("the file cannot be copied: %w", err)
	}
	content, err := w.stored(ctx, src)
	if err != nil {
		return nil, 0, err
	}
	from := knowledgepage.EntityRef{TargetType: knowledgepage.RefTargetResource, ResourceID: src.ID}.URN()
	metadata := map[string]any{MetadataCopiedFrom: from}
	if p.existing != nil {
		return w.Replace(ctx, p.existing.ID, resource.RevisionUpload{
			Content: content, MIMEType: src.MIMEType, ChangeSummary: "Copied from " + from, Metadata: metadata,
			Index: to.Index, Origin: indexpolicy.OriginAgent,
		}, claims)
	}
	res, err := w.Create(ctx, resource.NewResource{
		Scope: p.scope, ScopeID: p.scopeID, Path: p.path, Filename: p.filename,
		OriginalFilename: copiedName(to.Filename, src),
		DisplayName:      orElse(to.DisplayName, src.DisplayName), Description: orElse(to.Description, src.Description),
		Tags: copyTags(to.Tags, src.Tags), Content: content, MIMEType: src.MIMEType, DeclaredMIMEType: src.MIMEType,
		Metadata: metadata, Index: orElse(to.Index, src.IndexPolicy), IndexByRule: to.Index == "" && !src.IndexPolicyExplicit,
		Origin: indexpolicy.OriginAgent,
		// A copy of a file no site shows yet is shown no sooner (#3253).
		VisibleFrom: writtenTime(src.VisibleFrom), VisibleUntil: writtenTime(src.VisibleUntil),
	}, claims)
	return res, 1, err
}

// writtenTime is a stored time as a writer sends it, nil for none.
func writtenTime(at *time.Time) *string {
	if at == nil {
		return nil
	}
	v := at.Format(time.RFC3339Nano)
	return &v
}

// copyTarget is the address a copy is filed at, checked before any of the file
// is read.
func (w *Writer) copyTarget(
	ctx context.Context, src *resource.Resource, to toolkit.ResourceCopy, claims resource.Claims,
) (landing, error) {
	addr := to.ResourceAddress
	addr.Filename = orElse(addr.Filename, src.Filename)
	p, err := w.resolveAddress(addr, claims)
	if err != nil {
		return landing{}, err
	}
	if !claims.CanWriteFolder(p.scope, p.scopeID, p.path) {
		return landing{}, fmt.Errorf("you cannot write to %s: %w", FolderPhrase(claims, p.scope, p.scopeID, p.path), ErrRefused)
	}
	existing, err := w.at(ctx, p.uri)
	if err != nil {
		return landing{}, err
	}
	// An address a file moved away from is free; the file that left it stays
	// where it is.
	if existing == nil || existing.URI != p.uri {
		return p, nil
	}
	switch {
	case existing.ID == src.ID:
		return landing{}, fmt.Errorf("the copy would be the file itself, %s: name another folder, library or filename: %w", p.uri, ErrRefused)
	case !to.Replace:
		return landing{}, fmt.Errorf("there is already a file at %s. Pass if_exists=replace to record the copy as its "+
			"next version, or name another filename: %w", p.uri, ErrRefused)
	}
	p.existing = existing
	return p, nil
}

// Move refiles a file in another folder or library by the rules of the
// portal's move (#2946): its id, history and references are kept.
func (w *Writer) Move(
	ctx context.Context, id string, to toolkit.ResourceAddress, claims resource.Claims,
) (*resource.Resource, error) {
	res, err := w.Get(ctx, id, claims)
	if err != nil {
		return nil, err
	}
	if !resource.CanModifyResource(claims, res) {
		return nil, fmt.Errorf("you cannot move a file in %s: %w", ScopePhrase(res.Scope, res.ScopeID), ErrRefused)
	}
	dest := resource.Destination{Scope: res.Scope, ScopeID: res.ScopeID, Path: libscope.FilePath(orElse(to.Path, res.Path))}
	if scope := strings.TrimSpace(to.Scope); scope != "" {
		dest.Scope, dest.ScopeID = resource.ResolveScopeFor(resource.Scope(scope), strings.TrimSpace(to.ScopeID), claims)
	}
	vacated := res.URI
	uri, err := resource.MoveResource(ctx, w.deps, &claims, res, dest)
	switch {
	case errors.Is(err, resource.ErrMoveForbidden):
		return nil, fmt.Errorf("you cannot write to %s: %w", FolderPhrase(claims, dest.Scope, dest.ScopeID, dest.Path), ErrRefused)
	case err != nil:
		return nil, fmt.Errorf("could not move the file: %w", err)
	case uri == "":
		return res, nil
	}
	moved, err := w.deps.Store.Get(ctx, res.ID)
	if err != nil {
		return nil, fmt.Errorf("the file moved to %s, and reading it there failed: %w", uri, err)
	}
	if w.unregistered != nil {
		w.unregistered(vacated)
	}
	w.notify(moved)
	return moved, nil
}

// stored reads a file's content from storage, a piece at a time where storage
// can.
func (w *Writer) stored(ctx context.Context, res *resource.Resource) (io.Reader, error) {
	return Stored(ctx, w.deps.S3Client, w.deps.S3Bucket, res)
}

// Stored reads the content of res from the bucket, a piece at a time where
// storage can.
func Stored(ctx context.Context, objects resource.S3Client, bucket string, res *resource.Resource) (io.Reader, error) {
	if ranges, ok := objects.(RangeReader); ok {
		return &storedReader{ctx: ctx, ranges: ranges, bucket: bucket, key: res.S3Key, size: res.SizeBytes}, nil
	}
	body, _, err := objects.GetObject(ctx, bucket, res.S3Key)
	if err != nil {
		return nil, fmt.Errorf("could not read the file: %w", err)
	}
	return bytes.NewReader(body), nil
}

// storedReader streams one stored object by range. An object that ends before
// its recorded size fails the read, so a copy is whole or is not made.
type storedReader struct {
	ctx         context.Context // an io.Reader has no other way to carry the call's context
	ranges      RangeReader
	bucket, key string
	size, off   int64
	buf         []byte
}

func (r *storedReader) Read(p []byte) (int, error) {
	if len(r.buf) == 0 {
		if r.off >= r.size {
			return 0, io.EOF
		}
		want := min(copyChunk, r.size-r.off)
		body, _, err := r.ranges.GetObjectRange(r.ctx, r.bucket, r.key, r.off, want)
		if err != nil {
			return 0, fmt.Errorf("could not read the file: %w", err)
		}
		if int64(len(body)) != want {
			return 0, fmt.Errorf("could not read the file: %w", io.ErrUnexpectedEOF)
		}
		r.buf = body
		r.off += want
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func orElse(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func copyTags(asked, source []string) []string {
	if asked != nil {
		return asked
	}
	return normalizedTags(source)
}

// copiedName is the name a copy records as given (#3026): the name the caller
// gave the copy, or, when it keeps the source's name, the name the source was
// given.
func copiedName(given string, src *resource.Resource) string {
	if strings.TrimSpace(given) != "" {
		return given
	}
	return src.DownloadName()
}
