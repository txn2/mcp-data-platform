package sitewire

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitegw"
	"github.com/txn2/mcp-data-platform/internal/site/sitemounts"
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

// examples is how many names a folder is shown with.
const examples = 3

// Look is what the caller finds in a folder the site shows (#3390).
func (f mediaFolders) Look(ctx context.Context, m site.Mount) (sitemounts.Seen, error) {
	names, total, err := f.reader.Look(ctx, libraryOf(m), m.Folder, resourcewrite.CallerClaims(ctx), examples)
	switch {
	case errors.Is(err, scriptsrc.ErrClosed):
		return sitemounts.Seen{State: sitemounts.StateClosed}, nil
	case errors.Is(err, scriptsrc.ErrNotFound):
		return sitemounts.Seen{State: sitemounts.StateGone}, nil
	case err != nil:
		return sitemounts.Seen{}, err
	}
	return sitemounts.Seen{State: sitemounts.StateOpen, Files: total, Examples: names}, nil
}

// Files are the files of a folder the caller can open, none for another.
func (f mediaFolders) Files(ctx context.Context, m site.Mount) (map[string]string, error) {
	files, err := f.reader.Folder(ctx, libraryOf(m), m.Folder, resourcewrite.CallerClaims(ctx))
	if errors.Is(err, scriptsrc.ErrNotFound) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(files))
	for _, one := range files {
		out[one.Path] = one.Resource.ID
	}
	return out, nil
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
