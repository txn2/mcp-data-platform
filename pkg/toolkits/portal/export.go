package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/handlertransport"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/internal/portal/toolschema"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// actionExport files an asset as a file that works outside the portal (#3001):
// a PDF the platform prints, or one self-contained HTML file.
const actionExport = "export"

// The formats export writes.
const (
	exportHTML = toolschema.ExportHTML
	exportPDF  = toolschema.ExportPDF
)

const (
	// maxExportBytes bounds the file an export reads back: the PDF and
	// standalone routes' own bounds are below it.
	maxExportBytes = 64 << 20
	// exportFolder is where an export lands in the caller's own library when
	// no destination is named.
	exportFolder = "exports"
	// standaloneNotices is the standalone route's header naming the files it
	// left as their URLs.
	standaloneNotices = "X-Standalone-Notices"
)

// SetExportLander gives manage_asset action=export the managed-resource
// lander it files exports through; without one export says what the
// deployment lacks.
func (t *Toolkit) SetExportLander(l toolkit.ResourceLander) { t.exportLander = l }

// exported is export's answer.
type exported struct {
	AssetID string `json:"asset_id"`
	Format  string `json:"format"`
	// Version is the version exported; 0 is the one the caller is served.
	Version  int                      `json:"version,omitempty"`
	Resource *toolkit.ResourceLanding `json:"resource"`
	// Download is a short-lived link to the file, when the deployment mints
	// them.
	Download *resourcedownload.Link `json:"download,omitempty"`
	// LeftAsURLs is each file a self-contained file could not inline, left
	// as its address.
	LeftAsURLs []json.RawMessage `json:"left_as_urls,omitempty"`
	Message    string            `json:"message"`
}

// handleExport reads the asset through the portal's own PDF or standalone
// route as the caller -- the same route, the same checks and the same
// inlining the portal's Download and PDF buttons use -- and files the result
// as a managed resource the caller can write.
func (t *Toolkit) handleExport(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	format, refusal := exportFormat(input.Format)
	if refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	if input.AssetID == "" {
		return toolkit.ErrorResult("asset_id is required for export action"), nil, nil
	}
	asset, refused := t.loadReadableAsset(ctx, input.AssetID)
	if refused != nil {
		return refused, nil, nil
	}
	if msg := exportableAs(asset, format); msg != "" {
		return toolkit.ErrorResult(msg), nil, nil
	}
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok || caller.UserID == "" {
		return toolkit.ErrorResult("exporting an asset needs a signed-in caller"), nil, nil
	}
	if t.exportLander == nil {
		return toolkit.ErrorResult("This deployment has no managed-resource library to file an export in."), nil, nil
	}
	return t.fileExport(ctx, caller, asset, format, input)
}

// fileExport checks the destination before anything is rendered, reads the
// export as the caller and files it there.
func (t *Toolkit) fileExport(ctx context.Context, caller mcpcontext.Caller, asset *portal.Asset, format string, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	dest := exportDestination(asset, format, input.Resource)
	if err := t.exportLander.CheckResourceDestination(ctx, dest); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	file, err := t.readExport(ctx, caller, asset.ID, format, input.Version)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	landing, err := t.exportLander.LandResource(ctx, dest, bytes.NewReader(file.body), file.contentType)
	if err != nil {
		return toolkit.ErrorResult("the export was made and not filed: " + err.Error()), nil, nil
	}
	out := exported{AssetID: asset.ID, Format: format, Version: input.Version, Resource: landing, LeftAsURLs: file.notices}
	out.Download, out.Message = t.exportLink(ctx, landing)
	return toolkit.JSONResultTyped(out)
}

// exportFormat is the format asked for, or why it is not one export writes.
func exportFormat(format string) (chosen, refusal string) {
	switch f := strings.ToLower(strings.TrimSpace(format)); f {
	case exportHTML, exportPDF:
		return f, ""
	}
	return "", `format is required for export: "pdf" (printed by the platform, scripts run and references inlined) or "html" (one self-contained file that opens from disk)`
}

// exportableAs is why asset is not exported as format, "" when it is.
func exportableAs(asset *portal.Asset, format string) string {
	ct := contenttype.Normalize(asset.ContentType)
	switch {
	case format == exportPDF && ct != contenttype.HTML:
		return fmt.Sprintf("export as pdf prints an HTML asset; %s is %s", asset.Name, asset.ContentType)
	case format == exportHTML && ct != contenttype.HTML && ct != contenttype.JSX:
		return fmt.Sprintf("export as html writes an HTML or JSX asset as one file; %s is %s", asset.Name, asset.ContentType)
	}
	return ""
}

