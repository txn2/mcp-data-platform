package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/portal/assetcapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

type captureDrawer struct {
	pages []headless.Page
	// tall is how long the page is, of one screen when zero.
	tall int
}

func (d *captureDrawer) Shot(_ context.Context, p headless.Page) (*headless.Shot, error) {
	d.pages = append(d.pages, p)
	if p.FullHeight > 0 && d.tall > 0 {
		shot := &headless.Shot{ContentType: "image/png", PageWidth: p.Width, PageHeight: d.tall, Failed: []headless.FailedFile{}}
		for y := 0; y < d.tall; y += p.PartHeight {
			shot.Parts = append(shot.Parts, headless.Part{Image: []byte("png"), ContentType: "image/png", Y: y, PageHeight: d.tall, Width: p.Width, Height: min(p.PartHeight, d.tall-y)})
		}
		shot.Image, shot.Width, shot.Height = shot.Parts[0].Image, p.Width, shot.Parts[0].Height
		return shot, nil
	}
	contentType := "image/png"
	if p.Format != "" {
		contentType = "image/" + p.Format
	}
	return &headless.Shot{Image: []byte("png"), ContentType: contentType, Width: p.Width, Height: p.Height, PageWidth: p.Width, Failed: []headless.FailedFile{}}, nil
}

func captureToolkit(t *testing.T, contentType string, stub *portalStub) (*Toolkit, *captureDrawer) {
	t.Helper()
	assets := newInMemoryAssetStore()
	require.NoError(t, assets.Insert(context.Background(), portal.Asset{
		ID: shareAssetID, OwnerID: ownerID, OwnerEmail: ownerEmail, Name: "Launch page", ContentType: contentType,
	}))
	tk := New(Config{Name: "test", S3Bucket: "b", AssetStore: assets})
	tk.SetSelfHandler(stub)
	d := &captureDrawer{}
	assetcapture.Default().Bind(d, func(string, http.Header) (headless.File, bool) { return headless.File{}, false }, tilepage.CaptureRoutes{})
	// The limit is the replica's, so it would count the captures of every test
	// and every repeat of one.
	capturegate.Shared().SetPerMinute(1 << 20)
	t.Cleanup(func() {
		assetcapture.Default().Bind(nil, nil, tilepage.CaptureRoutes{})
		capturegate.Shared().SetPerMinute(0)
	})
	return tk, d
}

func ownerCaller() context.Context {
	return mcpcontext.WithCaller(ownerCtx(), mcpcontext.Caller{UserID: ownerID, Email: ownerEmail})
}

func TestCapture_DrawsWhatTheContentRouteServes(t *testing.T) {
	stub := &portalStub{status: http.StatusOK, answer: `<!DOCTYPE html><html><head></head><body><img src="mcp://global/brand/logo.png"></body></html>`}
	tk, d := captureToolkit(t, "text/html", stub)

	res := callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Size: "phone"})
	require.False(t, res.IsError, resultText(t, res))
	assert.Equal(t, "/api/v1/portal/assets/"+shareAssetID+"/content", stub.path, "read through the content route, as the caller")
	assert.Equal(t, ownerID, stub.caller.UserID)
	out := decodeResult(t, res)
	assert.Equal(t, shareAssetID, out["asset_id"])
	assert.Equal(t, "phone", out["size"])
	pictures, _ := out["pictures"].([]any)
	require.Len(t, pictures, 1)
	failed, _ := pictures[0].(map[string]any)["failed"].([]any)
	require.Len(t, failed, 1)
	assert.Equal(t, map[string]any{"url": "mcp://global/brand/logo.png", "reason": "not declared"}, failed[0], "an undeclared reference is a failed load")
	require.Len(t, res.Content, 2)
	img, ok := res.Content[1].(*mcp.ImageContent)
	require.True(t, ok)
	assert.Equal(t, "image/png", img.MIMEType)
	assert.Equal(t, 390, d.pages[0].Width)

	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Version: 2, Slide: &slideArg{all: true}})
	assert.Contains(t, decodeResult(t, res)["notes"], "This asset is not a slide deck, so it was drawn as one page.")
	assert.Equal(t, "/api/v1/portal/assets/"+shareAssetID+"/versions/2/content", stub.path)
}

// TestCapture_FullPageReturnsEveryPicture: a page longer than one picture
// holds is several images, each described by where it starts, and full_page is
// refused with what asks for a part of the page (#3066).
func TestCapture_FullPageReturnsEveryPicture(t *testing.T) {
	tk, d := captureToolkit(t, "text/html", &portalStub{status: http.StatusOK, answer: "<p>x</p>"})
	d.tall = 14000

	res := callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Size: "phone", FullPage: true})
	require.False(t, res.IsError, resultText(t, res))
	pictures, _ := decodeResult(t, res)["pictures"].([]any)
	require.Len(t, pictures, 3)
	require.Len(t, res.Content, 4, "the answer and an image for each picture")
	next := 0.0
	for _, p := range pictures {
		one, _ := p.(map[string]any)
		y, _ := one["y"].(float64)
		height, _ := one["height"].(float64)
		assert.InDelta(t, next, y, 0)
		next = y + height
	}
	assert.InDelta(t, 14000, next, 0)

	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, FullPage: true, Slide: &slideArg{all: true}})
	assert.Contains(t, resultText(t, res), "give full_page or slide, not both")
}

