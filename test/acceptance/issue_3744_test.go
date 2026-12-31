//go:build integration

package acceptance

import (
	"bytes"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3744: a script run may call manage_site export, with the
// site's and the library's rules for the run's author; promote, rollback,
// domains and environments stay refused, and a command that moves nothing is
// refused naming the ones a run may use. There is nothing new to see in the
// portal: the zip is a file in Resources, where an export's always was.
//
// Wire forms: a script passes manage_site its command, site, environment,
// scope, path and filename as strings and rendered as a boolean through
// platform.call; manage_script takes command, name, source, cron and timezone
// as strings, params as a list of objects, args as an object and allow_writes
// as a boolean; manage_site publish takes archive as a string.

// exports3744 is a script that files a zip of the site's newest release.
func exports3744(site, folder string) string {
	return fmt.Sprintf(`def main():
    """Files a zip of the site's newest release."""
    out = platform.call("manage_site", {"command": "export", "site": %q, "environment": "dev", "rendered": False, "path": %q, "filename": run.params["file"]})
    platform.result({"reference": out["reference"], "files": out["files"], "link": "download_link" in out})
`, site, folder)
}

// draft3744 runs source once as c, writes allowed, and returns what it said.
func draft3744(t *testing.T, c *client, source string) string {
	t.Helper()
	return asJSON(draftRun1664(t, c, map[string]any{"name": nonce("acc-3744-"), "source": source, "allow_writes": true}))
}

func calls3744(args string) string {
	return "def main():\n    \"\"\"Calls the tool once.\"\"\"\n    platform.call(\"manage_site\", " + args + ")\n"
}

// TestIssue3744_AScheduledScriptKeepsACopyOfASite: a schedule's run exports
// dev into its author's library with every file, pictures included and no
// download link in its answer, and the zip publishes to another site's dev.
func TestIssue3744_AScheduledScriptKeepsACopyOfASite(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3744-")
	owner := connectAtFor(t, baseURL(), keyOwner2604, 5*time.Minute)
	publish3093(t, owner, s.name)
	folder := "acc-3744-" + unique1579()
	name := nonce("acc-3744-nightly-")
	owner.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3744: a nightly copy of a site.", "source": exports3744(s.name, folder),
		"params": []any{map[string]any{"name": "file", "type": "string", "required": true, "description": "The name of the zip."}},
	}, map[string]any{"file": "draft.zip"})
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
		for _, r := range asList(owner.call("manage_resource", map[string]any{"action": "list", "path": folder, "limit": 10})["resources"]) {
			_, _, _ = owner.callRaw("manage_resource", map[string]any{"action": "delete", "reference": asString(r["reference"])})
		}
	})
	scriptID := issue2179ScriptID(t, owner, name)
	owner.scheduleSet(name, "0 4 * * *", "UTC", map[string]any{"file": "nightly.zip"})
	t.Cleanup(func() { owner.schedulesOff(name) })
	issue1904Exec(t, issue2257DB(t), `UPDATE script_schedules SET next_run_at = NOW() - INTERVAL '1 second' WHERE script_id = $1`, scriptID)

	var run map[string]any
	awaited(t, "the schedule's run", func() bool {
		for _, r := range asList(owner.call("manage_script", map[string]any{"command": "runs", "name": name, "limit": 20})["runs"]) {
			if r["trigger"] == "schedule" && finished2659(r) {
				run = r
			}
		}
		return run != nil
	})
	if run["status"] != "succeeded" {
		t.Fatalf("the schedule's run %v", run)
	}
	got := issue2332Result(t, owner, fmt.Sprint(run["run_id"]))
	ref := asString(got["reference"])
	if ref == "" || got["files"] != float64(len(files3093)) || got["link"] != false {
		t.Fatalf("the run handed back %v", got)
	}
	if names := listed3089(t, owner, folder); !slices.Contains(names, "nightly.zip") {
		t.Errorf("the author's folder holds %v", names)
	}
	link := asString(owner.call("manage_resource", map[string]any{"action": "download_link", "reference": ref})["url"])
	entries := zipOf3093(t, link)
	for path, want := range files3093 {
		if !bytes.Equal(entries[path], want) {
			t.Errorf("%s in the zip is not the release's", path)
		}
	}

	other := newSite2604(t, keyOwner2604, "acc3744-copy-")
	owner.call("manage_site", map[string]any{"command": "publish", "site": other.name, "archive": ref})
	_, copied := export3093(t, owner, map[string]any{"site": other.name, "environment": "dev"})
	if !bytes.Equal(copied["img/logo.png"], png3093) || len(copied) != len(files3093) {
		t.Errorf("the site published from the zip holds %d files, the first %d", len(copied), len(files3093))
	}
}

