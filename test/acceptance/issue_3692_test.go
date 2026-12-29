//go:build integration

package acceptance

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3692: a tool does its own domain's work. manage_site finds,
// edits, reads back and compares a site's files; manage_resource finds and
// edits a line of a file in the library, and a table over it follows;
// manage_asset given either's reference writes nothing and names the tool and
// the command. A script that still makes such a call is named by the query in
// the release notes and its next save is refused with the replacement (on the
// release before's own database: test/upgrade). The portal's pages use none of
// these calls and look as they did.
//
// Threat model: a site edit needs manage_site and the right to manage the site;
// a resource edit needs the right to replace the content (issue_3088_test.go);
// the audit row names the tool that was called.
//
// Wire forms: manage_site takes command, site, path, find and note as strings,
// file_edits as a list of objects whose path and content are strings, create a
// boolean and edits a list of {find, replace}, and base_version, from_version
// and to_version as integers. manage_resource takes action, reference, find and
// change_summary as strings and edits as a list. manage_asset takes action and
// asset_id as strings, asset_id in each form a reference has.

// TestIssue3692_ManageSiteAloneEditsASite finds a phrase, edits two files and
// adds a third in one release, reads one back and compares the two releases.
func TestIssue3692_ManageSiteAloneEditsASite(t *testing.T) {
	c := connect(t)
	s := site2588(t, c)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "files": []map[string]any{{"path": "plans.html", "content": "<h1>From $99</h1>\n"}}})
	found := c.call("manage_site", map[string]any{"command": "locate", "site": s.name, "find": "$99"})
	base := asInt(found["release"])
	if got := asJSON(found["files"]); !strings.Contains(got, "index.html") || !strings.Contains(got, "plans.html") {
		t.Fatalf("locate: %v", found)
	}
	since := time.Now().Add(-time.Second)
	out := c.call("manage_site", map[string]any{
		"command": "patch", "site": s.name, "base_version": base, "note": "New price",
		"file_edits": []map[string]any{
			{"path": "index.html", "edits": editOf("$99", "$89")},
			{"path": "plans.html", "edits": editOf("$99", "$89")},
			{"path": "terms.html", "create": true, "content": "<h1>Terms</h1>\n"},
		},
	})
	if asInt(out["files_changed"]) != 3 || asInt(out["release"]) != base+1 {
		t.Fatalf("patch: %v", out)
	}
	if got := c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "path": "plans.html"}); got["content"] != "<h1>From $89</h1>\n" {
		t.Errorf("reading back: %v", got)
	}
	diff := c.call("manage_site", map[string]any{"command": "diff", "site": s.name, "from_version": base, "to_version": base + 1})
	for _, p := range []string{"index.html", "plans.html", "terms.html"} {
		if !strings.Contains(asJSON(diff), p) {
			t.Errorf("the comparison with the release before does not name %s: %v", p, diff)
		}
	}
	issue1904Await(t, "the patch's audit row under manage_site", func() bool {
		return issue1904Count(t, devDB(t), `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_site' AND success AND timestamp >= $1
			AND parameters->>'command' = 'patch' AND parameters->>'site' = $2`, since, s.name) == 1
	})
}

// TestIssue3692_ManageResourceAloneEditsATable finds a line of a CSV that a
// table is registered over and edits it; the table reads the new row.
func TestIssue3692_ManageResourceAloneEditsATable(t *testing.T) {
	c := connect(t)
	stamp := unique1579()
	f := create3088(t, c, "", "stock-"+stamp+".csv", "text/csv", "region,units\nnorth,10\nsouth,20\n")
	table := asString(register1577(t, c, f.ref, "acc3692_"+stamp, nil)["query_table"])
	found := c.call("manage_resource", map[string]any{"action": "locate", "reference": f.ref, "find": "south"})
	if m := listOf(found, "matches"); len(m) != 1 || asInt(m[0]["line"]) != 3 {
		t.Fatalf("locate: %v", found)
	}
	c.call("manage_resource", map[string]any{"action": "patch", "reference": f.ref, "change_summary": "Count again", "edits": editOf("south,20", "south,45")})
	got := c.call("trino_query", map[string]any{
		"connection": scratchResourceConnection, "sql": "SELECT units FROM " + table + " WHERE region = 'south'",
		"purpose": "Acceptance #3692: the table reads the edited line.",
	})
	if !strings.Contains(asJSON(got), "45") {
		t.Errorf("the table does not follow the edit: %v", got)
	}
}

