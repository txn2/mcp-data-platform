package resource

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// NewResource is a resource about to exist: where it is filed, what it is
// called, and the bytes it starts life with.
//
// Every field is already validated by the time it reaches CreateResource. The
// caller owns validation because the two surfaces read their input from
// different places -- a multipart form, a tool call -- and reporting a bad
// folder path as a form error or as a tool result is theirs to decide.
type NewResource struct {
	Scope    Scope
	ScopeID  string
	Path     string
	Filename string
	// OriginalFilename is the name the caller gave the file, before the address
	// lowercased it (#3026). It is recorded through OriginalName, so only a
	// spelling of Filename is kept; empty records none.
	OriginalFilename string
	DisplayName      string
	Description      string
	Tags             []string
	// Content is the bytes to store, and MIMEType the type they are stored
	// under. It is a reader rather than a slice because the upload route hands
	// over the multipart part itself, so a file crosses the platform without
	// ever existing in it whole (#1631); a caller that is already holding the
	// object passes a bytes.Reader over it. Nil stores an empty object.
	Content  io.Reader
	MIMEType string
	// DeclaredMIMEType is what the caller said the bytes were, kept so a
	// detection that replaced it is recorded. Empty when nothing was declared.
	DeclaredMIMEType string
	// Metadata is what the writer records about the content on version 1
	// (#2057). Nil records none.
	Metadata map[string]any
	// Index is how the writer asks search to index the file: "full",
	// "metadata" or "none" (#2111). Empty leaves it to the operator's rules.
	Index string
	// IndexByRule records Index as a policy the operator's rules gave rather
	// than one a writer chose, so a reclassification may change it: what a
	// copy of a file says when its source's policy came from a rule (#3192).
	IndexByRule bool
	// Origin is the surface the write came through, for the operator's rules.
	// A write under a script's or the webhook principal is theirs whatever
	// this says; empty is an upload.
	Origin indexpolicy.Origin
	// VisibleFrom and VisibleUntil are when sites show the file (#3253), each
	// an ISO 8601 time with its zone; naming neither is always.
	VisibleFrom, VisibleUntil *string
	// Admit judges the stored content before the resource exists (#3595): an
	// error deletes the content and is the create's. Nil judges nothing.
	Admit func(ctx context.Context, res *Resource) error
	// NextName is another name for the file when a file stored at the same
	// moment took its name. Nil refuses such a create as a conflict.
	NextName func(ctx context.Context) (string, error)
}

// admitted is Admit asked of res.
func (in NewResource) admitted(ctx context.Context, res *Resource) error {
	if in.Admit == nil {
		return nil
	}
	return in.Admit(ctx, res)
}

// CreateResource stores the blob, inserts the metadata row, and records the
// content as version 1 so the trail starts at the upload rather than at the
// first revision. A metadata failure removes the blob, so a failed create
// leaves nothing behind.
//
// An agent, and so a scheduled script, creates one through here too (#1487):
// it is the same record as one a person uploaded, with the same version trail.
func CreateResource(ctx context.Context, deps Deps, claims *Claims, in NewResource) (*Resource, error) {
	// Every new resource -- an upload, a write a tool or script made, an
	// extracted member -- is one operation with a span under its call (#1898).
	ctx, op := opsobs.Start(ctx, opsobs.OpResourceUpload)
	res, err := insertResource(ctx, deps, claims, in)
	op.End(ctx, err)
	return res, err
}

