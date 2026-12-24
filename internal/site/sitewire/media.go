package sitewire

import (
	"context"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitegw"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// mediaFolders checks a folder a site mounts against the caller (#2591).
type mediaFolders struct{ reader *scriptsrc.Reader }

func libraryOf(m site.Mount) resource.ScopeFilter {
	return resource.ScopeFilter{Scope: resource.Scope(m.Scope), ScopeID: m.ScopeID}
}

// CheckFolder refuses a folder the caller may not read.
func (f mediaFolders) CheckFolder(ctx context.Context, m site.Mount) error {
	if err := f.reader.CheckFolder(ctx, libraryOf(m), m.Folder, resourcewrite.CallerClaims(ctx)); err != nil {
		return fmt.Errorf("mounting %s: %w", m.Prefix, err)
	}
	return nil
}

// mediaSource is what the gateway serves a mounted path from.
type mediaSource struct {
	store  *sitestore.Store
	reader *scriptsrc.Reader
}

// Mounts is the folders an environment serves.
func (m mediaSource) Mounts(ctx context.Context, siteID, env string) ([]site.Mount, error) {
	return m.store.ServedMedia(ctx, siteID, env)
}

// Find is the file at rel under a mount, read from the library's bucket by
// the key its record holds, never from the request.
func (m mediaSource) Find(ctx context.Context, mt site.Mount, rel string) (*sitegw.MediaFile, error) {
	res, err := m.reader.AtPath(ctx, libraryOf(mt), mt.Folder+"/"+rel)
	if err != nil || res == nil {
		return nil, err
	}
	blobs, bucket := m.reader.Blobs()
	from, until, err := m.times(ctx, res)
	if err != nil {
		return nil, err
	}
	return &sitegw.MediaFile{
		From: from, Until: until,
		Name: res.Filename, Original: res.DownloadName(), ContentType: res.MIMEType, ModTime: res.UpdatedAt,
		Object: blobserve.Object{Store: blobs, Bucket: bucket, Key: res.S3Key, Size: res.SizeBytes},
	}, nil
}

// times are when a file is served, moved from the database's clock onto this
// replica's (#3253), so replicas whose clocks differ agree.
func (m mediaSource) times(ctx context.Context, res *resource.Resource) (from, until time.Time, err error) {
	if res.VisibleFrom == nil && res.VisibleUntil == nil {
		return from, until, nil
	}
	asked := time.Now()
	now, err := m.store.Now(ctx)
	if err != nil {
		return from, until, fmt.Errorf("mounted file: %w", err)
	}
	// The clock was read between asking and now: a file starts by the later
	// and ends by the earlier.
	if res.VisibleFrom != nil {
		from = res.VisibleFrom.Add(time.Since(now))
	}
	if res.VisibleUntil != nil {
		until = res.VisibleUntil.Add(asked.Sub(now))
	}
	return from, until, nil
}
