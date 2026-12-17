//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3103: a save resolves a script's load with the claims a
// draft run uses, so a file in the saver's own library, keyed by their user
// id, and a file in their persona's library save; another person's file is
// refused without saying whether it exists, naming the res: forms a save
// reads.
//
// Wire forms: the res: module and its NAME = "text" binding are Starlark in
// the source; manage_resource's action, path, filename, display_name,
// description, content, content_type, scope, scope_id and reference, and
// manage_script's command, name, description and source, are sent as typed
// JSON strings; run_script's wait_seconds is an integer.

const page3103 = "<h1>Invoice</h1>"

// file3103 files the page through c and answers its res: module and its
// reference.
func file3103(t *testing.T, c *client, stamp string, scope map[string]any) (module, reference string) {
	t.Helper()
	args := map[string]any{
		"action": "create", "path": "templates/acc-3103-" + stamp, "filename": "invoice.html",
		"display_name": "Invoice page " + stamp, "description": "Acceptance #3103: a page a script loads.",
		"content": page3103, "content_type": "text/html",
	}
	for k, v := range scope {
		args[k] = v
	}
	created := c.call("manage_resource", args)
	reference, _ = created["reference"].(string)
	uri, _ := created["uri"].(string)
	if reference == "" || !strings.HasPrefix(uri, "mcp://") {
		t.Fatalf("the page was not filed: %v", created)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": reference, "force": true})
	})
	return "res:" + strings.TrimPrefix(uri, "mcp://"), reference
}

func TestIssue3103_AFileInTheSaversOwnLibrarySaves(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	stamp := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	module, _ := file3103(t, owner, stamp, nil)
	if !strings.HasPrefix(module, "res:user/") {
		t.Fatalf("the owner's file is not in their own library: %s", module)
	}
	name := "acc-3103-own-" + stamp
	t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })

	checked := owner.call("manage_script", map[string]any{"command": "validate", "name": name, "source": source2113(module)})
	if strings.Contains(asJSON(checked), "cannot be read") {
		t.Fatalf("validate refused the saver's own file: %v", checked)
	}
	owner.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3103: loads a page from its saver's library.",
		"source": source2113(module),
	}, nil)
	if js, _ := run2113(t, owner, name); js != page3103 {
		t.Errorf("the saved run read %q; want the page", js)
	}
}

func TestIssue3103_AnotherPersonsFileIsRefusedWithoutSayingItExists(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	peer := connectAs(t, devPeerAPIKey)
	stamp := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	module, _ := file3103(t, owner, stamp, nil)
	missing := strings.Replace(module, "invoice.html", "absent.html", 1)

	refusals := map[string]string{}
	for label, load := range map[string]string{"held": module, "missing": missing} {
		name := "acc-3103-peer-" + label + "-" + stamp
		t.Cleanup(func() { _, _, _ = peer.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
		out := peer.call("manage_script", map[string]any{
			"command": "create", "name": name, "description": "Acceptance #3103: loads another person's page.",
			"source": source2113(load),
		})
		if out["status"] == "created" {
			t.Fatalf("a load of the owner's %s file was saved by the peer: %v", label, out)
		}
		delete(out, "platform_feedback") // said once a session, to whichever refusal comes first
		text := asJSON(out)
		if !strings.Contains(text, "res:global/") || !strings.Contains(text, "res:persona/") || !strings.Contains(text, "res:user/") {
			t.Errorf("the refusal does not name the res: forms a save reads: %s", firstRunes(text, 600))
		}
		// The refusal repeats the path the peer wrote, in its res: and mcp://
		// forms; everything else must be the same for both.
		asURI := "mcp://" + strings.TrimPrefix(load, "res:")
		refusals[label] = strings.NewReplacer(name, "", load, "", asURI, "").Replace(text)
	}
	if held, missing := refusals["held"], refusals["missing"]; held != missing {
		at := 0
		for at < len(held) && at < len(missing) && held[at] == missing[at] {
			at++
		}
		from := max(at-200, 0)
		t.Errorf("the refusal tells an existing file from a missing one, from byte %d:\n held:    %s\n missing: %s",
			at, firstRunes(held[from:], 400), firstRunes(missing[from:], 400))
	}
}

func TestIssue3103_AFileInThePersonasLibrarySaves(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	stamp := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	module, _ := file3103(t, admin, stamp, map[string]any{"scope": "persona", "scope_id": "collaborator"})
	name := "acc-3103-persona-" + stamp
	t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	owner.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3103: loads a page from its persona's library.",
		"source": source2113(module),
	}, nil)
	if js, _ := run2113(t, owner, name); js != page3103 {
		t.Errorf("the saved run read %q; want the page", js)
	}
}
