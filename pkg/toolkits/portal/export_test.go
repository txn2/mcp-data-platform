package portal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// fakeLander files what it is given.
type fakeLander struct {
	refuse, fail error
	dest         toolkit.ResourceDestination
	body         string
	contentType  string
	landed       int
}

func (l *fakeLander) CheckResourceDestination(context.Context, toolkit.ResourceDestination) error {
	return l.refuse
}

func (l *fakeLander) LandResource(_ context.Context, dest toolkit.ResourceDestination, r io.Reader, contentType string) (*toolkit.ResourceLanding, error) {
	raw, _ := io.ReadAll(r)
	l.dest, l.body, l.contentType = dest, string(raw), contentType
	l.landed++
	if l.fail != nil {
		return nil, l.fail
	}
	return &toolkit.ResourceLanding{ResourceID: "res_9", Reference: "mcp:resource:res_9", URI: "mcp://user/owner/exports/" + dest.Filename, Filename: dest.Filename, ContentType: contentType}, nil
}

func exportToolkit(t *testing.T, contentType string, stub *portalStub) (*Toolkit, *fakeLander, *fakeDownloads) {
	t.Helper()
	tk, _ := captureToolkit(t, contentType, stub)
	l, d := &fakeLander{}, &fakeDownloads{}
	tk.SetExportLander(l)
	tk.SetResourceWriter(&fakeResourceWriter{existing: &resource.Resource{ID: "res_9", Filename: "launch-page.pdf"}})
	tk.SetDownloadLinks(d)
	return tk, l, d
}

func TestExport_FilesWhatThePortalsRouteServesAsTheCaller(t *testing.T) {
	stub := &portalStub{status: http.StatusOK, answer: "%PDF-1.7 Launch"}
	tk, l, d := exportToolkit(t, "text/html", stub)

	res := callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, Options: lookFormat(exportPDF)})
	require.False(t, res.IsError, resultText(t, res))
	assert.Equal(t, "/api/v1/portal/assets/"+shareAssetID+"/pdf", stub.path, "printed by the portal's own PDF route")
	assert.Equal(t, ownerID, stub.caller.UserID, "as the caller")
	assert.Equal(t, "%PDF-1.7 Launch", l.body)
	assert.Equal(t, "application/pdf", l.contentType)
	assert.Equal(t, toolkit.ResourceDestination{Path: exportFolder, Filename: "Launch page.pdf", DisplayName: "Launch page (PDF)", Description: "The asset Launch page exported as PDF with manage_asset."}, l.dest)
	out := decodeResult(t, res)
	assert.Equal(t, "pdf", out["format"])
	resourceOut, _ := out["resource"].(map[string]any)
	assert.Equal(t, "mcp:resource:res_9", resourceOut["reference"])
	download, _ := out["download"].(map[string]any)
	assert.Contains(t, download["url"], "/downloads/tok/launch-page.pdf")
	assert.Empty(t, d.expires, "the default, single-download lifetime")
	assert.Contains(t, out["message"], "mcp:resource:res_9")

	stub.answer = "<!DOCTYPE html><img src=\"data:image/png;base64,AA==\">"
	notices := url.QueryEscape(`[{"url":"https://cdn.example.com/x.js","reason":"refused"}]`)
	stub.header = map[string]string{standaloneNotices: notices}
	res = callManage(ownerCaller(), t, tk, manageAssetInput{
		Action: actionExport, AssetID: shareAssetID, Version: 3,
		Options: lookFormat("HTML"), Resource: &toolkit.ResourceDestination{Scope: "global", Path: "reports", Filename: "sales.html"},
	})
	require.False(t, res.IsError, resultText(t, res))
	assert.Equal(t, "/api/v1/portal/assets/"+shareAssetID+"/versions/3/standalone", stub.path)
	assert.Equal(t, "text/html", l.contentType)
	assert.Equal(t, "global", l.dest.Scope)
	assert.Equal(t, "sales.html", l.dest.Filename)
	out = decodeResult(t, res)
	left, _ := out["left_as_urls"].([]any)
	require.Len(t, left, 1)
	assert.InDelta(t, 3, out["version"], 0)
}

