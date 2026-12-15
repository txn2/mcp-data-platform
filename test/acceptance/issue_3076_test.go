//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3076: a capture runs the accessibility rules on the page as
// drawn, after its steps, and lists what they find beside the picture.
//
// Wire forms: manage_site capture and manage_asset capture take accessibility
// as the booleans true and false and left out, sizes as an array of strings
// and steps as a list of objects ({"click": "#open"}); each is sent as literal
// tools/call params. POST /api/v1/portal/sites/{site}/environments/{environment}/capture
// takes path as a string and accessibility as a boolean in a JSON body.

// broken3076 has a picture with no text and a button with no name;
// fixed3076 is the same page with both.
const (
	broken3076 = `<!doctype html><html lang="en"><head><title>Broken</title></head><body><main><h1>Plans</h1>
<img id="hero" src="/blue.png"><button id="menu"></button></main></body></html>`
	fixed3076 = `<!doctype html><html lang="en"><head><title>Fixed</title></head><body><main><h1>Plans</h1>
<img id="hero" src="/blue.png" alt="Our plans"><button id="menu">Menu</button></main></body></html>`
	// menu3076's picture with no text is in a menu a click opens.
	menu3076 = `<!doctype html><html lang="en"><head><title>Menu</title></head><body><main><h1>Plans</h1>
<button id="open" onclick="document.getElementById('m').hidden=false">Open the menu</button>
<nav id="m" hidden><img id="inmenu" src="/blue.png"></nav></main></body></html>`
	// strict3076 is broken3076 under a policy that allows only the page's
	// own scripts.
	strict3076 = `<!doctype html><html lang="en"><head><title>Strict</title>
<meta http-equiv="Content-Security-Policy" content="default-src 'self'; script-src 'self'"></head>
<body><main><h1>Plans</h1><img id="hero" src="/blue.png"><input id="pw" value="acc3076-field-value"></main></body></html>`
)

// site3076 is a site holding the pages here.
func site3076(t *testing.T) *site2604 {
	t.Helper()
	return site3075(t, "acc3076-",
		map[string]any{"path": "index.html", "content": broken3076},
		map[string]any{"path": "fixed/index.html", "content": fixed3076},
		map[string]any{"path": "menu/index.html", "content": menu3076},
		map[string]any{"path": "strict/index.html", "content": strict3076},
		map[string]any{"path": "blue.png", "content": solid2949(t), "encoding": "base64"})
}

// problems3076 is each problem an answer's accessibility lists, by rule, with
// its selectors joined.
func problems3076(t *testing.T, v any) map[string]string {
	t.Helper()
	a, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("no accessibility in the answer: %v", v)
	}
	if e, _ := a["error"].(string); e != "" {
		t.Fatalf("the check did not run: %s", e)
	}
	out := map[string]string{}
	list, _ := a["problems"].([]any)
	for _, p := range list {
		m, _ := p.(map[string]any)
		rule, _ := m["rule"].(string)
		out[rule] = asJSON(m["selectors"])
	}
	if total, _ := a["total"].(float64); int(total) != len(out) {
		t.Errorf("total %v and %d problems listed", a["total"], len(out))
	}
	if _, ok := a["by_impact"].(map[string]any); !ok {
		t.Errorf("no totals by impact: %v", a)
	}
	return out
}