// exportDestination is where the export is filed: the destination the caller
// named, its file name defaulting to the asset's with the format's extension,
// else the caller's own library under exports/.
func exportDestination(asset *portal.Asset, format string, named *toolkit.ResourceDestination) toolkit.ResourceDestination {
	dest := toolkit.ResourceDestination{Path: exportFolder}
	if named != nil {
		dest = *named
	}
	if strings.TrimSpace(dest.Filename) == "" {
		dest.Filename = exportFilename(asset.Name, format)
	}
	dest.DisplayName = asset.Name + " (" + strings.ToUpper(format) + ")"
	dest.Description = fmt.Sprintf("The asset %s exported as %s with manage_asset.", asset.Name, strings.ToUpper(format))
	return dest
}

// exportFilename is an asset's name as a file of format.
func exportFilename(name, format string) string {
	base := strings.TrimSpace(strings.TrimSuffix(name, path.Ext(name)))
	if base == "" {
		base = "asset"
	}
	return base + "." + format
}

// exportFile is what the portal's route answered.
type exportFile struct {
	body        []byte
	contentType string
	notices     []json.RawMessage
}

// readExport reads the asset's PDF or standalone file through the portal's
// own route as the caller.
func (t *Toolkit) readExport(ctx context.Context, caller mcpcontext.Caller, assetID, format string, version int) (*exportFile, error) {
	route := exportRoute(assetID, format, version)
	req, err := http.NewRequestWithContext(selfcall.With(ctx, caller), http.MethodGet, selfOrigin+route, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}
	resp, err := handlertransport.New(&t.self).RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("exporting the asset: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxExportBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading the export: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, exportRefused(format, version, resp.StatusCode, body)
	}
	if len(body) > maxExportBytes {
		return nil, fmt.Errorf("the export is larger than %d MiB", maxExportBytes>>20)
	}
	return &exportFile{body: body, contentType: exportContentType(format), notices: noticesOf(resp.Header.Get(standaloneNotices))}, nil
}

// exportRoute is the portal route that serves the asset as format.
func exportRoute(assetID, format string, version int) string {
	route := "/api/v1/portal/assets/" + url.PathEscape(assetID)
	if version > 0 {
		route += "/versions/" + strconv.Itoa(version)
	}
	if format == exportPDF {
		return route + "/pdf"
	}
	return route + "/standalone"
}

// exportContentType is the type a file of format is filed as.
func exportContentType(format string) string {
	if format == exportPDF {
		return "application/pdf"
	}
	return contenttype.HTML
}

// exportRefused is a route's refusal as the caller reads it.
func exportRefused(format string, version, status int, body []byte) error {
	switch {
	case status == http.StatusNotFound && version > 0:
		return fmt.Errorf("the asset has no version %d you can open", version)
	case status == http.StatusNotFound && format == exportPDF:
		// The asset was read above, so the route itself is what is missing.
		return errors.New("PDF export needs the platform's renderer, which this deployment does not run; format html still works")
	case status == http.StatusConflict || status == http.StatusUnprocessableEntity:
		var r struct {
			Reasons []string `json:"reasons"`
		}
		if json.Unmarshal(body, &r) == nil && len(r.Reasons) > 0 {
			return errors.New("the asset cannot be written as one file: " + strings.Join(r.Reasons, " "))
		}
	}
	return errors.New(portalRefusal("exporting the asset", status, body))
}

// noticesOf is the standalone route's notices header: URL-escaped JSON.
func noticesOf(header string) []json.RawMessage {
	if header == "" {
		return nil
	}
	raw, err := url.QueryUnescape(header)
	if err != nil {
		return nil
	}
	var out []json.RawMessage
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

// exportLink mints a short-lived link to the filed export, and says what the
// caller holds.
func (t *Toolkit) exportLink(ctx context.Context, landing *toolkit.ResourceLanding) (download *resourcedownload.Link, message string) {
	msg := fmt.Sprintf("Filed as %s (%s). Hand the reference to notify or a script to send it.", landing.Reference, landing.URI)
	if t.downloadLinks == nil || t.resourceWriter == nil {
		return nil, msg + " This deployment mints no download links; manage_resource action=download_link says why."
	}
	res, err := t.resourceWriter.Get(ctx, landing.ResourceID, refClaims(ctx))
	if err != nil {
		return nil, msg + " No download link was made: " + err.Error()
	}
	link, err := t.downloadLinks.Mint(res, "")
	if err != nil {
		return nil, msg + " No download link was made: " + err.Error()
	}
	return &link, msg + " " + downloadMessage(link.Expires)
}
