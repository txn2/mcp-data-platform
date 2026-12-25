package resource

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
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

// trash keeps a deleted file until its days are up (#3349).
type trash interface {
	Put(ctx context.Context, res *Resource, by Claims) error
}

// Remove deletes a file as a person does: into Trash, where it keeps its
// versions, shares and details, or for good on a deployment with no Trash.
func (d Deps) Remove(ctx context.Context, res *Resource, by Claims) error {
	if d.Trash == nil {
		return DeleteResource(ctx, d, res)
	}
	if err := d.Trash.Put(ctx, res, by); err != nil {
		return fmt.Errorf("moving the resource to Trash: %w", err)
	}
	return nil
}

// DeleteResource removes a managed resource for good: the objects its content lives in,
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
	if err := deps.deleteHead(ctx, res); err != nil {
		return fmt.Errorf("removing the resource's stored objects: %w (%w)", err, ErrDeleteContent)
	}
	// Best-effort: a superseded blob that resists deletion must not make the
	// resource undeletable.
	if err := deps.deleteOthers(ctx, res); err != nil {
		slog.Warn("resource delete: earlier content left behind", msgError, logsan.SanitizeForLog(err.Error()),
			logKeyResourceID, res.ID) // #nosec G706 -- server-generated ID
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

// DeleteContent removes every stored object of a resource: its content, that
// of each earlier version, and every tile drawn of them. An error is something
// still stored, so the caller keeps the record to try again by (#3349).
func (d Deps) DeleteContent(ctx context.Context, res *Resource) error {
	if err := d.deleteHead(ctx, res); err != nil {
		return err
	}
	return d.deleteOthers(producedby.AsStored(ctx), res)
}

// deleteHead removes the content the resource has now. Leaving it behind is a
// live object no row points at, so its failure always stops a delete.
func (d Deps) deleteHead(ctx context.Context, res *Resource) error {
	if d.S3Client == nil {
		return nil
	}
	if err := d.S3Client.DeleteObject(ctx, d.S3Bucket, res.S3Key); err != nil {
		return fmt.Errorf("deleting resource blob: %w", err)
	}
	return nil
}

// deleteOthers removes the earlier versions' content and every tile the
// resource ever had, all it can. A tile is stored beside the head blob it was
// drawn from, and each revision moves the head to a new directory, so a
// resource revised after it was drawn has tiles beside earlier versions' keys
// as well as the ones its row names (#1903). Deleting an object that was never
// written succeeds, so every place a tile could be is asked.
func (d Deps) deleteOthers(ctx context.Context, res *Resource) error {
	if d.S3Client == nil || d.Versions == nil {
		return nil
	}
	versions, err := d.Versions.ListVersions(ctx, res.ID)
	if err != nil {
		return fmt.Errorf("listing the earlier versions: %w", err)
	}
	keys := append([]string{res.ThumbnailS3Key, res.ThumbnailDarkS3Key}, tileKeysBeside(res.S3Key)...)
	for _, v := range versions {
		keys = append(append(keys, v.S3Key), tileKeysBeside(v.S3Key)...)
	}
	done := map[string]bool{"": true, res.S3Key: true}
	var left []error
	for _, key := range keys {
		if done[key] {
			continue
		}
		done[key] = true
		if err := d.S3Client.DeleteObject(ctx, d.S3Bucket, key); err != nil {
			left = append(left, err)
		}
	}
	if len(left) == 0 {
		return nil
	}
	return fmt.Errorf("deleting earlier versions or tiles: %w", errors.Join(left...))
}

// tileKeysBeside is where both variants of a tile drawn from the blob at
// s3Key are stored.
func tileKeysBeside(s3Key string) []string {
	return []string{ThumbnailKeyFor(s3Key, ThumbnailVariantLight), ThumbnailKeyFor(s3Key, ThumbnailVariantDark)}
}
