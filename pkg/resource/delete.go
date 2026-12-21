package resource

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// ErrDeleteContent marks a delete that failed while removing the stored
// objects, before the record was touched.
//
// It is told apart from a failed record delete because the two leave the
// library in different states and the caller reports them differently: the
// content failure leaves the resource whole and readable, while a record
// failure leaves a row whose head object is gone.
var ErrDeleteContent = errors.New("deleting resource content")

// deleteRecorder audits a managed resource deleted, and who deleted it. One
// delete is one event, so a call that deletes several files leaves one per
// file (#3081). Its type is unexported to keep the package's surface; any
// value with the method is one.
type deleteRecorder interface {
	RecordDelete(ctx context.Context, res *Resource, by Claims)
}

// RecordDeleted audits res deleted by claims through the deps' recorder, when
// there is one. Every surface that deletes a file calls it after the delete,
// so each file deleted is one event whichever door it went through.
func (d Deps) RecordDeleted(ctx context.Context, res *Resource, claims Claims) {
	if d.DeleteRecorder != nil {
		d.DeleteRecorder.RecordDelete(ctx, res, claims)
	}
}

// DeleteResource removes a managed resource: the objects its content lives in,
// and then the record that points at them. The version rows go with the record
// (ON DELETE CASCADE).
//
// The blobs go first so a failure cannot leave a live object no row points at,
// which is the leak nothing afterwards can find.
//
// Notifying the consumers keyed on the deleted resource -- the MCP resource
// registration under its URI, the tables registered over its file -- is the
// caller's, because the two doors into this differ on when it happens: the REST
// route answers its client before it runs them, and a tool call runs them
// before it reports.
func DeleteResource(ctx context.Context, deps Deps, res *Resource) error {
	ctx, res, err := asStored(ctx, deps, res)
	if err != nil {
		return err
	}
	if err := deleteAllBlobs(ctx, deps, res); err != nil {
		return fmt.Errorf("removing the resource's stored objects: %w (%w)", err, ErrDeleteContent)
	}
	if err := deps.Store.Delete(ctx, res.ID); err != nil {
		return fmt.Errorf("deleting the resource record: %w", err)
	}
	return nil
}

// asStored is res as its row holds it, and the context to read its versions
// with. A script run held to an older version of the file (#2439) was shown
// that one, and what is deleted, or compared with an upload, is what is stored.
func asStored(ctx context.Context, deps Deps, res *Resource) (context.Context, *Resource, error) {
	if _, held := producedby.RunOf(ctx).Held(producedby.TargetResource, res.ID); !held {
		return ctx, res, nil
	}
	ctx = producedby.AsStored(ctx)
	stored, err := deps.Store.Get(ctx, res.ID)
	if err != nil {
		return ctx, nil, fmt.Errorf("reading the resource as it is stored: %w", err)
	}
	return ctx, stored, nil
}

// deleteAllBlobs removes the head blob and every recorded version's blob.
//
// The head is the one that must succeed: leaving it behind is a live object no
// row points at, and the caller reports the failure. Prior versions are
// best-effort — an already-superseded blob that resists deletion must not make
// the resource undeletable — and a failure is logged for reclamation.
func deleteAllBlobs(ctx context.Context, deps Deps, res *Resource) error {
	if deps.S3Client == nil {
		return nil
	}
	if err := deps.S3Client.DeleteObject(ctx, deps.S3Bucket, res.S3Key); err != nil {
		return fmt.Errorf("deleting resource blob: %w", err)
	}
	if deps.Versions == nil {
		return nil
	}
	versions, err := deps.Versions.ListVersions(ctx, res.ID)
	if err != nil {
		slog.Warn("resource delete: version list failed, prior version blobs left behind",
			msgError, err, logKeyResourceID, res.ID) // #nosec G706 -- server-generated ID
		return nil
	}
	for _, v := range versions {
		if v.S3Key == res.S3Key {
			continue // already deleted above
		}
		if err := deps.S3Client.DeleteObject(ctx, deps.S3Bucket, v.S3Key); err != nil {
			slog.Warn("resource delete: version blob not deleted", msgError, err,
				logKeyResourceID, res.ID, // #nosec G706 -- server-generated ID
				pathParamVersion, v.Version)
		}
	}
	deleteTiles(ctx, deps, res, versions)
	return nil
}

// deleteTiles removes every tile the resource ever had. A tile is stored
// beside the head blob it was drawn from, and each revision moves the head to
// a new directory, so a resource revised after it was drawn has tiles beside
// earlier versions' keys as well as the ones its row names (#1903). Deleting
// an object that was never written succeeds, so every place a tile could be
// is asked. Best-effort, like the prior versions' blobs.
func deleteTiles(ctx context.Context, deps Deps, res *Resource, versions []Version) {
	keys := make([]string, 0, len(versions))
	keys = append(keys, res.ThumbnailS3Key, res.ThumbnailDarkS3Key)
	keys = append(keys, tileKeysBeside(res.S3Key)...)
	for _, v := range versions {
		keys = append(keys, tileKeysBeside(v.S3Key)...)
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if err := deps.S3Client.DeleteObject(ctx, deps.S3Bucket, key); err != nil {
			slog.Warn("resource delete: tile not deleted", msgError, err,
				logKeyResourceID, res.ID) // #nosec G706 -- server-generated ID
		}
	}
}

// tileKeysBeside is where both variants of a tile drawn from the blob at
// s3Key are stored.
func tileKeysBeside(s3Key string) []string {
	return []string{ThumbnailKeyFor(s3Key, ThumbnailVariantLight), ThumbnailKeyFor(s3Key, ThumbnailVariantDark)}
}
