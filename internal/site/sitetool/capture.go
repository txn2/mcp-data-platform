package sitetool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// Resource is where the picture was filed, the first of several.
	Resource *toolkit.ResourceLanding `json:"resource,omitempty"`
	// Resources is where each picture was filed, when there are several.
	Resources []*toolkit.ResourceLanding `json:"resources,omitempty"`
}

// picture is one picture of a capture, as it is answered and filed.
type picture struct {
	image       []byte
	contentType string
}

// images is every picture of got, in order.
func images(got *sitecapture.Result) []picture {
	if len(got.Pictures) == 0 {
		return []picture{{got.Image, got.ContentType}}
	}
	out := make([]picture, 0, len(got.Pictures))
	for _, p := range got.Pictures {
		out = append(out, picture{p.Image, p.ContentType})
	}
	return out
}

// PathList is a list of paths, sent as a list or as a string holding one
// (#3245).
type PathList []string

// UnmarshalJSON reads a list of paths, or a string of JSON holding one.
func (p *PathList) UnmarshalJSON(data []byte) error {
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*p = list
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		if err := json.Unmarshal([]byte(text), &list); err == nil {
			*p = list
			return nil
		}
	}
	return errors.New(`paths is a list of paths; send it as a list, such as ["/", "/guides/"]`)
}

// capture draws the page in names and files its picture where in says to.
func (t *Tool) capture(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	if t.Captures == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment captures no pages"}
	}
	if in.Paths != nil {
		return t.captureMany(ctx, actor, in)
	}
	if in.Pictures != nil && !*in.Pictures {
		return nil, &sitesvc.RefusedError{Msg: "pictures: false is for a capture of paths; name the page in paths"}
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
		Site: in.Site, Environment: in.Environment, Path: in.Path, Size: in.Size, Sizes: in.Sizes, FullPage: in.FullPage, Look: in.Look,
		AllowWrites: in.AllowWrites,
	})
	if err != nil {
		return nil, err
	}
	out := captured{Result: got}
	if dest == nil {
		return out, nil
	}
	filed, err := t.file(ctx, *dest, images(got))
	if err != nil {
		return nil, err
	}
	out.Resource = filed[0]
	if len(filed) > 1 {
		out.Resources = filed
	}
	return out, nil
}

// captureMany draws several pages in one call (#3245).
func (t *Tool) captureMany(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	switch {
	case in.Path != "":
		return nil, &sitesvc.RefusedError{Msg: "path and paths together: send the pages in paths alone"}
	case in.Resource != nil:
		return nil, &sitesvc.RefusedError{Msg: "resource files the picture of one page; capture one path to file it"}
	}
	return t.Captures.CaptureMany(ctx, actor, sitecapture.ManyRequest{
		Site: in.Site, Environment: in.Environment, Size: in.Size, Sizes: in.Sizes, FullPage: in.FullPage, Look: in.Look,
		AllowWrites: in.AllowWrites,
		Paths:       in.Paths, NoPictures: in.Pictures != nil && !*in.Pictures,
	})
}

// manyResult is a capture of several pages: what was found, then, unless
// pictures is false, each picture after a line naming its path and size.
func manyResult(m *sitecapture.Many) *mcp.CallToolResult {
	res, _, _ := jsonResult(m)
	if !m.Pictures {
		return res
	}
	labels := m.Labels()
	n := 0
	for _, got := range m.Results {
		if got == nil {
			continue
		}
		for _, p := range images(got) {
			res.Content = append(res.Content,
				&mcp.TextContent{Text: fmt.Sprintf("Picture %d: %s", n+1, labels[n])},
				&mcp.ImageContent{Data: p.image, MIMEType: p.contentType})
			n++
		}
	}
	return res
}

// file files each picture at dest, the ones after the first under its name
// with -2, -3 and so on before the extension.
func (t *Tool) file(ctx context.Context, dest toolkit.ResourceDestination, pictures []picture) ([]*toolkit.ResourceLanding, error) {
	name, title := dest.Filename, dest.DisplayName
	filed := make([]*toolkit.ResourceLanding, 0, len(pictures))
	for i, p := range pictures {
		dest.Filename = pictureName(name, p.contentType)
		if i > 0 {
			ext := path.Ext(dest.Filename)
			dest.Filename = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(dest.Filename, ext), i+1, ext)
			dest.DisplayName = fmt.Sprintf("%s (%d)", title, i+1)
		}
		landed, err := t.Lander.LandResource(ctx, dest, bytes.NewReader(p.image), p.contentType)
		if err != nil {
			msg := "the page was captured and not filed: "
			if i > 0 {
				msg = fmt.Sprintf("the page was captured, and %d of its %d pictures were filed: ", i, len(pictures))
			}
			return nil, &sitesvc.RefusedError{Msg: msg + err.Error()}
		}
		filed = append(filed, landed)
	}
	return filed, nil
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

// captureResult is a captured page's answer: what was found, then each
// picture.
func captureResult(c captured, body any) *mcp.CallToolResult {
	res, _, _ := jsonResult(body)
	for _, p := range images(c.Result) {
		res.Content = append(res.Content, &mcp.ImageContent{Data: p.image, MIMEType: p.contentType})
	}
	return res
}

// captureSchema adds capture's arguments to the tool's.
func captureSchema(props map[string]any) {
	props["path"] = map[string]any{keyType: typString, keyDesc: "capture: the page's path, with its query and fragment if it has them (\"/blog/launch/\", or \"/app#/orders/42\" for a screen a page routes by its fragment; default \"/\"). Several pages in one call: paths."}
	sizes := []string{sitecapture.SizePhone, sitecapture.SizeTablet, sitecapture.SizeDesktop}
	props["size"] = map[string]any{
		keyType: typString, keyEnum: sizes,
		keyDesc: "capture: the screen, phone (390 px wide), tablet (820 px) or desktop (1280 px, the default).",
	}
	props["sizes"] = map[string]any{
		keyType: "array", "minItems": 1, "maxItems": len(sizes), "items": map[string]any{keyType: typString, keyEnum: sizes},
		keyDesc: "capture, in place of size: several screens in one call, one picture of each ([\"phone\", \"desktop\"]).",
	}
	props["full_page"] = map[string]any{keyType: typBool, keyDesc: fmt.Sprintf("capture: the whole page in place of its first screen. A page longer than %d px comes as several pictures, at most %d in all, each with the y it starts at. Not with clip or clip_selector.", sitecapture.PartHeight, sitecapture.MaxPictures)}
	sitecapture.LookSchema(props, "capture: ")
	props["pictures"] = map[string]any{keyType: typBool, keyDesc: "capture with paths and accessibility: true: false returns each page's accessibility totals and problems with no picture (default true). Each page still counts against your captures a minute."}
	props["allow_writes"] = map[string]any{keyType: typBool, keyDesc: "capture on dev only: the page's writes to its own application endpoints run as you (a form's save writes its row), and those to /endpoints/<name> at the platform's address as a visitor's, where the endpoint's allowed_origins lists the dev address; each is listed in writes with its status, every other write is still refused. A submission made this way is stored as a real one, so fill values the person can find and remove. The answer's drawn_at is the address the page was drawn at, and settled is false for a page still busy at the deadline, drawn as it stood."}
	var resource map[string]any
	_ = json.Unmarshal([]byte(toolkit.ResourceDestinationSchema), &resource)
	resource[keyDesc] = "capture: also file the picture as a managed resource, to hand to a person; you must be able to write to the folder."
	props["resource"] = resource
}
