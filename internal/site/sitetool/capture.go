package sitetool

import (
	"bytes"
	"context"
	"encoding/json"
	"path"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// CmdCapture draws a page of an environment (#2949).
const CmdCapture = "capture"

// captured is a captured page, answered with its picture beside it.
type captured struct {
	*sitecapture.Result
	// Resource is where the picture was filed.
	Resource *toolkit.ResourceLanding `json:"resource,omitempty"`
}

// capture draws the page in names and files its picture where in says to.
func (t *Tool) capture(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	if t.Captures == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment captures no pages"}
	}
	dest := in.Resource
	if dest != nil {
		named := *dest
		named.DisplayName = "Capture of " + in.Site + in.Path
		named.Description = "A page of the site " + in.Site + ", captured with manage_site."
		dest = &named
	}
	if err := t.checkDestination(ctx, dest); err != nil {
		return nil, err
	}
	got, err := t.Captures.Capture(ctx, actor, sitecapture.Request{
		Site: in.Site, Environment: in.Environment, Path: in.Path, Size: in.Size, FullPage: in.FullPage, Look: in.Look,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the service's own refusal is what the caller reads
	}
	out := captured{Result: got}
	if dest == nil {
		return out, nil
	}
	dest.Filename = pictureName(dest.Filename, got.ContentType)
	out.Resource, err = t.Lander.LandResource(ctx, *dest, bytes.NewReader(got.Image), got.ContentType)
	if err != nil {
		return nil, &sitesvc.RefusedError{Msg: "the page was captured and not filed: " + err.Error()}
	}
	return out, nil
}

// pictureName is a picture's file name with the extension of the format it
// was taken in (#3029): a name ending in another picture format's extension
// is given the right one, and any other name is kept as the caller gave it.
func pictureName(name, contentType string) string {
	want := sitecapture.Extension(contentType)
	ext := path.Ext(name)
	if want == "" || strings.EqualFold(ext, want) {
		return name
	}
	for _, other := range []string{".png", ".jpg", ".jpeg", ".webp"} {
		if strings.EqualFold(ext, other) {
			return strings.TrimSuffix(name, ext) + want
		}
	}
	return name
}

// checkDestination refuses a picture the caller could not file before it is
// drawn.
func (t *Tool) checkDestination(ctx context.Context, dest *toolkit.ResourceDestination) error {
	if dest == nil {
		return nil
	}
	if t.Lander == nil {
		return &sitesvc.RefusedError{Msg: "this deployment has no resource library to file the picture in"}
	}
	if err := t.Lander.CheckResourceDestination(ctx, *dest); err != nil {
		return &sitesvc.RefusedError{Msg: err.Error()}
	}
	return nil
}

// captureResult is a captured page's answer: what was found, then the picture.
func captureResult(c captured, body any) *mcp.CallToolResult {
	res, _, _ := jsonResult(body)
	res.Content = append(res.Content, &mcp.ImageContent{Data: c.Image, MIMEType: c.ContentType})
	return res
}

// captureSchema adds capture's arguments to the tool's.
func captureSchema(props map[string]any) {
	props["path"] = map[string]any{keyType: typString, keyDesc: "capture: the page's path, with its query and fragment if it has them (\"/blog/launch/\", or \"/app#/orders/42\" for a screen a page routes by its fragment; default \"/\")."}
	props["size"] = map[string]any{
		keyType: typString, keyEnum: []string{sitecapture.SizePhone, sitecapture.SizeDesktop},
		keyDesc: "capture: the screen, phone (390 px wide) or desktop (1280 px, the default).",
	}
	props["full_page"] = map[string]any{keyType: typBool, keyDesc: "capture: the whole page, down to 5000 px, in place of the first screen."}
	sitecapture.LookSchema(props, "capture: ")
	var resource map[string]any
	_ = json.Unmarshal([]byte(toolkit.ResourceDestinationSchema), &resource) //nolint:errcheck // a constant of this module
	resource[keyDesc] = "capture: also file the picture as a managed resource, to hand to a person; you must be able to write to the folder."
	props["resource"] = resource
}