func TestExport_Refusals(t *testing.T) {
	stub := &portalStub{status: http.StatusOK, answer: "x"}
	tk, l, _ := exportToolkit(t, "text/html", stub)
	pdf := captureArgs{Options: lookFormat(exportPDF)}

	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID})), "format is required for export")
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, captureArgs: pdf})), "asset_id is required")

	get := callManage(strangerCtx(), t, tk, manageAssetInput{Action: actionGet, AssetID: shareAssetID})
	got := callManage(strangerCtx(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: pdf})
	require.True(t, got.IsError)
	assert.Equal(t, resultText(t, get), resultText(t, got), "refused as get refuses")
	assert.Contains(t, resultText(t, callManage(ownerCtx(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: pdf})), "needs a signed-in caller")

	l.refuse = errors.New("you cannot write to that folder")
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: pdf})), "you cannot write to that folder")
	assert.Empty(t, stub.path, "nothing is exported for a destination the caller cannot write")
	l.refuse = nil

	for _, c := range []struct {
		status  int
		answer  string
		version int
		want    string
	}{
		{http.StatusNotFound, "", 4, "has no version 4 you can open"},
		{http.StatusNotFound, "", 0, "PDF export needs the platform's renderer"},
		{http.StatusServiceUnavailable, "The PDF renderer is not available. Try again shortly.", 0, "The PDF renderer is not available"},
		{http.StatusForbidden, "Your persona does not include PDF export in the portal.", 0, "Your persona does not include PDF export"},
	} {
		stub.status, stub.answer = c.status, c.answer
		res := callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, Version: c.version, captureArgs: pdf})
		assert.Contains(t, resultText(t, res), c.want)
	}

	stub.status, stub.answer = http.StatusConflict, `{"error":"platform_data","reasons":["It reads a data file while it renders."]}`
	html := captureArgs{Options: lookFormat(exportHTML)}
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: html})), "cannot be written as one file: It reads a data file while it renders.")

	stub.status, stub.answer = http.StatusOK, strings.Repeat("x", maxExportBytes+1)
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: pdf})), "larger than 64 MiB")

	stub.answer = "%PDF"
	l.fail = errors.New("disk full")
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, tk, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: pdf})), "made and not filed: disk full")

	md, _, _ := exportToolkit(t, "text/markdown", stub)
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, md, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: pdf})), "export as pdf prints an HTML asset")
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, md, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: html})), "an HTML or JSX asset")

	bare, _ := captureToolkit(t, "text/html", stub)
	assert.Contains(t, resultText(t, callManage(ownerCaller(), t, bare, manageAssetInput{Action: actionExport, AssetID: shareAssetID, captureArgs: pdf})), "no managed-resource library")
}

func TestExportLink_SaysWhyThereIsNone(t *testing.T) {
	landing := &toolkit.ResourceLanding{ResourceID: "res_9", Reference: "mcp:resource:res_9"}
	tk := New(Config{Name: "test", AssetStore: newInMemoryAssetStore(), S3Bucket: "b"})
	link, msg := tk.exportLink(context.Background(), landing)
	assert.Nil(t, link)
	assert.Contains(t, msg, "mints no download links")

	w := &fakeResourceWriter{getErr: errors.New("gone")}
	tk.SetResourceWriter(w)
	tk.SetDownloadLinks(&fakeDownloads{})
	_, msg = tk.exportLink(context.Background(), landing)
	assert.Contains(t, msg, "No download link was made: gone")

	w.getErr = nil
	tk.SetDownloadLinks(&fakeDownloads{err: errors.New("no key")})
	_, msg = tk.exportLink(context.Background(), landing)
	assert.Contains(t, msg, "No download link was made: no key")
}

func TestExportHelpers(t *testing.T) {
	assert.Equal(t, "report.pdf", exportFilename("report.html", exportPDF))
	assert.Equal(t, "asset.html", exportFilename(" ", exportHTML))
	assert.Nil(t, noticesOf(""))
	assert.Nil(t, noticesOf("%zz"))
	assert.Nil(t, noticesOf(url.QueryEscape("not json")))
	assert.Equal(t, "/api/v1/portal/assets/a%2Fb/standalone", exportRoute("a/b", exportHTML, 0))
	assert.Empty(t, exportableAs(&portal.Asset{ContentType: "text/jsx"}, exportHTML))
}

// lookFormat is a look naming only a format, which export reads.
func lookFormat(format string) sitecapture.Options {
	return sitecapture.Options{Format: format}
}
