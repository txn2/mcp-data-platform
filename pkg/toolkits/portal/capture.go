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
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/handlertransport"
	"github.com/txn2/mcp-data-platform/internal/portal/assetcapture"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// actionCapture draws an asset as the caller sees it (#2980).
const actionCapture = "capture"

// maxCaptureDocument bounds the document a capture reads: a page or a deck is
// far under it.
const maxCaptureDocument = 16 << 20

// slideArg is capture's slide: a slide's number, counted from 1, as a number
// or a string of digits, or "all".
type slideArg struct {
	n   int
	all bool
}

// UnmarshalJSON reads every form the schema admits.
func (s *slideArg) UnmarshalJSON(b []byte) error {
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		s.n = n
		return nil
	}
	var str string
	if err := json.Unmarshal(b, &str); err != nil {
		return errors.New(`slide is a slide's number, counted from 1, or "all"`)
	}
	if strings.EqualFold(strings.TrimSpace(str), "all") {
		s.all = true
		return nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(str))
	if err != nil {
		return errors.New(`slide is a slide's number, counted from 1, or "all"`)
	}
	s.n = v
	return nil
}

// captureArgs are capture's and export's arguments. format is capture's
// picture format (png, jpeg, webp) and export's file format (html, pdf).
type captureArgs struct {
	Size  string    `json:"size,omitempty"`
	Slide *slideArg `json:"slide,omitempty"`
	// FullPage captures the page to its foot (#3066).
	FullPage bool `json:"full_page,omitempty"`
	// Options is how capture draws the page beyond its screen (#3029).
	sitecapture.Options
	// Resource is where export files its file (#3001); the caller's own
	// library, in exports/, when it is not given.
	Resource *toolkit.ResourceDestination `json:"resource,omitempty"`
}

// handleCapture draws an asset version as the portal shows it to the caller:
// the document its content route serves them, so a caller who cannot open
// the asset is refused as get refuses them, and a reader is shown the
// version readers are served.
func (t *Toolkit) handleCapture(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.AssetID == "" {
		return toolkit.ErrorResult("asset_id is required for capture action"), nil, nil
	}
	asset, refused := t.loadReadableAsset(ctx, input.AssetID)
	if refused != nil {
		return refused, nil, nil
	}
	if contenttype.Normalize(asset.ContentType) != contenttype.HTML {
		return toolkit.ErrorResult(fmt.Sprintf("capture draws an HTML asset, a page or a slide deck; %s is %s", asset.Name, asset.ContentType)), nil, nil
	}
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok || caller.UserID == "" {
		return toolkit.ErrorResult("capturing an asset needs a signed-in caller"), nil, nil
	}
	doc, err := t.servedDocument(ctx, caller, asset.ID, input.Version)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	req := assetcapture.Request{
		Document: doc, Size: input.Size, FullPage: input.FullPage, Look: sitecapture.Look{Options: input.Options},
		Undeclared: t.undeclaredRefs(ctx, asset.ID, string(doc), nil),
		Who:        sitecapture.Who(ctx, caller.Email),
	}
	if input.Slide != nil {
		req.Slide, req.All = input.Slide.n, input.Slide.all
	}
	got, filed, refusal := assetcapture.Filing{Lander: t.exportLander, Asset: asset.Name}.Capture(ctx, assetcapture.Default(), req, input.Resource)
	if refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	return captureResult(captured{AssetID: asset.ID, Result: got, Resource: filed}), nil, nil
}

// captured is what capture answers beside its pictures.
type captured struct {
	AssetID string `json:"asset_id"`
	*assetcapture.Result
	// Resource is where the picture was filed, with resource (#3131).
	Resource *toolkit.ResourceLanding `json:"resource,omitempty"`
}

// captureResult is the capture's answer: what was found, then each picture.
func captureResult(out captured) *mcp.CallToolResult {
	res, _, _ := toolkit.JSONResultTyped(out)
	for _, p := range out.Pictures {
		res.Content = append(res.Content, &mcp.ImageContent{Data: p.Image, MIMEType: p.ContentType})
	}
	return res
}

// servedDocument is the asset document its content route serves the caller:
// declared references rewritten to the addresses their grants serve.
func (t *Toolkit) servedDocument(ctx context.Context, caller mcpcontext.Caller, assetID string, version int) ([]byte, error) {
	route := "/api/v1/portal/assets/" + url.PathEscape(assetID) + "/content"
	if version > 0 {
		route = "/api/v1/portal/assets/" + url.PathEscape(assetID) + "/versions/" + strconv.Itoa(version) + "/content"
	}
	req, err := http.NewRequestWithContext(selfcall.With(ctx, caller), http.MethodGet, selfOrigin+route, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}
	resp, err := handlertransport.New(&t.self).RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("reading the asset: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCaptureDocument+1))
	if err != nil {
		return nil, fmt.Errorf("reading the asset: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound && version > 0:
		return nil, fmt.Errorf("asset %s has no version %d you can open", assetID, version)
	case resp.StatusCode != http.StatusOK:
		return nil, errors.New(portalRefusal("reading the asset", resp.StatusCode, body))
	case len(body) > maxCaptureDocument:
		return nil, fmt.Errorf("the asset is larger than a capture draws (%d MiB)", maxCaptureDocument>>20)
	}
	return bytes.Clone(body), nil
}
