//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3008: a publish parses every source file no entry reaches,
// refusing one with a syntax error, naming its file and line; once fixed the
// publish succeeds and the file is still never served; a file in a folder the
// build does not compile is not parsed.
//
// Wire forms: manage_site takes command, site and note as JSON strings, files
// as a list of {path, content} objects whose content is utf-8 text, and
// dry_run as a JSON boolean (sent both as true and left out, a real publish).
// A request to a site is an HTTP GET naming the hostname in Host. No parameter
// this change touches admits a second form.

const (
	build3008  = `{"entries":["src/main.tsx"]}`
	main3008   = "import { greet } from \"./greet\";\ndocument.title = greet(\"unreached-3008\");\n"
	greet3008  = "export const greet = (n: string): string => `hi ${n}`;\n"
	index3008  = `<!doctype html><script type="module" src="/src/main.js"></script>`
	broken3008 = "export function Unused() {\n  return <div>ok</div>;\n  const = ;\n}\n"
	fixed3008  = "export function Unused() {\n  return <div>ok</div>;\n}\n"
	vendor3008 = "this is served as it is written {\n"
)

func files3008(unused string) []map[string]any {
	return []map[string]any{
		{"path": "_build.json", "content": build3008},
		{"path": "src/main.tsx", "content": main3008},
		{"path": "src/greet.ts", "content": greet3008},
		{"path": "src/Unused.tsx", "content": unused},
		{"path": "public/vendor.js", "content": vendor3008},
		{"path": "index.html", "content": index3008},
	}
}

// Criterion 1: a dry run refuses a syntax error in a file nothing imports,
// naming src/Unused.tsx and its line, and nothing in public/.
func TestIssue3008_ADryRunRefusesAnUnreachedFileThatDoesNotParse(t *testing.T) {
	c := connect(t)
	s := newSite2518(t, c)
	res, text, err := c.callRaw("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "broken", "dry_run": true, "files": files3008(broken3008)})
	if err != nil {
		t.Fatalf("publish: transport error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("a dry run with a broken unreached file passed: %s", text)
	}
	if !strings.Contains(text, "src/Unused.tsx:3") {
		t.Errorf("the refusal does not name src/Unused.tsx and line 3: %s", text)
	}
	if strings.Contains(text, "public/vendor.js") {
		t.Errorf("a file in a folder the build does not compile was parsed: %s", text)
	}
	res, text, err = c.callRaw("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "broken", "files": files3008(broken3008)})
	if err != nil || !res.IsError || !strings.Contains(text, "src/Unused.tsx") {
		t.Errorf("a real publish with the broken file: err=%v error=%v %s", err, res != nil && res.IsError, text)
	}
}

// Criteria 2 and 3: with the error fixed the publish succeeds, src/Unused.tsx
// is not served, and public/vendor.js is served as written.
func TestIssue3008_TheFixedFilePublishesAndIsNeverServed(t *testing.T) {
	c := connect(t)
	c.call("manage_site", map[string]any{"command": "publish", "site": newSite2518(t, c).name, "dry_run": true, "files": files3008(fixed3008)})
	s := publish2774(t, c, files3008(fixed3008))
	s.served2774(t, "/src/main.js", "unreached-3008")
	for _, path := range []string{"/src/Unused.tsx", "/src/Unused.js"} {
		if r := onHost(t, s.preview("stage"), http.MethodGet, path, nil, ""); r.status != http.StatusNotFound {
			t.Errorf("%s answered %d", path, r.status)
		}
	}
	s.served2774(t, "/public/vendor.js", "served as it is written")
}
