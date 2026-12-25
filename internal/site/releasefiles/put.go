package releasefiles

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/contentenc"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
)

// Objects stores a file.
type Objects interface {
	PutObject(ctx context.Context, bucket, key string, body []byte, contentType string) error
}

// Place is where a site's files are stored.
type Place struct {
	Objects      Objects
	Bucket, Site string
}

// Put stores a file that Prepare took in, and its compressed forms.
func Put(ctx context.Context, at Place, in Input) (*site.File, error) {
	f := &site.File{Path: in.Path, SHA256: in.Sum, ContentType: site.ServedType(in.Path), Size: int64(len(in.Body)), StoredIn: in.StoredIn}
	if err := at.Objects.PutObject(ctx, at.Bucket, sitepath.ObjectKey(at.Site, *f, ""), in.Body, f.ContentType); err != nil {
		return nil, fmt.Errorf("putting the file: %w", err)
	}
	if !contentenc.Compressible(f.ContentType) || len(in.Body) < contentenc.MinBytes {
		return f, nil
	}
	var err error
	if f.GzipSize, err = at.variant(ctx, in.Body, *f, form{"gz", contentenc.Gzip}); err != nil {
		return nil, err
	}
	if f.BrotliSize, err = at.variant(ctx, in.Body, *f, form{"br", contentenc.Brotli}); err != nil {
		return nil, err
	}
	return f, nil
}

// form is a compressed form.
type form struct {
	name     string
	compress func([]byte) ([]byte, error)
}

// variant stores a compressed form when it saves enough to be worth serving,
// and reports its size, 0 for none.
func (at Place) variant(ctx context.Context, source []byte, f site.File, as form) (int64, error) {
	body, err := as.compress(source)
	if err != nil {
		return 0, err
	}
	if !contentenc.Worthwhile(len(source), len(body)) {
		return 0, nil
	}
	if err := at.Objects.PutObject(ctx, at.Bucket, sitepath.ObjectKey(at.Site, f, as.name), body, f.ContentType); err != nil {
		return 0, fmt.Errorf("putting the %s form: %w", as.name, err)
	}
	return int64(len(body)), nil
}
