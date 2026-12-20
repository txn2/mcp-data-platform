//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3065: platform.publish takes the name platform.export wrote
// an output under.
//
// Wire forms: notify's asset is a string, sent as an output's name, an asset's
// id and an asset's portal URL; run_script's name and manage_script test's name
// and source are strings. No parameter here admits a second JSON form.

// publish3065 is the test a script that publishes is saved with: an unsaved
// script has no output to publish, so its draft cannot be the test.
func publish3065(asset, exported string) string {
	bodies := "[]"
	if exported != "" {
		bodies = fmt.Sprintf("[%q]", "<h1>Stock "+exported+"</h1>")
	}
	return fmt.Sprintf(`
def test_publishes():
    """One publish, of the output the script names."""
    testing.answer("notify", {"action": "publish"}, {"channel": "", "kind": "people", "queued": 1, "delivered": False, "detail": "queued"})
    main()
    out = testing.outputs()
    assert.eq([e.body for e in out.exports], %s)
    assert.eq([n["asset"] for n in out.notifies], [%q])
`, bodies, asset)
}

// saved3065 saves source as c's script and returns its name.
func saved3065(t *testing.T, c *client, label, source string) string {
	t.Helper()
	name := "acc-3065-" + label + "-" + unique1579()
	out := c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #3065.", "source": source})
	if out["status"] != "created" {
		t.Fatalf("%s was not saved: %v", name, out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return name
}

// run3065 runs c's script and returns the run, which must succeed.
func run3065(t *testing.T, c *client, name string) map[string]any {
	t.Helper()
	run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if run["status"] != "succeeded" {
		t.Fatalf("the run of %s: %v", name, run)
	}
	return run
}

// written3065 is the asset the run wrote as its only output.
func written3065(t *testing.T, c *client, run map[string]any) string {
	t.Helper()
	outputs := listOf(run, "outputs")
	if len(outputs) != 1 {
		t.Fatalf("the run wrote %v, want one output", run["outputs"])
	}
	id, _ := outputs[0]["asset_id"].(string)
	if id == "" {
		t.Fatalf("the output names no asset: %v", outputs[0])
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id
}

// exporting3065 exports out and publishes what publish names, to the people or
// channel to says.
func exporting3065(out, to, publish string) string {
	return fmt.Sprintf(`def main():
    """Files the page and sends it."""
    platform.export(%q, "<h1>Stock %s</h1>", format = "html")
    platform.publish(%s, name = %q)
`, out, out, to, publish)
}

// publishing3065 only publishes.
func publishing3065(to, publish string) string {
	return fmt.Sprintf(`def main():
    """Sends a page."""
    platform.publish(%s, name = %q)
`, to, publish)
}

// failed3065 runs a script whose publish is refused and returns the run as
// text.
func failed3065(t *testing.T, c *client, name string) string {
	t.Helper()
	_, text, err := c.callRaw("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if err != nil {
		t.Fatalf("run_script %s: %v", name, err)
	}
	if strings.Contains(text, `"succeeded"`) {
		t.Fatalf("%s published an output it does not have: %s", name, text)
	}
	return text
}

// TestIssue3065_PeopleAreSentAnOutputByItsName: in the run that exports it, in
// a later run that exports nothing, and still by the asset's id and its URL.
func TestIssue3065_PeopleAreSentAnOutputByItsName(t *testing.T) {
	m := newTeam3044(t, nil)
	owner, reader := m.person("3065-owner"), m.person("3065-reader")
	out := "stock-" + unique1579()
	to := fmt.Sprintf("people = [%q]", reader.email)

	name := saved3065(t, owner.mcp, "people", exporting3065(out, to, out)+publish3065(out, out))
	assetID := written3065(t, owner.mcp, run3065(t, owner.mcp, name))
	title := fmt.Sprint(owner.mcp.call("manage_asset", map[string]any{"action": "get", "asset_id": assetID})["name"])
	arrived := func(when string, want int) {
		t.Helper()
		rows := awaitInbox(t, sessionInbox(t, reader.externalSession), reader.email, title, want)
		if rows[0]["item_id"] != assetID {
			t.Errorf("%s the reader was sent %v, want the asset %s", when, rows[0], assetID)
		}
	}
	arrived("published in the run that exports it,", 1)
	if !opens3044(t, reader, assetID) {
		t.Error("the reader cannot open what they were sent")
	}

	edits := []struct{ when, publish string }{
		{"published by name in a run that exports nothing,", out},
		{"published by the asset's id,", assetID},
		{"published by the asset's URL,", owner.mcp.base + "/portal/assets/" + assetID},
	}
	for i, e := range edits {
		updated := owner.mcp.call("manage_script", map[string]any{
			"command": "update", "name": name, "source": publishing3065(to, e.publish) + publish3065(e.publish, ""),
			"change_summary": "Publishes without exporting.", "user_agreed": true,
		})
		if updated["status"] != "updated" {
			t.Fatalf("%s the edit was not saved: %v", e.when, updated)
		}
		run3065(t, owner.mcp, name)
		arrived(e.when, i+2)
	}
}

// TestIssue3065_AChannelIsSentAnOutputByItsName: the post links the asset the
// run wrote.
func TestIssue3065_AChannelIsSentAnOutputByItsName(t *testing.T) {
	c := connect(t)
	env := botChannel2088(t, c)
	out := "channel-" + unique1579()
	to := fmt.Sprintf("channel = %q, target = %q", chan2088, env.channelID)
	name := saved3065(t, c, "channel", exporting3065(out, to, out)+publish3065(out, out))
	assetID := written3065(t, c, run3065(t, c, name))

	title := fmt.Sprint(c.call("manage_asset", map[string]any{"action": "get", "asset_id": assetID})["name"])
	var post mattermostPost
	waitFor(t, "the post about "+title, func() (bool, string) {
		p, ok := mattermostPostWith(t, env, title)
		post = p
		return ok, "waiting"
	})
	i := strings.Index(post.message, "/portal/view/")
	if i < 0 {
		t.Fatalf("the post carries no link: %q", post.message)
	}
	link := strings.TrimRight(strings.Fields(post.message[i:])[0], ")>")
	if status, body := rawGet(t, c.base, link+"/content", c.apiKey); status != http.StatusOK || !strings.Contains(string(body), "Stock "+out) {
		t.Errorf("the post's link opens %d %s, want the page the run wrote", status, body)
	}
}

// TestIssue3065_ANameTheScriptHasNoOutputUnderIsRefused: the refusal names the
// script's own outputs and no other script's, and another script's output of
// the name is not published.
func TestIssue3065_ANameTheScriptHasNoOutputUnderIsRefused(t *testing.T) {
	m := newTeam3044(t, nil)
	owner, reader := m.person("3065-own"), m.person("3065-sent")
	to := fmt.Sprintf("people = [%q]", reader.email)
	mine, theirs := "mine-"+unique1579(), "theirs-"+unique1579()

	other := saved3065(t, owner.mcp, "other", exporting3065(theirs, to, theirs)+publish3065(theirs, theirs))
	written3065(t, owner.mcp, run3065(t, owner.mcp, other))

	// The same person's second script: it wrote one output, and names the
	// first script's.
	second := saved3065(t, owner.mcp, "second", exporting3065(mine, to, theirs)+publish3065(theirs, mine))
	text := failed3065(t, owner.mcp, second)
	if !strings.Contains(text, "this script's outputs are") || !strings.Contains(text, mine) {
		t.Errorf("the refusal does not name the script's outputs: %s", text)
	}

	// One that has written nothing says so.
	third := saved3065(t, owner.mcp, "third", publishing3065(to, theirs)+publish3065(theirs, ""))
	text = failed3065(t, owner.mcp, third)
	if !strings.Contains(text, "this script has written no outputs") || strings.Contains(text, mine) {
		t.Errorf("a script with no output is told %s", text)
	}

	// Nothing was sent by either: the reader holds the first script's one.
	if status, inbox := reader.do(t, http.MethodGet, "/api/v1/portal/notifications", nil); status == http.StatusOK &&
		(strings.Contains(asJSON(inbox), second) || strings.Contains(asJSON(inbox), third)) {
		t.Errorf("a refused publish reached the reader: %v", inbox)
	}
}

// TestIssue3065_ATestOfAMisspelledNameSaysSo: a test that publishes a name the
// script never exported carries a note, and one that publishes what it exports
// does not.
func TestIssue3065_ATestOfAMisspelledNameSaysSo(t *testing.T) {
	c := connect(t)
	to := `people = ["dana@example.com"]`
	for publish, noted := range map[string]bool{"stock-page": false, "stok-page": true} {
		out := c.call("manage_script", map[string]any{
			"command": "test", "name": "acc-3065-test-" + unique1579(),
			"source": exporting3065("stock-page", to, publish) + publish3065(publish, "stock-page"),
		})
		if !testsPassed(out) {
			t.Fatalf("publishing %q: the test did not pass: %v", publish, out)
		}
		said := strings.Contains(asJSON(firstTest1939(t, out)["notes"]), "was not checked: this test writes no output of that name")
		if said != noted {
			t.Errorf("publishing %q: the note is there = %v, want %v: %v", publish, said, noted, out)
		}
	}
}