// TestIssue3076_APictureWithNoTextAndAButtonWithNoName: both are reported
// with selectors naming them, and the fixed page reports neither.
func TestIssue3076_APictureWithNoTextAndAButtonWithNoName(t *testing.T) {
	s := site3076(t)
	owner := connectAs(t, keyOwner2604)
	got, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name, "accessibility": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	found := problems3076(t, got.out["accessibility"])
	if !strings.Contains(found["image-alt"], "#hero") || !strings.Contains(found["button-name"], "#menu") {
		t.Errorf("the picture and the button are not reported with their selectors: %v", found)
	}
	got, refusal = siteCapture3075(t, owner, map[string]any{"site": s.name, "path": "/fixed/", "accessibility": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if fixed := problems3076(t, got.out["accessibility"]); fixed["image-alt"] != "" || fixed["button-name"] != "" {
		t.Errorf("the fixed page still reports them: %v", fixed)
	}
}

// TestIssue3076_AProblemInAMenuIsReportedOnlyWithTheStepThatOpensIt.
func TestIssue3076_AProblemInAMenuIsReportedOnlyWithTheStepThatOpensIt(t *testing.T) {
	s := site3076(t)
	owner := connectAs(t, keyOwner2604)
	for _, opened := range []bool{false, true} {
		args := map[string]any{"site": s.name, "path": "/menu/", "accessibility": true}
		if opened {
			args["steps"] = []any{map[string]any{"click": "#open"}}
		}
		got, refusal := siteCapture3075(t, owner, args)
		if refusal != "" {
			t.Fatal(refusal)
		}
		if reported := strings.Contains(problems3076(t, got.out["accessibility"])["image-alt"], "#inmenu"); reported != opened {
			t.Errorf("menu opened %v: the picture in it reported %v", opened, reported)
		}
	}
}

// TestIssue3076_TheCheckRunsUnderAPolicyAllowingOnlyThePagesScripts: the
// rules run on a page whose Content-Security-Policy allows only its own
// scripts, and no field's value is repeated.
func TestIssue3076_TheCheckRunsUnderAPolicyAllowingOnlyThePagesScripts(t *testing.T) {
	s := site3076(t)
	got, refusal := siteCapture3075(t, connectAs(t, keyOwner2604), map[string]any{"site": s.name, "path": "/strict/", "accessibility": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if found := problems3076(t, got.out["accessibility"]); !strings.Contains(found["image-alt"], "#hero") {
		t.Errorf("the rules found nothing under the policy: %v", found)
	}
	if said := asJSON(got.out); strings.Contains(said, "acc3076-field-value") {
		t.Errorf("the answer repeats a field's value: %s", said)
	}
}

// TestIssue3076_WithoutTheFlagNoRuleRuns: left out or false, the answer has
// no accessibility field.
func TestIssue3076_WithoutTheFlagNoRuleRuns(t *testing.T) {
	s := site3076(t)
	owner := connectAs(t, keyOwner2604)
	for _, flag := range []any{nil, false} {
		args := map[string]any{"site": s.name}
		if flag != nil {
			args["accessibility"] = flag
		}
		got, refusal := siteCapture3075(t, owner, args)
		if _, ran := got.out["accessibility"]; refusal != "" || ran {
			t.Errorf("accessibility %v: %s %v", flag, refusal, got.out["accessibility"])
		}
	}
}

// TestIssue3076_EachSizeAndAnAssetAreChecked: with sizes each picture carries
// its own check, and an asset is checked the same way.
func TestIssue3076_EachSizeAndAnAssetAreChecked(t *testing.T) {
	s := site3076(t)
	owner := connectAs(t, keyOwner2604)
	got, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name, "sizes": []any{"phone", "desktop"}, "accessibility": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	pics := got.pictures()
	if len(pics) != 2 {
		t.Fatalf("%d pictures: %v", len(pics), got.out)
	}
	for _, p := range pics {
		if found := problems3076(t, p["accessibility"]); found["image-alt"] == "" {
			t.Errorf("%v: no check of its own: %v", p["size"], found)
		}
	}
	asset := save2980(t, owner, "acc-3076", `<!doctype html><html lang="en"><head><title>A</title></head><body><main><h1>A</h1><button id="b"></button></main></body></html>`)
	onAsset, refusal := capture2980(t, owner, map[string]any{"asset_id": asset, "accessibility": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if found := problems3076(t, onAsset.pictures()[0]["accessibility"]); !strings.Contains(found["button-name"], "#b") {
		t.Errorf("the asset's button is not reported: %v", found)
	}
}

// TestIssue3076_APersonRunsTheCheckInThePortal: the portal's route answers
// the problems beside the picture.
func TestIssue3076_APersonRunsTheCheckInThePortal(t *testing.T) {
	s := site3076(t)
	status, out := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/", "accessibility": true})
	want2559(t, "checking in the portal", status, http.StatusOK, out)
	if found := problems3076(t, out["accessibility"]); found["image-alt"] == "" || found["button-name"] == "" {
		t.Errorf("the portal's check: %v", found)
	}
}
