package shareview

import (
	"cmp"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/d2render"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/sharecache"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// problem is a read that did not work out: what a program is told, and for a
// person whether the thing is gone or the fault is ours.
type problem struct {
	status  int
	message string
	gone    bool
	// cause is what went wrong, for the log.
	cause error
}

func (e *problem) Error() string { return e.message }

func (e *problem) Unwrap() error { return e.cause }

const msgRetrieveFailed = "The content could not be loaded."

// errNoStorage and errNoCollections are faults of the deployment's set-up.
var (
	errNoStorage     = errors.New("content storage is not configured")
	errNoCollections = errors.New("collections are not configured")
)

// fail writes a problem.
func (p *Pages) fail(w http.ResponseWriter, r *http.Request, err error) {
	sharecache.Refuse(w)
	e, ok := errors.AsType[*problem](err)
	if !ok {
		e = &problem{status: http.StatusInternalServerError, message: "Something went wrong. Try again in a few minutes.", cause: err}
	}
	if e.gone {
		p.Guest.Deleted(w, r, e.status, e.message, from(r).share.CreatedBy)
		return
	}
	p.Guest.Failed(w, r, e.status, e.message, e.cause)
}

// unread is the problem of a record that could not be read: gone when there
// is none, and the platform's fault otherwise. A program gets the one answer
// it always got.
func unread(message string, err error) *problem {
	return &problem{status: http.StatusNotFound, message: message, gone: errors.Is(err, sql.ErrNoRows), cause: err}
}

// asset reads an asset as it is served: there, with storage configured, and at
// the version its application's release pins (#2411).
func (p *Pages) asset(r *http.Request, id string) (*portaldomain.Asset, error) {
	a, err := p.Assets.Get(r.Context(), id)
	switch {
	case err != nil:
		return nil, unread("Asset not found.", err)
	case a.DeletedAt != nil:
		return nil, &problem{status: http.StatusGone, message: "This asset has been deleted.", gone: true}
	case p.Objects == nil:
		return nil, &problem{status: http.StatusServiceUnavailable, message: "Content storage not configured.", cause: errNoStorage}
	}
	if a, err = portaldomain.Served(r.Context(), p.Versions, a); err != nil {
		return nil, &problem{status: http.StatusInternalServerError, message: msgRetrieveFailed, cause: err}
	}
	return a, nil
}

// read is an asset's stored content, its references rewritten for serving.
func (p *Pages) read(r *http.Request, a *portaldomain.Asset) ([]byte, error) {
	data, _, err := p.Objects.GetObject(r.Context(), a.S3Bucket, a.S3Key)
	if err != nil {
		return nil, &problem{status: http.StatusInternalServerError, message: msgRetrieveFailed, cause: err}
	}
	if p.Refs == nil {
		return data, nil
	}
	return p.Refs(r, a.ID, a.ContentType, data), nil
}

// serve answers an asset's content: binary content by range, with or without a
// Range header (#1833, #2395), and text, which is rewritten as it is served,
// read whole. A record that names no type takes the one stored with the file.
func (p *Pages) serve(w http.ResponseWriter, r *http.Request, id string) {
	a, err := p.asset(r, id)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	file := blobserve.Object{Store: p.Objects, Bucket: a.S3Bucket, Key: a.S3Key}
	if ServeRanged(w, r, blobserve.Options{Name: a.Name, ContentType: a.ContentType, ModTime: a.UpdatedAt}, file) {
		return
	}
	data, err := p.read(r, a)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	if d2render.Serve(w, r, a.Name, a.ContentType, data) {
		return
	}
	blobserve.Serve(w, r, blobserve.Options{
		Name: a.Name, ContentType: a.ContentType, ModTime: a.UpdatedAt, Data: data, Revalidate: contenttype.IsTextual(a.ContentType),
	})
}

// ServeRanged answers binary content by range and reports whether it did. Text
// is not served this way.
func ServeRanged(w http.ResponseWriter, r *http.Request, opts blobserve.Options, file blobserve.Object) bool {
	if opts.ContentType == "" || contenttype.IsTextual(opts.ContentType) {
		return false
	}
	return blobserve.ServeRanged(w, r, opts, file)
}

func (p *Pages) assetContent(w http.ResponseWriter, r *http.Request) {
	share := from(r).share
	if share.AssetID == "" {
		p.unknown(w, r, http.StatusBadRequest, "Not an asset share.")
		return
	}
	p.serve(w, r, share.AssetID)
}

func (p *Pages) itemContent(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.collectionOf(w, r); ok {
		p.serve(w, r, r.PathValue(pathAsset))
	}
}

// unknown is an address under a real link that leads nowhere.
func (p *Pages) unknown(w http.ResponseWriter, r *http.Request, status int, message string) {
	sharecache.Refuse(w)
	p.Guest.Nowhere(w, r, status, message)
}

func (p *Pages) assetThumbnail(w http.ResponseWriter, r *http.Request) {
	p.thumbnailOf(w, r, from(r).share.AssetID)
}

func (p *Pages) itemThumbnail(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.collectionOf(w, r); ok {
		p.thumbnailOf(w, r, r.PathValue(pathAsset))
	}
}

func (p *Pages) thumbnailOf(w http.ResponseWriter, r *http.Request, id string) {
	if id == "" {
		http.NotFound(w, r)
		return
	}
	a, err := p.Assets.Get(r.Context(), id)
	if err != nil || a.DeletedAt != nil {
		http.NotFound(w, r)
		return
	}
	p.picture(w, r, a.S3Bucket, a.ThumbnailS3Key)
}

func (p *Pages) collectionThumbnail(w http.ResponseWriter, r *http.Request) {
	share := from(r).share
	if share.CollectionID == "" || p.Collections == nil {
		http.NotFound(w, r)
		return
	}
	c, err := p.Collections.Get(r.Context(), share.CollectionID)
	if err != nil || c.DeletedAt != nil {
		http.NotFound(w, r)
		return
	}
	p.picture(w, r, p.Bucket, c.ThumbnailS3Key)
}

// picture writes a thumbnail, cached as far as the share's access mode allows
// (#1070). Every failure is a 404: a reader cannot act on the difference
// between no picture and no storage.
func (p *Pages) picture(w http.ResponseWriter, r *http.Request, bucket, key string) {
	if key == "" || p.Objects == nil {
		http.NotFound(w, r)
		return
	}
	data, contentType, err := p.Objects.GetObject(r.Context(), bucket, key)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	share := from(r).share
	sharecache.Thumbnail(w, share.AccessMode, share.ExpiresAt, time.Now())
	blobserve.Serve(w, r, blobserve.Options{Name: "thumbnail.png", ContentType: cmp.Or(contentType, "image/png"), Data: data})
}