// TestIssue3692_ManageAssetRefusesAnothersReference: each content action, with a
// site's reference and a resource's in both forms, is refused naming the tool
// and the command, and nothing is written.
func TestIssue3692_ManageAssetRefusesAnothersReference(t *testing.T) {
	c := connect(t)
	s := site2588(t, c)
	f := create3088(t, c, "", "own-"+unique1579()+".txt", "text/plain", "ten $99\n")
	for _, action := range []string{"get_content", "outline", "locate", "stats", "diff", "patch"} {
		for ref, want := range map[string]string{
			s.ref("index.html"): "manage_site command=" + action,
			f.ref:               "manage_resource action=" + action,
			f.uri:               "manage_resource action=" + action,
		} {
			args := map[string]any{"action": action, "asset_id": ref}
			switch action {
			case "patch":
				args["edits"] = editOf("$99", "$1")
			case "locate":
				args["find"] = "$99"
			}
			if said := refused2539(t, c, "manage_asset", args); !strings.Contains(said, want) {
				t.Errorf("%s of %s does not name %q: %s", action, ref, want, said)
			}
		}
	}
	if n := len(releases2588(t, c, s)); n != 1 {
		t.Errorf("a refused patch left %d releases", n)
	}
	if got := version3088(t, c, f); got != 1 {
		t.Errorf("a refused patch left version %d of the file", got)
	}
}

// TestIssue3692_NoTextSendsAnAgentToManageAsset: neither tool's own description
// and no built-in page names manage_asset for a site's or a resource's files.
func TestIssue3692_NoTextSendsAnAgentToManageAsset(t *testing.T) {
	c := connect(t)
	for _, tool := range c.tools() {
		if tool.Name != "manage_site" && tool.Name != "manage_resource" {
			continue
		}
		if text := tool.Description + asJSON(tool.InputSchema); strings.Contains(text, "manage_asset") {
			t.Errorf("%s names manage_asset: %.200s", tool.Name, text[strings.Index(text, "manage_asset"):])
		}
	}
	rows, err := devDB(t).QueryContext(t.Context(), `SELECT slug, line FROM portal_knowledge_pages, LATERAL regexp_split_to_table(body, E'\n') AS line
		WHERE builtin AND deleted_at IS NULL AND line ~ 'manage_asset[^.]*(mcp:site:|mcp:resource:|path_pattern|file_edits)'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // read to its end
	for rows.Next() {
		var slug, line string
		if err := rows.Scan(&slug, &line); err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s sends a reader to manage_asset: %.300s", slug, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// TestIssue3692_AScriptThatMakesTheCallIsFoundAndRefused: the notes' query
// names a stored script that patches a resource through manage_asset, and
// creating such a script is refused with the call that replaces it.
func TestIssue3692_AScriptThatMakesTheCallIsFoundAndRefused(t *testing.T) {
	c := connect(t)
	for want, args := range map[string]string{
		"manage_site command=patch":       `{"action": "patch", "asset_id": "mcp:site:docs/dev/index.html", "edits": []}`,
		"manage_resource action=locate":   `{"action": "locate", "asset_id": "mcp:resource:" + "abc", "find": "x"}`,
		"manage_site command=get_content": `{"action": "get_content", "asset_id": "mcp:site:%s/dev/index.html" % "docs"}`,
	} {
		source := fmt.Sprintf("def main():\n    \"\"\"Reads a file.\"\"\"\n    platform.result(platform.call(\"manage_asset\", %s))\n", args)
		out, _, err := c.callRaw("manage_script", map[string]any{"command": "create", "name": "acc-3692-" + unique1579(), "description": "Acceptance #3692.", "source": source})
		if err != nil {
			t.Fatal(err)
		}
		if said := asJSON(out.Content); !strings.Contains(said, want) {
			t.Errorf("saving a call of %s is not refused with %q: %.600s", args, want, said)
		}
	}
	name := "acc-3692-" + unique1579()
	c.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3692.", "source": "def main():\n    \"\"\"Answers one.\"\"\"\n    platform.result({\"n\": 1})\n"}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if _, err := devDB(t).ExecContext(t.Context(), `UPDATE script_versions SET source_code = 'platform.call("manage_asset", {"action": "patch", "asset_id": "mcp:resource:x"})'
		WHERE script_id = (SELECT id FROM scripts WHERE name = $1)`, name); err != nil {
		t.Fatal(err)
	}
	query, err := os.ReadFile("../upgrade/testdata/v1.200.1-affected.sql")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "docker", "exec", "acme-dev-postgres", "psql", "-U", "platform", "-d", "mcp_platform", "-Atc", string(query)) // #nosec G204 -- the dev stack's own database
	named, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(named), "script|"+name+"|") {
		t.Errorf("the notes' query does not name %s: %v %.400s", name, err, named)
	}
}
