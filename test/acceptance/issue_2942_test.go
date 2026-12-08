//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2942: run_draft, validate and test take source_ref, as the
// saves do, and a draft timeout past the caller's limit runs at the limit.
//
// Wire forms: manage_script takes command, name, source and source_ref as JSON
// strings, source_ref in both its forms, mcp:resource:<id> and the file's
// mcp:// address, and timeout_seconds as a JSON number.

func TestIssue2942_DraftingTakesASourceRef(t *testing.T) {
	c := connect(t)
	source := source2919(7, 7)
	ref, uri := stored2114(t, c, unique1579(), source)
	name := "acc-2942-" + unique1579()
	for _, command := range []string{"run_draft", "validate", "test"} {
		want := comparable2942(c.call("manage_script", map[string]any{"command": command, "name": name, "source": source}))
		for _, at := range []string{ref, uri} {
			got := comparable2942(c.call("manage_script", map[string]any{"command": command, "name": name, "source_ref": at}))
			if got != want {
				t.Errorf("%s of %s:\n got %s\nwant %s", command, at, got, want)
			}
		}
		res, text, _ := c.callRaw("manage_script", map[string]any{"command": command, "name": name, "source": source, "source_ref": ref})
		if !res.IsError {
			t.Errorf("%s took both source and source_ref: %s", command, text)
		}
		// A file the caller cannot read is refused in the words create uses.
		peer := connectAs(t, devPeerAPIKey)
		_, theirs, _ := peer.callRaw("manage_script", map[string]any{"command": command, "name": name, "source_ref": ref})
		_, create, _ := peer.callRaw("manage_script", map[string]any{"command": "create", "name": name, "source_ref": ref})
		// Only what the deployment adds after the refusal's code may differ.
		theirs, _, _ = strings.Cut(theirs, "(code:")
		create, _, _ = strings.Cut(create, "(code:")
		if theirs != create || !strings.Contains(theirs, "no managed resource you can read") || strings.Contains(theirs, "Publishes a number") {
			t.Errorf("%s of an unreadable file: %q; create says %q", command, theirs, create)
		}
	}
}

// comparable2942 is what a drafting command answered, without what differs
// between two runs of one source.
func comparable2942(out map[string]any) string {
	if out["status"] != nil && out["result"] != nil {
		return asJSON([]any{out["status"], out["result"]})
	}
	for k := range out {
		if strings.Contains(k, "ms") || strings.Contains(k, "duration") || k == "recording" || strings.HasSuffix(k, "_id") {
			delete(out, k)
		}
	}
	for _, it := range listOf(out, "tests") {
		delete(it, "duration_ms")
	}
	return asJSON(out)
}

func TestIssue2942_ADraftRunsAtTheCallersLimit(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	out := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-2942-limit-" + unique1579(), "source": source2919(1, 1), "timeout_seconds": 300,
	})
	if out["status"] != "succeeded" || !strings.Contains(asJSON(out["timeout_note"]), "60") {
		t.Fatalf("a draft asking for 300 seconds: %v", out)
	}
}
