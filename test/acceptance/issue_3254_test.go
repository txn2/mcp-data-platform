//go:build integration

package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Issue #3254: the CMS guide offers two ways to show an editor a draft, a
// preview environment or a preview in the editor, with what each costs; the
// preview in the editor is written out as editor/preview.js, and the preview
// environment example is unchanged.
//
// The browser half builds the editor from the guide's own blocks with the
// three changes the guide names, loads the stylesheet the site published, and
// types into it in Chromium (ui/e2e/cms-preview).
//
// Wire forms: fetch takes reference and purpose as strings; search takes intent and
// purpose as strings; manage_site publish takes files as a list of {path,
// content} objects with text content. No parameter this change touches admits
// a second form.

const style3254 = "h1 { color: rgb(0, 128, 0); }\n"

func TestIssue3254_TheGuideOffersBothPreviewsWithTheirCosts(t *testing.T) {
	c := connect(t)
	page := asJSON(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-building-a-cms", "purpose": "Acceptance #3254: reading the CMS guide's preview section."}))
	for _, want := range []string{
		"Showing an editor a draft", "The cost of a preview environment", "The cost of a preview in the editor",
		"editor/preview.js", "sandbox", "To keep the preview environment, do nothing",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the guide does not say %q", want)
		}
	}
}

// TestIssue3254_ThePreviewUpdatesWithThePublishedStylesAndRunsNoScript: in
// Chromium, the preview shows what is typed as it is typed, its heading takes
// the colour of the stylesheet the site published, and a <script> typed into
// the record runs nothing.
func TestIssue3254_ThePreviewUpdatesWithThePublishedStylesAndRunsNoScript(t *testing.T) {
	c := connect(t)
	s := publish2774(t, c, []map[string]any{
		{"path": "index.html", "content": "<h1>site</h1>"},
		{"path": "site.css", "content": style3254},
	})
	css := s.served2774(t, "/site.css", "rgb(0, 128, 0)").body

	editor := guideFile2954(t, "editor/index.html")
	editor = strings.Replace(editor, `<script type="module" src="/editor.js"></script>`,
		`<iframe id="preview" title="Preview of the open record" sandbox=""></iframe>
<script type="module" src="/preview.js"></script>`, 1)
	editor = strings.Replace(editor, "minmax(12rem, 1fr) 3fr", "minmax(12rem, 1fr) 2fr 2fr", 1)
	if !strings.Contains(editor, `id="preview"`) {
		t.Fatal("the guide's editor block changed shape; the preview could not be added as the guide says")
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"index.html": editor, "preview.js": guideFile2954(t, "editor/preview.js"), "site.css": css} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/cms-preview/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "CMS_PREVIEW_DIR="+dir)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright:\n%s", out)
	if err != nil {
		t.Fatalf("the browser criteria failed: %v", err)
	}
}

// TestIssue3254_ThePreviewEnvironmentExampleIsUnchanged: the guide still
// writes each saved record to the preview folder, as the existing CMS
// criteria (#2954, #3023, #3024, #3085) build it.
func TestIssue3254_ThePreviewEnvironmentExampleIsUnchanged(t *testing.T) {
	if script := guideBlock2954(t, "python"); !strings.Contains(script, `write("preview", key, record)`) {
		t.Error("the editor's script no longer writes each saved record to the preview environment")
	}
}
