package assetcapture

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Filing is a capture's picture filed as a managed resource (#3131): the
// resource destination manage_asset export takes.
type Filing struct {
	// Lander checks and files the picture; nil where the deployment has no
	// managed-resource library.
	Lander toolkit.ResourceLander
	// Asset is the captured asset's name, which the picture is named and
	// described after.
	Asset string
}

// Capture draws req with with and, given dest, files the picture there. The
// destination is checked before anything is drawn. A refusal is the caller's
// to read.
func (f Filing) Capture(ctx context.Context, with *Service, req Request, dest *toolkit.ResourceDestination) (*Result, *toolkit.ResourceLanding, string) {
	if dest != nil {
		var refusal string
		if dest, refusal = f.Destination(ctx, *dest, req); refusal != "" {
			return nil, nil, refusal
		}
	}
	got, err := with.Capture(ctx, req)
	if err != nil {
		return nil, nil, err.Error()
	}
	if dest == nil {
		return got, nil, ""
	}
	filed, err := f.File(ctx, *dest, got)
	if err != nil {
		return nil, nil, err.Error()
	}
	return got, filed, ""
}

// Destination is where a capture files its picture: dest, its file name
// defaulting to the asset's with the picture format's extension. It is
// checked before anything is drawn, so a caller who cannot write there is
// refused with nothing drawn. A capture that makes several pictures files
// none, so it is refused too. The refusal is the caller's to read.
func (f Filing) Destination(ctx context.Context, dest toolkit.ResourceDestination, req Request) (filed *toolkit.ResourceDestination, refusal string) {
	if f.Lander == nil {
		return nil, "This deployment has no managed-resource library to file a capture in."
	}
	if req.All || req.FullPage {
		return nil, "resource files one picture: capture one slide or one screen, without slide=all or full_page"
	}
	if strings.TrimSpace(dest.Filename) == "" {
		base := strings.TrimSpace(strings.TrimSuffix(f.Asset, path.Ext(f.Asset)))
		dest.Filename = cmp.Or(base, "asset") + sitecapture.Extension("image/"+cmp.Or(req.Look.Format, sitecapture.FormatPNG))
	}
	dest.DisplayName = "Capture of " + f.Asset
	dest.Description = fmt.Sprintf("The asset %s captured as a picture with manage_asset.", f.Asset)
	if err := f.Lander.CheckResourceDestination(ctx, dest); err != nil {
		return nil, err.Error()
	}
	return &dest, ""
}

// File files the capture's one picture at dest, named for the format it
// holds: the renderer takes a PNG too large for a reader as a JPEG. A second
// capture to the same address records the next version of the same file.
func (f Filing) File(ctx context.Context, dest toolkit.ResourceDestination, got *Result) (*toolkit.ResourceLanding, error) {
	if len(got.Pictures) != 1 {
		return nil, fmt.Errorf("the asset was captured as %d pictures and none was filed: resource files one picture", len(got.Pictures))
	}
	p := got.Pictures[0]
	if ext := sitecapture.Extension(p.ContentType); ext != "" && !strings.EqualFold(path.Ext(dest.Filename), ext) {
		dest.Filename = strings.TrimSuffix(dest.Filename, path.Ext(dest.Filename)) + ext
	}
	landing, err := f.Lander.LandResource(ctx, dest, bytes.NewReader(p.Image), p.ContentType)
	if err != nil {
		return nil, fmt.Errorf("the asset was captured and not filed: %w", err)
	}
	return landing, nil
}
