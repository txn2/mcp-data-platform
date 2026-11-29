//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Issue #2463: the portal at a phone's width, agents saving to the platform
// rather than to their client's own artifact feature, and visual assets that
// fit a phone. What is held here, through the surface an agent and a reader
// meet:
//
//   - every portal route of the screenshot route manifest, opened 375 pixels
//     wide by a signed-in administrator and a signed-in non-admin, has no
//     sideways page scroll and a way to open the navigation (the phone-width
//     pass, ui/e2e/screenshots/phone.spec.ts);
//   - save_asset's description and its server instruction line, as tools/list
//     and platform_info return them, say output is saved to the platform rather
//     than a client's own artifact or canvas feature, and why;
//   - a built-in page explaining why assets live in the platform is returned by
//     fetch on its reference and named in save_asset's description;
//   - save_asset's description says HTML, JSX and SVG assets must fit a phone;
//   - every worked example of the built-in visual pages, saved as an asset and
//     opened on its asset page 375 pixels wide, scrolls neither the page nor
//     the document sideways (ui/e2e/phone-fit).
//
// Wire forms: platform_info is registered through the typed mcp.AddTool form
// over an empty input struct, so its params admit an empty object and an absent
// object; both are sent. fetch's `reference` and `purpose`, and save_asset's
// `name`, `content`, `content_type` and `purpose` are `{"type":"string"}` in
// their schemas, so each admits exactly one JSON form and is sent as a JSON
// string; save_asset's `content` also admits an object or array for a JSON
// content type, which no asset here is.

const (
	issue2463WhyRef  = "mcp:knowledge_page:platform-why-assets-live-in-the-platform"
	issue2463FitRef  = "mcp:knowledge_page:platform-documents-that-fit-any-screen"
	issue2463Purpose = "Acceptance for #2463: proving agents are told to save to the platform and that worked examples fit a phone."
)

// issue2463VisualPages are the built-in pages whose worked examples are
// documents an agent copies: each whole HTML document and JSX component in
// them is held to a phone's width.
var issue2463VisualPages = []string{
	"mcp:knowledge_page:platform-visual-libraries",
	"mcp:knowledge_page:platform-presentations",
	"mcp:knowledge_page:platform-maps",
	"mcp:knowledge_page:platform-semi-dynamic-dashboards",
	issue2463FitRef,
}

var issue2463Fence = regexp.MustCompile("(?s)```(html|jsx)\n(.*?)\n```")

