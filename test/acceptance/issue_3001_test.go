//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3001: manage_asset action=export files an HTML asset as a
// PDF or as one self-contained HTML file in a library the caller can write,
// through the same routes the portal's Export PDF and Download use, and
// answers its reference and a short-lived download link; a script does the
// same through platform.call; whoever cannot open the asset is refused as
// get_content refuses them.
//
// Wire forms: manage_asset export takes asset_id as a string; format as the
// strings html and pdf (the schema's enum admits only these); version as an integer and left out; resource as
// an object of strings and left out. manage_resource create takes
// content_base64, filename, path and content_type as strings; save_asset takes
// references as a list of strings; run_script takes args as an object. Each is
// sent as literal tools/call params.

const purpose3001 = "Acceptance #3001: an asset exported as a file."

// page3001 is a two-slide deck on the served runtime with a declared logo.
func page3001(logo string) string {
	return `<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>Quarterly 3001</title>
<link rel="stylesheet" href="/portal/vendor/reveal/reveal.css">
<link rel="stylesheet" href="/portal/vendor/reveal/theme/white.css">
</head><body><div class="reveal"><div class="slides">
<section><h1>Quarterly 3001</h1><img src="` + logo + `" alt="logo" width="32" height="32"></section>
<section><h2>Close</h2></section>
</div></div>
<script src="/portal/vendor/reveal/reveal.js"></script>
<script>Reveal.initialize({hash:false});</script>
</body></html>`
}

// asset3001 saves the deck, declaring the logo it shows, and returns its id
// and the logo's address.
func asset3001(t *testing.T, c *client) (string, string) {
	t.Helper()
	logo := issue2530Resource(t, c, "logo-3001-"+unique1579()+".png", "image/png", issue2530Logo(t))
	return issue2530Save(t, c, issue2530Name("export 3001", "html"), page3001(logo), "text/html", []string{logo}), logo
}

// export3001 runs one export and answers its JSON or its refusal.
func export3001(t *testing.T, c *client, args map[string]any) (map[string]any, string) {
	t.Helper()
	args["action"] = "export"
	args["purpose"] = purpose3001
	res, text, err := c.callRaw("manage_asset", args)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if res.IsError {
		return nil, text
	}
	out := decodeJSON3001(t, text)
	if filed, _ := out["resource"].(map[string]any); filed != nil {
		if ref, _ := filed["reference"].(string); ref != "" {
			t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
		}
	}
	return out, ""
}

func decodeJSON3001(t *testing.T, text string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("export answered no JSON: %s: %v", text, err)
	}
	return out
}

// downloaded3001 fetches the export's download link.
func downloaded3001(t *testing.T, out map[string]any) (http.Header, string) {
	t.Helper()
	link, _ := out["download"].(map[string]any)
	u, _ := link["url"].(string)
	if u == "" {
		t.Fatalf("the export carries no download link: %v", out)
	}
	status, header, body := fetch2847(t, u)
	if status != http.StatusOK {
		t.Fatalf("the download link answered %d", status)
	}
	return header, body
}

// TestIssue3001_AnHTMLExportInlinesTheDeclaredImage: format=html files one
// self-contained file whose declared image is a data: URL, no reference left,
// in the caller's library under exports/, with a link that downloads it.
func TestIssue3001_AnHTMLExportInlinesTheDeclaredImage(t *testing.T) {
	c := connect(t)
	id, logo := asset3001(t, c)
	out, refusal := export3001(t, c, map[string]any{"asset_id": id, "format": "html"})
	if refusal != "" {
		t.Fatalf("export html: %s", refusal)
	}
	filed, _ := out["resource"].(map[string]any)
	if filed["content_type"] != "text/html" || filed["path"] != "exports" || !strings.HasSuffix(asText3001(filed["filename"]), ".html") {
		t.Errorf("filed as %v", filed)
	}
	_, body := downloaded3001(t, out)
	if !strings.Contains(body, "data:image/png;base64,") {
		t.Error("the declared logo is not inlined as a data: URL")
	}
	for _, left := range []string{logo, "mcp://", "mcp:resource:", "/portal/refs/"} {
		if strings.Contains(body, left) {
			t.Errorf("the file still names %q", left)
		}
	}
	if !strings.Contains(body, "Quarterly 3001") {
		t.Error("the file does not hold the deck")
	}

	// The file is where a person finds it: their Resources, by its reference.
	record, _ := c.call("manage_resource", map[string]any{"action": "get", "reference": filed["reference"]})["resource"].(map[string]any)
	if record["path"] != "exports" || record["content_type"] != "text/html" {
		t.Errorf("Resources shows %v", record)
	}
}