// TestIssue3744_WhatMovesASiteStaysRefused: promote, rollback, a domain and an
// environment are refused in the words they were, and a command that moves
// nothing names the commands a run may use.
func TestIssue3744_WhatMovesASiteStaysRefused(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3744-moves-")
	owner := connectAs(t, keyOwner2604)
	publish3093(t, owner, s.name)
	for command, args := range map[string]string{
		"promote":         fmt.Sprintf(`{"command": "promote", "site": %q, "from": "dev", "to": "prod"}`, s.name),
		"rollback":        fmt.Sprintf(`{"command": "rollback", "site": %q, "environment": "dev"}`, s.name),
		"add_domain":      fmt.Sprintf(`{"command": "add_domain", "site": %q, "environment": "prod", "hostname": "acc3744.example.test"}`, s.name),
		"set_environment": fmt.Sprintf(`{"command": "set_environment", "site": %q, "environment": "qa"}`, s.name),
	} {
		if said := draft3744(t, owner, calls3744(args)); !strings.Contains(said, "manage_site "+command+" cannot be called from inside a script run") || !strings.Contains(said, "an automation never releases") {
			t.Errorf("%s: %s", command, firstRunes(said, 500))
		}
	}
	said := draft3744(t, owner, calls3744(fmt.Sprintf(`{"command": "grant", "site": %q, "email": %q, "level": "view"}`, s.name, emailPeer2604)))
	if !strings.Contains(said, "a run may use only these commands of manage_site") || !strings.Contains(said, "export") || strings.Contains(said, "never releases") {
		t.Errorf("grant does not name the commands a run may use: %s", firstRunes(said, 800))
	}
}

// TestIssue3744_ARunHasItsAuthorsAccess: an author who may not read the site is
// answered as for a site that does not exist, and one who may not write to the
// library is refused by the library, with no zip kept.
func TestIssue3744_ARunHasItsAuthorsAccess(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3744-access-")
	owner := connectAs(t, keyOwner2604)
	publish3093(t, owner, s.name)
	folder := "acc-3744-" + unique1579()
	export := func(site, scope string) string {
		return calls3744(fmt.Sprintf(`{"command": "export", "site": %q, "environment": "dev", "scope": %q, "path": %q, "filename": "copy.zip"}`, site, scope, folder))
	}

	peer := connectAs(t, keyPeer2604)
	missing := "acc3744-missing-" + unique1579()
	reason := func(site string) string {
		ran := draftRun1664(t, peer, map[string]any{"name": nonce("acc-3744-"), "source": export(site, "user"), "allow_writes": true})
		if ran["status"] != "failed" {
			t.Fatalf("a run of somebody without access to %s: %v", site, ran)
		}
		_, why, _ := strings.Cut(asString(ran["error"]), "Error in platform.call: ")
		return strings.ReplaceAll(why, site, "SITE")
	}
	if hidden, absent := reason(s.name), reason(missing); hidden == "" || hidden != absent {
		t.Errorf("a site its author may not read answers %q, one that does not exist %q", hidden, absent)
	}

	said := draft3744(t, owner, export(s.name, "global"))
	if !strings.Contains(said, `"status":"failed"`) || strings.Contains(said, "cannot be called from inside a script run") {
		t.Errorf("an export to a library its author may not write to: %s", firstRunes(said, 500))
	}
	status, _ := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/resources?search="+folder, nil)
	if names := listed3089(t, connect(t), folder); status != http.StatusOK || len(names) != 0 {
		t.Errorf("the refused export kept %v", names)
	}
	if names := listed3089(t, owner, folder); len(names) != 0 {
		t.Errorf("the refused export kept %v in the author's library", names)
	}
}
