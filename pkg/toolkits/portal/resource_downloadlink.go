package portal

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// resourceActionDownloadLink hands back a short-lived link anybody holding it
// can download a file from (#2847): what a connection that takes a file by URL
// is given, so the file never has to be encoded into a call.
const resourceActionDownloadLink = "download_link"

// DownloadLinks mints download links (resourcedownload.Service).
type DownloadLinks interface {
	Mint(ctx context.Context, res *resource.Resource, expires string) (resourcedownload.Link, error)
	// MintZip mints one link to a zip of several files (#3089).
	MintZip(ctx context.Context, z resourcedownload.Zip, expires string) (resourcedownload.Link, error)
}

// SetDownloadLinks gives manage_resource action=download_link its minter;
// without one the action says what the deployment lacks.
func (t *Toolkit) SetDownloadLinks(d DownloadLinks) {
	t.downloadLinks = d
}

// downloadLinkOutput is a link as the caller is handed it.
type downloadLinkOutput struct {
	resourcedownload.Link
	Reference   string `json:"reference"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Message     string `json:"message"`
}

// handleDownloadLink mints a link to the file a reference or an address
// names, which the caller must be able to read.
func (t *Toolkit) handleDownloadLink(ctx context.Context, input manageResourceInput) (*mcp.CallToolResult, any, error) {
	if t.downloadLinks == nil {
		return toolkit.ErrorResult(resourcedownload.ErrUnavailable.Error()), nil, nil
	}
	if batch := batchOf(input); batch.Several() || strings.TrimSpace(input.Folder) != "" {
		return t.handleZipLink(ctx, batch, input.Expires)
	}
	res, refusal := t.readableResource(ctx, input)
	if refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	link, err := t.downloadLinks.Mint(ctx, res, strings.TrimSpace(input.Expires))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(downloadLinkOutput{
		Link: link, Reference: knowledgepage.EntityRef{TargetType: knowledgepage.RefTargetResource, ResourceID: res.ID}.URN(),
		Filename:    res.Filename,
		ContentType: res.MIMEType, SizeBytes: res.SizeBytes,
		Message: downloadMessage(&link),
	})
}

// readableResource is the file input names by reference or by address, as
// the caller may read it, or the refusal.
func (t *Toolkit) readableResource(ctx context.Context, input manageResourceInput) (res *resource.Resource, refusal string) {
	claims := t.fileClaims(ctx)
	if ref := strings.TrimSpace(input.Reference); ref != "" {
		id, err := parseResourceReference(ref)
		if err != nil {
			return nil, err.Error()
		}
		res, err := t.resourceWriter.Get(ctx, id, claims)
		if errors.Is(err, resource.ErrNoSuchResource) {
			return nil, "Nothing you can read is filed under " + ref + "."
		}
		if err != nil {
			return nil, err.Error()
		}
		return res, ""
	}
	if err := resourcebatch.RequireAddress(input.Path, input.Filename); err != nil {
		return nil, err.Error()
	}
	res, uri, err := t.resourceWriter.Locate(ctx, addressOf(input), claims)
	if err != nil {
		return nil, err.Error()
	}
	if res == nil {
		return nil, "Nothing you can read is filed at " + uri + "."
	}
	return res, ""
}

// downloadMessage says how long the link works and for whom.
func downloadMessage(link *resourcedownload.Link) string {
	until := "until its first full download or expires_at, whichever comes first (a HEAD request or a byte-range " +
		"read does not count as the download)"
	if link.Expires == resourcedownload.SixHours {
		until = "until expires_at"
	}
	serves := "the file as it is when downloaded."
	if link.Version > 0 {
		serves = fmt.Sprintf("version %d of it, the one this run was approved to read.", link.Version)
	}
	return "Anybody holding url can download this file, with no sign-in, " + until + ". Pass it to the connection " +
		"or service that needs the file; it serves " + serves
}

// handleZipLink mints one link to a zip of the files, or the folder, a call
// names (#3089).
func (t *Toolkit) handleZipLink(ctx context.Context, batch resourcebatch.Request, expires string) (*mcp.CallToolResult, any, error) {
	lookup := resourcebatch.Lookup{Finder: t.resourceWriter, ParseRef: parseResourceReference}
	sel, refusal := resourcebatch.SelectZip(ctx, t.fileClaims(ctx), lookup, t.resourceWriter, batch)
	if refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	link, err := t.downloadLinks.MintZip(ctx, sel.Zip, strings.TrimSpace(expires))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(sel.Answer(link))
}