// TestIssue3001_APDFExportIsWhatThePortalPrints: format=pdf files
// an application/pdf with a page per slide, as the portal's Export PDF route
// prints it; version exports that version; a folder named in resource is
// where it is filed.
func TestIssue3001_APDFExportIsWhatThePortalPrints(t *testing.T) {
	c := connect(t)
	id, _ := asset3001(t, c)
	_, _, portalPDF := issue1983Get(t, "/api/v1/portal/assets/"+id+"/pdf", c.apiKey)
	for _, args := range []map[string]any{
		{"asset_id": id, "format": "pdf"},
		{"asset_id": id, "format": "pdf", "version": 1, "resource": map[string]any{"path": "acc3001", "filename": "quarterly-" + unique1579() + ".pdf"}},
	} {
		out, refusal := export3001(t, c, args)
		if refusal != "" {
			t.Fatalf("export %v: %s", args["format"], refusal)
		}
		filed, _ := out["resource"].(map[string]any)
		if filed["content_type"] != "application/pdf" {
			t.Errorf("filed as %v", filed)
		}
		if want, _ := args["resource"].(map[string]any); want != nil && filed["path"] != want["path"] {
			t.Errorf("filed in %v, not %v", filed["path"], want["path"])
		}
		_, body := downloaded3001(t, out)
		pdf := []byte(body)
		if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
			t.Fatalf("the file is not a PDF: %q", body[:min(len(body), 16)])
		}
		if got, want := issue1983Pages(pdf), issue1983Pages(portalPDF); got != 2 || got != want {
			t.Errorf("the export has %d pages; the portal prints %d; the deck has 2 slides", got, want)
		}
	}
	if _, refusal := export3001(t, c, map[string]any{"asset_id": id, "format": "pdf", "version": 99}); !strings.Contains(refusal, "no version 99") {
		t.Errorf("a version the asset does not have: %q", refusal)
	}
}

// TestIssue3001_AScriptExportsThroughPlatformCall: a run calls the same action
// and gets the reference and link back.
func TestIssue3001_AScriptExportsThroughPlatformCall(t *testing.T) {
	c := connect(t)
	id, _ := asset3001(t, c)
	name := "acc-3001-export-" + unique1579()
	createScript1579(t, c, name, `
def main():
    """Exports the asset the run names as a PDF and prints where it went."""
    out = platform.call("manage_asset", {"action": "export", "asset_id": run.params["asset_id"], "format": "pdf"})
    print("filed: " + out["resource"]["reference"] + " " + out["resource"]["content_type"])
    print("link: " + out["download"]["url"])

def test_prints_where_the_export_went():
    """The export's reference, type and link are printed."""
    testing.set_run(params = {"asset_id": "a3001"})
    testing.answer("manage_asset", {"action": "export", "asset_id": "a3001", "format": "pdf"}, {
        "asset_id": "a3001",
        "format": "pdf",
        "resource": {
            "resource_id": "r3001", "reference": "mcp:resource:r3001", "uri": "mcp://user/u1/exports/q.pdf",
            "filename": "q.pdf", "scope": "user", "path": "exports", "content_type": "application/pdf",
            "size_bytes": 1024, "version": 1, "created": True, "message": "Filed at exports/q.pdf.",
        },
        "download": {"url": "https://platform.example/d/q.pdf", "expires": "single_download", "expires_at": "2026-12-12T01:00:00Z"},
        "message": "Filed as mcp:resource:r3001.",
    })
    main()
    assert.eq(testing.outputs().log, "filed: mcp:resource:r3001 application/pdf\nlink: https://platform.example/d/q.pdf\n")
`, []any{map[string]any{"name": "asset_id", "type": "string", "required": true, "description": "The asset to export."}})
	run := c.call("run_script", map[string]any{"name": name, "args": map[string]any{"asset_id": id}, "wait_seconds": 120})
	if run["status"] != "succeeded" {
		t.Fatalf("the run did not succeed: %v", run)
	}
	filed := printed1579(t, run, "filed:")
	ref, ct, _ := strings.Cut(filed, " ")
	if !strings.HasPrefix(ref, "mcp:resource:") || ct != "application/pdf" {
		t.Errorf("the run filed %q", filed)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
	if link := printed1579(t, run, "link:"); !strings.HasPrefix(link, "http") {
		t.Errorf("the run's link is %q", link)
	}
}

// TestIssue3001_WhoeverCannotOpenTheAssetIsRefusedAsGetContentRefuses: a
// caller the asset is not shared with is told what get_content tells them,
// and nothing is filed; a type export does not take is refused naming it.
func TestIssue3001_WhoeverCannotOpenTheAssetIsRefusedAsGetContentRefuses(t *testing.T) {
	c := connect(t)
	id, _ := asset3001(t, c)
	// Each refusal is a session's first: a session refused before carries a
	// sentence on reporting the block, whichever tool refused it.
	res, get, err := connectAs(t, keyOutsider2892).callRaw("manage_asset", map[string]any{"action": "get_content", "asset_id": id, "purpose": purpose3001})
	if err != nil || !res.IsError {
		t.Fatalf("get_content was not refused: %v %s", err, get)
	}
	for _, format := range []string{"html", "pdf"} {
		if _, refusal := export3001(t, connectAs(t, keyOutsider2892), map[string]any{"asset_id": id, "format": format}); refusal != get {
			t.Errorf("export %s answered %q; get_content answers %q", format, refusal, get)
		}
	}
	notes := issue2530Save(t, c, issue2530Name("notes 3001", "md"), "# Notes\n", "text/markdown", nil)
	if _, refusal := export3001(t, c, map[string]any{"asset_id": notes, "format": "pdf"}); !strings.Contains(refusal, "HTML asset") {
		t.Errorf("a markdown asset exported as pdf: %q", refusal)
	}
	if _, refusal := export3001(t, c, map[string]any{"asset_id": id, "format": "docx"}); !strings.Contains(refusal, "format") {
		t.Errorf("format docx: %q", refusal)
	}
}

func asText3001(v any) string {
	s, _ := v.(string)
	return s
}
