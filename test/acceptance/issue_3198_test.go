//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3198: a draft's writes are one entry for each distinct call
// with how many times it was made, and writes_total, in run_draft, in get_run
// on a draft run in the background and on the portal's dry run. A save names
// the shared functions its change added and counts the ones it left alone.
//
// Wire forms: manage_script run_draft takes allow_writes and timeout_seconds
// as a JSON boolean and a JSON number, patch edits as a JSON array of objects
// and verbose as a boolean, sent as true, as false and left out; the portal's
// dry run takes one JSON object. No parameter admits a second form.

// files3198 files creates resources under a name of its own, deletes the first
// deletes of them, and then, when asked, files the last one a second time,
// which is refused.
func files3198(creates, deletes int, repeat bool) string {
	last := ""
	if repeat {
		last = "\n    file(" + fmt.Sprint(creates-1) + ")"
	}
	return fmt.Sprintf(`def file(i):
    """Files one resource and prints its reference."""
    out = platform.call("manage_resource", {
        "action": "create",
        "filename": "acc-3198-%[1]s-%%d.txt" %% i,
        "display_name": "Acceptance 3198",
        "path": "acceptance",
        "description": "Acceptance #3198: filed by a draft that was allowed to write.",
        "content": "file %%d\n" %% i,
        "content_type": "text/plain",
    })
    reference = "mcp:resource:" + out["resource_id"]
    print("filed=" + reference)
    return reference


def main():
    """Files a batch and deletes the first of it."""
    filed = [file(i) for i in range(%[2]d)]
    for reference in filed[:%[3]d]:
        platform.call("manage_resource", {"action": "delete", "reference": reference})%[4]s
`, unique1579(), creates, deletes, last)
}

// clean3198 removes what a draft filed, named in its log.
func clean3198(t *testing.T, c *client, draft map[string]any) {
	t.Helper()
	log, _ := draft["log"].(string)
	t.Cleanup(func() {
		for _, line := range strings.Split(log, "\n") {
			if _, id, filed := strings.Cut(line, "filed=mcp:resource:"); filed {
				_, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+strings.TrimSpace(id), http.NoBody)
			}
		}
	})
}

// counted3198 fails unless the answer's writes are the creates and the
// deletes, one entry each, with their total.
func counted3198(t *testing.T, where string, draft map[string]any, creates, deletes int) {
	t.Helper()
	want := []map[string]any{{"tool": "manage_resource", "call": "manage_resource action=create", "count": creates}}
	if deletes > 0 {
		want = append(want, map[string]any{"tool": "manage_resource", "call": "manage_resource action=delete", "count": deletes})
	}
	if asJSON(draft["writes"]) != asJSON(want) || draft["writes_total"] != float64(creates+deletes) {
		t.Errorf("%s reports writes %s, writes_total %v; want %s and %d", where, asJSON(draft["writes"]), draft["writes_total"], asJSON(want), creates+deletes)
	}
}

// Criterion 1: a draft that files fifty and deletes two is two entries, and so
// is the same draft read with get_run after it ran in the background.
func TestIssue3198_ADraftsWritesAreCounted(t *testing.T) {
	c := connectFor(t, 15*time.Minute)
	name := endpointName("acc-3198")
	ran := draftRun1664(t, c, map[string]any{"name": name, "source": files3198(50, 2, false), "allow_writes": true})
	clean3198(t, c, ran)
	if ran["status"] != "succeeded" {
		t.Fatalf("the draft did not succeed: %v", ran)
	}
	counted3198(t, "run_draft", ran, 50, 2)

	started := draftRun1664(t, c, map[string]any{"name": name, "source": files3198(50, 2, false), "allow_writes": true, "timeout_seconds": 600})
	runID, _ := started["run_id"].(string)
	if started["status"] != "running" || runID == "" {
		t.Fatalf("a ten-minute draft did not answer with a running run id: %v", started)
	}
	var got map[string]any
	waitFor(t, "the background draft's end", func() (bool, string) {
		got = c.call("manage_script", map[string]any{"command": "get_run", "run_id": runID})
		return got["status"] != "running", fmt.Sprint(got["status"])
	})
	report := asMap(got["draft"])
	clean3198(t, c, report)
	if got["status"] != "succeeded" {
		t.Fatalf("the background draft did not succeed: %v", got)
	}
	counted3198(t, "get_run", report, 50, 2)
}