// insertResource is the create CreateResource counts.
func insertResource(ctx context.Context, deps Deps, claims *Claims, in NewResource) (*Resource, error) {
	if err := libscope.CheckExists(ctx, string(in.Scope), in.ScopeID); err != nil {
		return nil, err
	}
	times, err := parseTimes(nil, siteTimes{From: in.VisibleFrom, Until: in.VisibleUntil})
	if err != nil {
		return nil, err
	}
	id, err := GenerateID()
	if err != nil {
		return nil, fmt.Errorf("generating ID: %w", err)
	}

	uri := BuildURI(schemeOf(deps), in.Scope, in.ScopeID, in.Path, in.Filename)
	s3Key := BuildS3Key(in.Scope, in.ScopeID, id, in.Filename)

	// A stored type that disagrees with what the client sent is the one thing
	// an operator cannot reconstruct after the fact, so record the swap. Both
	// types trace back to a client-supplied value, so both are sanitized
	// before they reach the log.
	if in.MIMEType != in.DeclaredMIMEType {
		slog.Info("resource upload: content type detected from content",
			logKeyResourceID, id,
			"declared_mime_type", logsan.SanitizeForLog(in.DeclaredMIMEType),
			"stored_mime_type", logsan.SanitizeForLog(in.MIMEType),
		)
	}

	// The size is what the write reported, not what the caller declared: a
	// streamed body carries no length, so the bytes that reached storage are
	// the only account of how big the file is.
	stored, err := storeContent(ctx, deps, s3Key, in.Content, in.MIMEType)
	if err != nil {
		return nil, contentWriteError("resource upload", err)
	}

	// The subject is the principal that made the call and the address the person
	// whose authority it ran under: for a script's run, script:<name> and its
	// version's author, as every other surface records a run.
	decision, err := decideIndex(deps, indexpolicy.File{
		Path: in.Path, MIMEType: in.MIMEType, SizeBytes: stored.size,
		Scope: string(in.Scope), Origin: originOf(claims, in.Origin),
	}, in.Index)
	if err != nil {
		deps.dropContent(ctx, s3Key)
		return nil, err
	}
	res := Resource{
		ID: id, Scope: in.Scope, ScopeID: in.ScopeID,
		Path: in.Path, Filename: in.Filename, OriginalFilename: in.GivenName(),
		DisplayName: in.DisplayName, Description: in.Description,
		MIMEType: in.MIMEType, SizeBytes: stored.size,
		S3Key: s3Key, URI: uri, Tags: in.Tags,
		UploaderSub: claims.Sub, UploaderEmail: PersonAddress(*claims),
		IndexPolicy: string(decision.Policy), IndexPolicyExplicit: decision.Explicit && !in.IndexByRule,
	}
	res.VisibleFrom, res.VisibleUntil = times.Over(nil, nil)

	if err := in.admitted(ctx, &res); err != nil {
		deps.dropContent(ctx, s3Key)
		return nil, err
	}
	if err := insertNamed(ctx, deps, in, &res); err != nil {
		deps.dropContent(ctx, s3Key)
		if isTaken(err) {
			return nil, &conflictError{msg: "a resource with this library, folder, and filename already exists"}
		}
		slog.Error("resource upload: db insert failed", msgError, err)
		return nil, fmt.Errorf("saving resource metadata: %w", err)
	}

	saved := readBackCreated(ctx, deps, id, res)
	recordInitialVersion(ctx, deps, saved, claims, initialVersion{sha: stored.sha256, metadata: in.Metadata})
	noteProducer(ctx, deps, claims, producedby.Write{TargetID: saved.ID, Created: true, Version: 1})
	return saved, nil
}

// isTaken reports whether an insert failed because its folder holds the name.
func isTaken(err error) bool {
	return strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique")
}

// maxNames bounds the names one create tries.
const maxNames = 20

// insertNamed inserts the row of res, under the next name in gives while the
// one it has is taken.
func insertNamed(ctx context.Context, deps Deps, in NewResource, res *Resource) error {
	err := deps.Store.Insert(ctx, *res)
	for tried := 1; err != nil && isTaken(err) && in.NextName != nil && tried < maxNames; tried++ {
		if res.Filename, err = in.NextName(ctx); err != nil {
			return fmt.Errorf("finding another name: %w", err)
		}
		res.URI = BuildURI(schemeOf(deps), res.Scope, res.ScopeID, res.Path, res.Filename)
		err = deps.Store.Insert(ctx, *res)
	}
	if err != nil {
		return fmt.Errorf("inserting the row: %w", err)
	}
	return nil
}

// dropContent removes the stored content of a resource that is not to be.
func (d Deps) dropContent(ctx context.Context, key string) {
	if d.S3Client == nil {
		return
	}
	if err := d.S3Client.DeleteObject(context.WithoutCancel(ctx), d.S3Bucket, key); err != nil {
		slog.Warn("resource upload: content left behind", msgError, logsan.SanitizeForLog(err.Error()))
	}
}

