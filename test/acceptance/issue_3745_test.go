//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3745: manage_feedback list answers the threads of an item
// with what was said in each, in one call.
//
// Wire forms: messages is a boolean; limit is a number; asset_id is a string.

// threads3745 opens n threads on a new asset, each with a reply, and gives the
// asset and their ids.
func threads3745(t *testing.T, c *client, n int) (asset string, ids []string) {
	t.Helper()
	asset = issue2290Asset(t, c, "3745 designs")
	for i := range n {
		id := openThread2580(t, c, map[string]any{"kind": "comment", "target_type": "asset", "asset_id": asset, "body": fmt.Sprintf("Design %d has my vote", i+1)})
		reply3745(t, c, id, fmt.Sprintf("And mine for %d", i+1))
		ids = append(ids, id)
	}
	return asset, ids
}

func reply3745(t *testing.T, c *client, thread, said string) {
	t.Helper()
	if status, out := c.rest(http.MethodPost, threads2580+"/"+thread+"/events", jsonBody(t, map[string]any{"event_type": "comment", "body": said})); status != http.StatusCreated {
		t.Fatalf("replying: %d %v", status, out)
	}
}

func TestIssue3745_OneCallAnswersWhatFortyDid(t *testing.T) {
	c := connect(t)
	asset, ids := threads3745(t, c, 40)
	all := asList(c.call("manage_feedback", map[string]any{"action": "list", "asset_id": asset, "messages": true, "limit": 50})["threads"])
	if len(all) != len(ids) {
		t.Fatalf("answered %d threads, want %d", len(all), len(ids))
	}
	for _, thread := range all {
		id := asString(thread["id"])
		if !slices.Contains(ids, id) {
			t.Errorf("a thread of something else: %v", thread)
		}
		one := c.call("manage_feedback", map[string]any{"action": "get", "thread_id": id})
		if got, want := asJSON(thread["events"]), asJSON(one["events"]); got != want || len(asList(one["events"])) != 2 {
			t.Errorf("the messages of %s:\n  list %s\n  get  %s", id, got, want)
		}
	}
	for _, thread := range asList(c.call("manage_feedback", map[string]any{"action": "list", "asset_id": asset})["threads"]) {
		if _, has := thread["events"]; has {
			t.Fatalf("without messages the answer has them: %v", thread)
		}
	}
}

func TestIssue3745_ALongThreadHasItsNewestAndSaysHowMany(t *testing.T) {
	c := connect(t)
	asset, ids := threads3745(t, c, 1)
	for i := range 298 {
		reply3745(t, c, ids[0], fmt.Sprintf("Reply %d", i+1))
	}
	one := asList(c.call("manage_feedback", map[string]any{"action": "list", "asset_id": asset, "messages": true})["threads"])[0]
	events := asList(one["events"])
	if len(events) != 200 || asInt(one["event_count"]) != 300 || asInt(one["events_left_out"]) != 100 {
		t.Fatalf("%d messages of %v, %v left out", len(events), one["event_count"], one["events_left_out"])
	}
	if events[0]["body"] != "Reply 99" || events[199]["body"] != "Reply 298" {
		t.Errorf("from %v to %v, want the newest, oldest first", events[0]["body"], events[199]["body"])
	}
}

func TestIssue3745_AReaderGetsNoThreadTheyMayNotOpen(t *testing.T) {
	c := connect(t)
	asset, _ := threads3745(t, c, 2)
	other := connectAs(t, keyOutsider2892)
	for _, args := range []map[string]any{{}, {"messages": true}} {
		args["action"], args["asset_id"] = "list", asset
		res, text, err := other.callRaw("manage_feedback", args)
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError || strings.Contains(text, "my vote") || strings.Contains(text, `"total"`) {
			t.Errorf("somebody who does not open the asset is answered with %v: %s", args, text)
		}
	}
}

// TestIssue3745_AScriptReadsThemInOneCall: and the check of its code has nothing
// to say, as it had of a get for each thread.
func TestIssue3745_AScriptReadsThemInOneCall(t *testing.T) {
	c := connect(t)
	asset, _ := threads3745(t, c, 3)
	name := "acc3745-" + unique1579()
	source := func(body string) string {
		return "def main():\n    \"\"\"Collects the votes on the designs.\"\"\"\n" + body + "\n"
	}
	saved := c.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3745.", "source": source(fmt.Sprintf(`    found = platform.call("manage_feedback", {"action": "list", "asset_id": %q, "messages": True})
    platform.result([e["body"] for t in found["threads"] for e in t["events"]])`, asset))}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if w := asJSON(saved["warnings"]); strings.Contains(w, "loop") {
		t.Errorf("the check of the code says %s", w)
	}
	if out := asJSON(c.call("run_script", map[string]any{"name": name})); strings.Count(out, "has my vote") != 3 || strings.Count(out, "And mine for") != 3 {
		t.Errorf("the script answered %s", out)
	}
}