func TestCapture_Refusals(t *testing.T) {
	stub := &portalStub{status: http.StatusOK, answer: "<p>x</p>"}
	tk, _ := captureToolkit(t, "text/html", stub)

	res := callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture})
	assert.Contains(t, resultText(t, res), "asset_id is required")

	get := callManage(strangerCtx(), t, tk, manageAssetInput{Action: actionGet, AssetID: shareAssetID})
	got := callManage(strangerCtx(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID})
	require.True(t, got.IsError)
	assert.Equal(t, resultText(t, get), resultText(t, got), "refused as get refuses")

	res = callManage(ownerCtx(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID})
	assert.Contains(t, resultText(t, res), "needs a signed-in caller")

	stub.status, stub.answer = http.StatusNotFound, `{"detail":"gone"}`
	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Version: 9})
	assert.Contains(t, resultText(t, res), "has no version 9 you can open")
	stub.status = http.StatusForbidden
	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID})
	assert.True(t, res.IsError)

	md, _ := captureToolkit(t, "text/markdown", &portalStub{status: http.StatusOK})
	res = callManage(ownerCaller(), t, md, manageAssetInput{Action: actionCapture, AssetID: shareAssetID})
	assert.Contains(t, resultText(t, res), "capture draws an HTML asset")

	stub.status = http.StatusOK
	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Size: "watch"})
	assert.Contains(t, resultText(t, res), "size is phone, tablet, desktop or a width and height")

	stub.answer = strings.Repeat("x", maxCaptureDocument+1)
	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID})
	assert.Contains(t, resultText(t, res), "larger than a capture draws")
}

// TestSlideArg reads every form the schema admits for slide.
func TestSlideArg(t *testing.T) {
	for raw, want := range map[string]slideArg{`3`: {n: 3}, `"3"`: {n: 3}, `"all"`: {all: true}, `"ALL"`: {all: true}} {
		var in captureArgs
		require.NoError(t, json.Unmarshal([]byte(`{"slide":`+raw+`}`), &in), raw)
		assert.Equal(t, want, *in.Slide, raw)
	}
	for _, raw := range []string{`"three"`, `true`} {
		var in captureArgs
		assert.Error(t, json.Unmarshal([]byte(`{"slide":`+raw+`}`), &in), raw)
	}
}

// A capture given a resource files its one picture there (#3131): the
// destination export takes, named after the asset with the picture's
// extension, checked before anything is drawn.
func TestCapture_FilesThePictureAsAResource(t *testing.T) {
	stub := &portalStub{status: http.StatusOK, answer: "<p>card</p>"}
	tk, l, _ := exportToolkit(t, "text/html", stub)
	d := &captureDrawer{}
	assetcapture.Default().Bind(d, func(string, http.Header) (headless.File, bool) { return headless.File{}, false }, tilepage.CaptureRoutes{})

	dest := &toolkit.ResourceDestination{Path: "cards", Filename: "weekly.png"}
	res := callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Resource: dest})
	require.False(t, res.IsError, resultText(t, res))
	assert.Equal(t, "cards", l.dest.Path)
	assert.Equal(t, "weekly.png", l.dest.Filename)
	assert.Equal(t, "Capture of Launch page", l.dest.DisplayName)
	assert.Equal(t, "png", l.body)
	assert.Equal(t, "image/png", l.contentType)
	filed, _ := decodeResult(t, res)["resource"].(map[string]any)
	assert.Equal(t, "mcp:resource:res_9", filed["reference"])
	require.Len(t, res.Content, 2, "the picture is still answered")

	// A name defaults to the asset's, with the format's extension.
	look := lookFormat("webp")
	look.OutputWidth = 600
	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Options: look, Resource: &toolkit.ResourceDestination{Path: "cards"}})
	require.False(t, res.IsError, resultText(t, res))
	assert.Equal(t, "Launch page.webp", l.dest.Filename)
	assert.Equal(t, "webp", d.pages[len(d.pages)-1].Format)
	assert.Equal(t, 600, d.pages[len(d.pages)-1].OutputWidth)
}

// A destination the caller cannot write is refused before anything is drawn,
// and a capture that would make several pictures files none.
func TestCapture_ResourceRefusals(t *testing.T) {
	stub := &portalStub{status: http.StatusOK, answer: "<p>card</p>"}
	tk, l, _ := exportToolkit(t, "text/html", stub)
	d := &captureDrawer{}
	assetcapture.Default().Bind(d, func(string, http.Header) (headless.File, bool) { return headless.File{}, false }, tilepage.CaptureRoutes{})
	dest := &toolkit.ResourceDestination{Path: "cards"}

	l.refuse = errors.New("you cannot write to cards")
	res := callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Resource: dest})
	assert.Contains(t, resultText(t, res), "you cannot write to cards")
	assert.Empty(t, d.pages, "nothing is drawn")
	l.refuse = nil

	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, FullPage: true, Resource: dest})
	assert.Contains(t, resultText(t, res), "resource files one picture")
	assert.Empty(t, d.pages)

	l.fail = errors.New("the library is full")
	res = callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Resource: dest})
	assert.Contains(t, resultText(t, res), "captured and not filed: the library is full")

	bare, _ := captureToolkit(t, "text/html", stub)
	res = callManage(ownerCaller(), t, bare, manageAssetInput{Action: actionCapture, AssetID: shareAssetID, Resource: dest})
	assert.Contains(t, resultText(t, res), "no managed-resource library")
}