// issue2463Page fetches a knowledge page and returns its body.
func issue2463Page(t *testing.T, c *client, ref string) string {
	t.Helper()
	res, text, err := c.callRaw("fetch", map[string]any{"reference": ref, "purpose": issue2463Purpose})
	if err != nil || res.IsError {
		t.Fatalf("fetch %s: %v %s", ref, err, text)
	}
	var out struct {
		Found    bool `json:"found"`
		Document struct {
			Body string `json:"body"`
		} `json:"document"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil || !out.Found || out.Document.Body == "" {
		t.Fatalf("fetch %s did not return the page: %v\n%s", ref, err, text)
	}
	return out.Document.Body
}

func issue2463SaveAsset(t *testing.T, c *client) string {
	t.Helper()
	for _, tool := range c.tools() {
		if tool.Name == "save_asset" {
			return tool.Description
		}
	}
	t.Fatal("save_asset is not listed")
	return ""
}

// TestIssue2463_EveryPortalRouteFitsAPhone: the phone-width pass opens every
// route of the screenshot route manifest 375 pixels wide, signed in as an
// administrator and as a non-admin, and fails on a page that scrolls sideways,
// a dialog wider than the screen, or no way to open the navigation.
func TestIssue2463_EveryPortalRouteFitsAPhone(t *testing.T) {
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/screenshots/phone.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	// Three workers beside the stack it shares the runner with.
	cmd.Env = append(os.Environ(), "PHONE_WIDTHS=375", "PHONE_ROLES=admin,analyst", "PHONE_WORKERS=3")
	out, err := cmd.CombinedOutput()
	tail := string(out)
	if len(tail) > 20000 {
		tail = tail[len(tail)-20000:]
	}
	t.Logf("playwright:\n%s", tail)
	if err != nil {
		t.Fatalf("a portal route does not fit a 375-pixel screen: %v", err)
	}
}

// TestIssue2463_SaveAssetSaysOutputGoesToThePlatformNotTheClientsArtifact: the
// description tools/list returns and the instruction line platform_info
// returns both rule out the client's own artifact or canvas feature, and say
// why: the organization's other agents and people cannot reach it.
func TestIssue2463_SaveAssetSaysOutputGoesToThePlatformNotTheClientsArtifact(t *testing.T) {
	c := connect(t)
	desc := strings.ToLower(issue2463SaveAsset(t, c))
	for _, want := range []string{"artifact, canvas", "other agents and", "people"} {
		if !strings.Contains(desc, want) {
			t.Errorf("save_asset's description does not say %q:\n%s", want, desc)
		}
	}
	for _, form := range []struct {
		name string
		args map[string]any
	}{{"absent params", nil}, {"empty object", map[string]any{}}} {
		t.Run(form.name, func(t *testing.T) {
			info := strings.ToLower(issue1767Instructions(t, c, form.args))
			for _, want := range []string{"your client's artifact or canvas", "others cannot reach"} {
				if !strings.Contains(info, want) {
					t.Errorf("platform_info's save_asset line does not say %q:\n%s", want, info)
				}
			}
		})
	}
}

// TestIssue2463_TheWhyAssetsPageIsFetchedAndNamedBySaveAsset: the page is
// returned by fetch on its reference, says why, and save_asset names it.
func TestIssue2463_TheWhyAssetsPageIsFetchedAndNamedBySaveAsset(t *testing.T) {
	c := connect(t)
	body := issue2463Page(t, c, issue2463WhyRef)
	for _, want := range []string{"one vendor's", "artifact", "Versioned", "Refreshable", "provenance"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if desc := issue2463SaveAsset(t, c); !strings.Contains(desc, issue2463WhyRef) {
		t.Errorf("save_asset's description does not name %s:\n%s", issue2463WhyRef, desc)
	}
}

// TestIssue2463_SaveAssetSaysVisualAssetsFitAPhone: the phone-width
// requirement is in save_asset's description itself, not only behind a link.
func TestIssue2463_SaveAssetSaysVisualAssetsFitAPhone(t *testing.T) {
	c := connect(t)
	desc := issue2463SaveAsset(t, c)
	for _, want := range []string{"HTML, JSX or SVG asset must fit a phone-width screen", "375", issue2463FitRef} {
		if !strings.Contains(desc, want) {
			t.Errorf("save_asset's description does not say %q:\n%s", want, desc)
		}
	}
}

// TestIssue2463_EveryWorkedExampleFitsAPhone: each whole HTML document and JSX
// component the visual pages carry, saved exactly as the page prints it and
// opened on its asset page 375 pixels wide, scrolls neither the portal page
// nor the document sideways.
func TestIssue2463_EveryWorkedExampleFitsAPhone(t *testing.T) {
	c := connect(t)
	type phoneCase struct {
		Name  string `json:"name"`
		Asset string `json:"asset"`
	}
	var cases []phoneCase
	for _, ref := range issue2463VisualPages {
		page := issue2463Page(t, c, ref)
		n := 0
		for _, m := range issue2463Fence.FindAllStringSubmatch(page, -1) {
			lang, body := m[1], m[2]
			whole := (lang == "html" && strings.HasPrefix(body, "<!DOCTYPE html>")) ||
				(lang == "jsx" && strings.Contains(body, "export default"))
			if !whole {
				continue
			}
			n++
			contentType := "text/html"
			if lang == "jsx" {
				contentType = "text/jsx"
			}
			name := fmt.Sprintf("%s example %d", strings.TrimPrefix(ref, "mcp:knowledge_page:platform-"), n)
			cases = append(cases, phoneCase{Name: name, Asset: issue2373Save(t, c, "2463 "+name, contentType, body)})
		}
	}
	if len(cases) < 10 {
		t.Fatalf("the visual pages carry %d whole worked examples; expected the visual-libraries, presentations and maps examples at least", len(cases))
	}
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/phone-fit/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "PHONEFIT_BASE_URL="+baseURL(), "PHONEFIT_CASES="+string(raw),
		"PHONEFIT_SIGN_IN_EMAIL="+issue2373SignInEmail, "PHONEFIT_SIGN_IN_PASSWORD="+issue2373SignInPassword)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright:\n%s", out)
	if err != nil {
		t.Fatalf("a worked example does not fit a 375-pixel screen: %v", err)
	}
}