// Criterion 2: a draft that fails on its thirtieth write reports the ones made
// before it, and one stopped at a write it may not make names that write, as
// before, with none made.
func TestIssue3198_AFailedDraftReportsTheWritesBeforeIt(t *testing.T) {
	c := connect(t)
	name := endpointName("acc-3198-fails")
	ran := draftRun1664(t, c, map[string]any{"name": name, "source": files3198(29, 0, true), "allow_writes": true})
	clean3198(t, c, ran)
	if message, _ := ran["error"].(string); ran["status"] != "failed" || !strings.Contains(message, "already exists") {
		t.Fatalf("the thirtieth write did not fail the draft: %v", ran)
	}
	counted3198(t, "the failed draft", ran, 29, 0)

	barred := draftRun1664(t, c, map[string]any{"name": name, "source": files3198(1, 0, false), "allow_writes": false})
	refused := asMap(barred["refused_write"])
	if refused["tool"] != "manage_resource" || refused["call"] != "manage_resource action=create" {
		t.Errorf("the refused write reads %v", barred["refused_write"])
	}
	if writes, _ := barred["writes"].([]any); len(writes) != 0 {
		t.Errorf("a draft that wrote nothing reports %v", barred["writes"])
	}
}

// Criterion 3: the portal's dry run answers the same entries and total.
func TestIssue3198_ThePortalsDryRunAnswersTheSame(t *testing.T) {
	c := connect(t)
	name := endpointName("acc-3198-portal")
	c.saveScript(map[string]any{"command": "create", "name": name, "source": echo2408}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	status, ran := c.rest(http.MethodPost, "/api/v1/portal/scripts/"+issue2179ScriptID(t, c, name)+"/dry-run",
		jsonBody(t, map[string]any{"source": files3198(50, 2, false), "allow_writes": true}))
	clean3198(t, c, ran)
	if status != http.StatusOK || ran["status"] != "succeeded" {
		t.Fatalf("the dry run answered %d %v", status, ran)
	}
	counted3198(t, "the dry run", ran, 50, 2)
}

// functions3198 is the functions a save's shared_code names.
func functions3198(t *testing.T, out map[string]any) string {
	t.Helper()
	names := []string{}
	for _, row := range shared2273(t, out) {
		names = append(names, fmt.Sprint(row["function"]))
	}
	return strings.Join(names, ",")
}

// Criterion 4: a first save names every shared function; a patch that leaves
// them alone names none and counts them, and lists them when asked; a patch
// that adds one names that one.
func TestIssue3198_ASaveNamesTheSharedFunctionsItAdds(t *testing.T) {
	c := connect(t)
	s := newStamp2273()
	createScript2273(t, c, s.name("first"), script2273("last_week(20)", s.lastWeek("last_week", "day", "start", "end"))+`
`+s.pageThrough("pages_of")+`
def test_pages():
    """Cuts three rows into two pages."""
    assert.eq(len(pages_of([1, 2, 3], 2)), 2)
`)
	name := s.name("second")
	created := createScript2273(t, c, name, script2273("prior_week(20)", s.lastWeek("prior_week", "day", "start", "end")))
	if got := functions3198(t, created); got != "prior_week" || created["shared_code_count"] != float64(0) {
		t.Errorf("the first save names %q and counts %v; want prior_week and 0", got, created["shared_code_count"])
	}

	patch := func(args map[string]any, edits ...any) map[string]any {
		args["edits"], args["change_summary"], args["user_agreed"] = edits, "The edit this acceptance criterion makes.", true
		out := manage3168(c, "patch", name, args)
		if out["status"] != "updated" {
			t.Fatalf("the patch was not saved: %v", out)
		}
		return out
	}
	for form, args := range map[string]map[string]any{"left out": {}, "false": {"verbose": false}} {
		find, with := "what the helper made", "what that helper made"
		if form == "false" {
			find, with = "Uses a helper", "Uses one helper"
		}
		out := patch(args, edit2919(find, with))
		if got := functions3198(t, out); got != "" || out["shared_code_count"] != float64(1) {
			t.Errorf("with verbose %s, a patch leaving the function alone names %q and counts %v; want none and 1", form, got, out["shared_code_count"])
		}
	}
	if out := patch(map[string]any{"verbose": true}, edit2919("The seven days", "Seven days")); functions3198(t, out) != "prior_week" {
		t.Errorf("with verbose the patch names %q; want prior_week", functions3198(t, out))
	}

	out := patch(map[string]any{}, edit2919("def main():", s.pageThrough("cut_pages")+`

def test_cut_pages():
    """Cuts three rows into two pages."""
    assert.eq(len(cut_pages([1, 2, 3], 2)), 2)


def main():`))
	if got := functions3198(t, out); got != "cut_pages" || out["shared_code_count"] != float64(1) {
		t.Errorf("a patch adding cut_pages names %q and counts %v; want cut_pages and 1", got, out["shared_code_count"])
	}
}