// schemeOf is the URI scheme a deployment files its resources under.
func schemeOf(deps Deps) string {
	if deps.URIScheme == "" {
		return DefaultURIScheme
	}
	return deps.URIScheme
}

// readBackCreated re-reads the inserted row so the caller sees the stored
// timestamps. A read that fails falls back to the record as written, stamped
// now: the resource exists either way, and reporting the create as a failure
// because the read-back failed would be a lie about what happened.
func readBackCreated(ctx context.Context, deps Deps, id string, written Resource) *Resource {
	saved, err := deps.Store.Get(ctx, id)
	if err != nil || saved == nil {
		now := time.Now().UTC()
		written.CreatedAt = now
		written.UpdatedAt = now
		return &written
	}
	return saved
}

// recordInitialVersion records the created resource as version 1 so the trail
// starts at upload rather than at the first revision. A failure is logged, not
// surfaced: the upload succeeded and the resource is usable; the migration's
// backfill shape (a v1 row derived from the resource row) is exactly what a
// later repair would write.
func recordInitialVersion(ctx context.Context, deps Deps, res *Resource, claims *Claims, v initialVersion) {
	if deps.Versions == nil {
		return
	}
	if _, err := deps.Versions.AddRevision(ctx, Revision{
		ResourceID:    res.ID,
		MIMEType:      res.MIMEType,
		SizeBytes:     res.SizeBytes,
		S3Key:         res.S3Key,
		UploaderSub:   claims.Sub,
		UploaderEmail: PersonAddress(*claims),
		ContentSHA256: v.sha,
		Metadata:      v.metadata,
		Initial:       true,
	}); err != nil {
		slog.Warn("resource upload: recording initial version failed", msgError, err,
			logKeyResourceID, res.ID) // #nosec G706 -- server-generated ID
	}
}

// initialVersion is what version 1 records beyond the resource row: the
// content hash the write took, and what the writer said about the content.
type initialVersion struct {
	sha      string
	metadata map[string]any
}

// storedContent is what one write put in blob storage: how many bytes, and
// their hex SHA-256.
type storedContent struct {
	size   int64
	sha256 string
}

// storeContent streams content to blob storage under key and reports the
// number of bytes it wrote and their hash.
//
// A deployment with no blob client stores nothing, and still draws the body to
// its end and counts it: the caller's reader is a request body either way, and
// a record whose size disagreed with the content it was created from would be
// wrong in the one place nothing can recompute.
//
// The hash is taken from the bytes as the write draws them, so a file is
// hashed without being held: it is what tells a re-uploaded file from the one
// already stored (#1862).
func storeContent(ctx context.Context, deps Deps, key string, body io.Reader, mimeType string) (storedContent, error) {
	if body == nil {
		body = bytes.NewReader(nil)
	}
	digest := sha256.New()
	body = io.TeeReader(body, digest)
	if deps.S3Client == nil {
		n, err := io.Copy(io.Discard, body)
		if err != nil {
			return storedContent{}, fmt.Errorf("reading the content: %w", err)
		}
		return storedContent{size: n, sha256: hex.EncodeToString(digest.Sum(nil))}, nil
	}
	written, err := deps.S3Client.PutObjectStream(ctx, deps.S3Bucket, key, body, mimeType)
	if err != nil {
		return storedContent{}, err
	}
	return storedContent{size: written, sha256: hex.EncodeToString(digest.Sum(nil))}, nil
}

// contentWriteError separates the two ways a streamed write ends badly, which
// are opposite answers to whoever is uploading.
//
// A request the caller can fix -- the file passed the ceiling, or the form put
// a part behind the file -- travels intact, so the route can render it as the
// 400 it is. Anything else is the platform's: storage refused the object, or
// the body stopped arriving. Those read the same to the uploader (nothing was
// saved, try again) and the mechanism belongs in the log beside it rather than
// in the response.
func contentWriteError(what string, err error) error {
	if errors.Is(err, errUploadTooLarge) || errors.Is(err, errFilePartLast) {
		return err
	}
	slog.Error(what+": storing the content failed", msgError, err)
	return &storageError{msg: msgStorageRefused, cause: err}
}
