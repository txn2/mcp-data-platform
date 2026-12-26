//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #1769: a deck's controls share the row its page already has, the frame
// fills the page, and the served runtime's overview and print view are offered
// as controls. What is held here, through the surface an agent and a reader
// actually meet: the presentations page an agent is pointed at names All slides
// and Export PDF and no longer says the print mode is out of reach; and the
// share page of a deck carries the place and the data the viewer bundle draws the
// page and those controls from (#3529).
//
// The controls' behavior in a browser (the row they share on the asset page,
// the frame ending inside the viewport, the overview state, the print document
// laid out one slide per page) is held by ui/e2e/interactive/deck-controls
// against the mock library and ui/e2e/public-viewer against this stack; the
// transcript at build/1769/acceptance.md records all three runs.
//
// Wire forms: fetch's `reference` and `purpose`, save_asset's `name`,
// `content` and `content_type`, and manage_asset's `action`, `asset_id`,
// `access_mode` and `expires_in` are `{"type":"string"}` in their schemas, so
// each admits exactly one JSON form and is sent as a JSON string.

const issue1769Purpose = "Acceptance for #1769: proving the presentations page and the share page carry the deck's overview and PDF export."

// TestIssue1769_ThePageNamesAllSlidesAndExportPDF: an agent asked for a deck
// reads that the portal offers every slide at once and a PDF export, and is no longer
// told the print mode is unreachable.
func TestIssue1769_ThePageNamesAllSlidesAndExportPDF(t *testing.T) {
	c := connect(t)
	body := issue1767Page(t, c)
	// Since #1983 the platform prints the PDF itself, so the page describes a
	// download of one page per slide rather than the browser's Save as PDF.
	for _, want := range []string{"**All slides**", "**Export PDF**", "one page per slide"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	for _, stale := range []string{"print-to-PDF", "query string", "no PDF", "Save as PDF"} {
		if strings.Contains(body, stale) {
			t.Errorf("the page still says %q, which the export makes false", stale)
		}
	}
}

// TestIssue1769_TheSharePageCarriesTheViewer: the page a reader holding a
// public link is served has the place the viewer draws the asset and its
// controls in, the data it draws from, and the viewer itself.
func TestIssue1769_TheSharePageCarriesTheViewer(t *testing.T) {
	c := connect(t)
	saved := c.call("save_asset", map[string]any{
		"name":         "Acceptance deck 1769 " + time.Now().Format("150405.000"),
		"content":      issue1767Deck,
		"content_type": "text/html",
		"purpose":      issue1769Purpose,
	})
	assetID, _ := saved["asset_id"].(string)
	if assetID == "" {
		t.Fatalf("save_asset returned no asset_id: %v", saved)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": assetID, "purpose": issue1769Purpose})
	})

	share := c.call("manage_asset", map[string]any{
		"action":      "share",
		"asset_id":    assetID,
		"access_mode": "public",
		"expires_in":  "1h",
		"purpose":     issue1769Purpose,
	})
	shareURL, _ := share["share_url"].(string)
	if !strings.Contains(shareURL, "/portal/view/") {
		t.Fatalf("share returned no viewer URL: %v", share)
	}
	viewPath := shareURL[strings.Index(shareURL, "/portal/view/"):]

	resp, body := issue1767Get(t, c.base, viewPath)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s answered %d", viewPath, resp.StatusCode)
	}
	page := string(body)
	for _, want := range []string{`id="shared-bar"`, `id="shared-page"`, `id="shared-data"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the share page lacks %s", want)
		}
	}
	if !strings.Contains(page, "/portal/view/_assets/") {
		t.Fatalf("the share page carries no viewer bundle; nothing would render the controls")
	}
}
