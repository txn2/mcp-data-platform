//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3250: a site's _build.json may name a JavaScript entry. An entry
// object names where it compiles to; the entry and its modules are one bundle
// at the output, and the source is never served. An entry with no output, or
// two entries with one output, are refused naming the file and the key.
//
// Wire forms: manage_site publish takes files as a list of {path, content}
// objects whose content is utf-8 text; _build.json's entries item is sent as
// a string ("src/app.tsx") and as an object ({"entry", "output"}). A request
// to a site is an HTTP GET naming the hostname in Host.

const (
	app3250   = "import { greet } from \"./greet.js\";\nimport { shout } from \"./shout.js\";\ndocument.title = shout(greet(\"bundled-3250\"));\n"
	greet3250 = "export const greet = (n) => `hi ${n}`;\n"
	shout3250 = "export const shout = (s) => s.toUpperCase();\n"
	index3250 = `<!doctype html><script type="module" src="/app.js"></script>`
)

func files3250(build string) []map[string]any {
	return []map[string]any{
		{"path": "_build.json", "content": build},
		{"path": "src/app.js", "content": app3250},
		{"path": "src/greet.js", "content": greet3250},
		{"path": "src/shout.js", "content": shout3250},
		{"path": "index.html", "content": index3250},
	}
}

func refused3250(t *testing.T, c *client, build string) string {
	t.Helper()
	s := newSite2518(t, c)
	res, text, err := c.callRaw("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "refused", "files": files3250(build)})
	if err != nil {
		t.Fatalf("publish: transport error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("%s published: %s", build, text)
	}
	return text
}

func TestIssue3250_AJavaScriptEntryIsOneBundleAtItsOutput(t *testing.T) {
	c := connect(t)
	s := publish2774(t, c, files3250(`{"entries":[{"entry":"src/app.js","output":"/app.js"}],"exclude":["src/**"]}`))
	r := s.served2774(t, "/app.js", "bundled-3250")
	if strings.Contains(r.body, "from \"./greet.js\"") || strings.Contains(r.body, "from \"./shout.js\"") {
		t.Errorf("/app.js still imports its modules: %s", r.body)
	}
	for _, path := range []string{"/src/app.js", "/src/greet.js"} {
		if got := onHost(t, s.preview("stage"), http.MethodGet, path, nil, ""); got.status != http.StatusNotFound {
			t.Errorf("%s answered %d", path, got.status)
		}
	}
}

func TestIssue3250_AnEntryWithNoOutputOrASharedOutputIsRefused(t *testing.T) {
	c := connect(t)
	text := refused3250(t, c, `{"entries":["src/app.js"]}`)
	if !strings.Contains(text, "src/app.js") || !strings.Contains(text, "output") {
		t.Errorf("an entry with no output is not refused naming the file and the key: %s", text)
	}
	text = refused3250(t, c, `{"entries":[{"entry":"src/app.js","output":"/app.js"},{"entry":"src/greet.js","output":"/app.js"}]}`)
	if !strings.Contains(text, "src/app.js") || !strings.Contains(text, "src/greet.js") {
		t.Errorf("two entries with one output are not refused naming both: %s", text)
	}
}

// TestIssue3250_TypeScriptEntriesAreUnchanged: an entry named as a string
// still compiles beside itself, as before.
func TestIssue3250_TypeScriptEntriesAreUnchanged(t *testing.T) {
	c := connect(t)
	s := publish2774(t, c, files3008(fixed3008))
	s.served2774(t, "/src/main.js", "unreached-3008")
}
