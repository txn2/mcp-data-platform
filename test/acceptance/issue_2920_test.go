//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2920: manage_site reads what a site's template renders, and
// a dry run lists the outputs it would add, change or remove.
//
// Wire forms: manage_site takes command, site, path and find as strings, rendered
// and dry_run as booleans and edits as a list of objects whose find and replace
// are strings; manage_site publish takes files as a list of objects whose path
// and content are strings and delete a boolean, base as a number and dry_run as
// a boolean. No parameter touched admits a second form.

func TestIssue2920_TheRenderedPagesAreReadAndNotEdited(t *testing.T) {
	c := connect(t)
	s := newSite2518(t, c)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": source2592()})
	read := func(c *client, args map[string]any) map[string]any {
		args["rendered"] = true
		return c.call("manage_site", args)
	}
	const page = "products/anvil/index.html"
	if got, _ := read(c, map[string]any{"command": "get_content", "site": s.name, "path": page})["content"].(string); !strings.Contains(got, "<h2>Anvil</h2>") || !strings.Contains(got, "<nav>") {
		t.Errorf("the rendered page reads %s", got)
	}
	files := asJSON(read(c, map[string]any{"command": "outline", "site": s.name})["files"])
	if !strings.Contains(files, page) || strings.Contains(files, "_layouts") {
		t.Errorf("the rendered files are listed as %s", files)
	}
	found := asJSON(read(c, map[string]any{"command": "locate", "site": s.name, "find": "<h2>Crate"})["files"])
	if !strings.Contains(found, "products/crate/index.html") {
		t.Errorf("locate in the rendered files: %s", found)
	}
	if stats := read(c, map[string]any{"command": "stats", "site": s.name}); number2588(stats["total"]) == 0 {
		t.Errorf("stats of the rendered files: %v", stats)
	}
	if msg := refused2588(t, c, map[string]any{"command": "patch", "site": s.name, "path": page, "edits": editOf("Anvil", "Hammer")}); !strings.Contains(msg, "edit its source, product.html") {
		t.Errorf("a patch of a rendered page: %s", msg)
	}
	if msg := refused2588(t, c, map[string]any{"command": "patch", "site": s.name, "path": page, "rendered": true, "edits": editOf("Anvil", "Hammer")}); !strings.Contains(msg, "does not take rendered") {
		t.Errorf("a patch told rendered: %s", msg)
	}
	// A rendered page is compared with the one before it since #3571; the site
	// has had one release.
	if msg := refused2588(t, c, map[string]any{"command": "diff", "site": s.name, "path": page, "rendered": true}); !strings.Contains(msg, "no earlier release") {
		t.Errorf("a diff of a rendered page: %s", msg)
	}
	// Who may not read the source may not read what it renders.
	peer := connectAs(t, devAnalystKey)
	for _, rendered := range []bool{true, false} {
		msg := refused2588(t, peer, map[string]any{"command": "get_content", "site": s.name, "path": page, "rendered": rendered})
		if strings.Contains(msg, "Anvil") {
			t.Errorf("a refusal repeats the page: %s", msg)
		}
	}
}

func TestIssue2920_ADryRunListsTheOutputsItChanges(t *testing.T) {
	c := connect(t)
	s := newSite2518(t, c)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": source2592()})
	dry := c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "dry_run": true, "files": []map[string]any{
		{"path": "_data/products/anvil.json", "content": `{"name":"Hammer","price":10}`},
		{"path": "_data/products/drill.json", "content": `{"name":"Drill","price":3}`},
		{"path": "_data/products/bolt.yaml", "delete": true},
	}})
	for kind, want := range map[string]string{"added": "products/drill/index.html", "changed": "products/anvil/index.html", "removed": "products/bolt/index.html"} {
		outputs, _ := dry["outputs"].(map[string]any)
		if !strings.Contains(asJSON(outputs[kind]), want) {
			t.Errorf("the dry run's %s outputs are %v, want %s", kind, outputs[kind], want)
		}
	}
	if number2588(dry["outputs_changed"]) < 3 {
		t.Errorf("the dry run counts %v", dry["outputs_changed"])
	}
	patch := c.call("manage_site", map[string]any{"command": "patch", "site": s.name, "path": "product.html", "dry_run": true, "edits": editOf("<h2>", "<h2 id=\"x\">")})
	if outputs, _ := patch["outputs"].(map[string]any); !strings.Contains(asJSON(outputs["changed"]), "products/anvil/index.html") {
		t.Errorf("a patch's dry run lists %v", patch["outputs"])
	}
}
