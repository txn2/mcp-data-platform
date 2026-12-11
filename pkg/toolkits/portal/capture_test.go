package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/portal/assetcapture"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

type captureDrawer struct{ pages []headless.Page }

func (d *captureDrawer) Shot(_ context.Context, p headless.Page) (*headless.Shot, error) {
	d.pages = append(d.pages, p)
	return &headless.Shot{Image: []byte("png"), ContentType: "image/png", Width: p.Width, Height: p.Height, PageWidth: p.Width, Failed: []headless.FailedFile{}}, nil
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
	assetcapture.Default().Bind(d, func(string, http.Header) (headless.File, bool) { return headless.File{}, false })
	t.Cleanup(func() { assetcapture.Default().Bind(nil, nil) })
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
	assert.Contains(t, resultText(t, res), "size is phone or desktop")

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
