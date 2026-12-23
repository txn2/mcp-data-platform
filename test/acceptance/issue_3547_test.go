//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Acceptance for #3547: a prompt an administrator creates with placeholders in
// its text has those arguments, each with its description and required mark,
// and somebody using the prompt is asked for them. The dialog reading the
// placeholders out of the text and keeping them in step is the vitest cases of
// ui/src/pages/prompts/promptEditing.test.tsx; this criterion sends what the
// dialog sends and reads the prompt as an agent does.
//
// Wire forms: POST and PUT /api/v1/admin/prompts take JSON objects whose
// arguments is an array of {name, description, required}; prompts/list takes
// no arguments.

func TestIssue3547_AnAdministratorsPromptHasItsArguments(t *testing.T) {
	c := connect(t)
	name := "acc-3547-" + unique1579()
	argument := func(n, d string, r bool) map[string]any {
		return map[string]any{"name": n, "description": d, "required": r}
	}
	status, made := c.rest(http.MethodPost, "/api/v1/admin/prompts", jsonBody(t, map[string]any{
		"name": name, "description": "Acceptance #3547", "scope": "global", "enabled": true,
		"content":   "Compare {{store}} with {{compare_to}}.",
		"arguments": []any{argument("store", "Store number or name", true), argument("compare_to", "", false)},
	}))
	id := asString(made["id"])
	if status != http.StatusCreated || id == "" {
		t.Fatalf("creating the prompt: %d %v", status, made)
	}
	path := "/api/v1/admin/prompts/" + id
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, path, http.NoBody) })
	reads := func(what string, want map[string]bool) {
		t.Helper()
		status, out := c.rest(http.MethodGet, path, http.NoBody)
		got := listOf(out, "arguments")
		if status != http.StatusOK || len(got) != len(want) {
			t.Fatalf("%s: %d, arguments %v, want %v", what, status, got, want)
		}
		for _, a := range got {
			required, named := want[asString(a["name"])]
			if !named || (a["required"] == true) != required {
				t.Errorf("%s: argument %v, want %v", what, a, want)
			}
		}
	}
	reads("after creating it", map[string]bool{"store": true, "compare_to": false})

	// Editing the text sends the arguments the new text names. The text of a
	// prompt people already use waits for an administrator to approve it.
	status, out := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{
		"content": "Report on {{store}}.", "arguments": []any{argument("store", "Store number or name", true)},
	}))
	if status != http.StatusAccepted {
		t.Fatalf("editing the text: %d %v", status, out)
	}
	reads("while the edit waits", map[string]bool{"store": true, "compare_to": false})
	approve := fmt.Sprintf("%s/versions/%v/approve", path, out["pending_version"])
	if status, out := c.rest(http.MethodPost, approve, jsonBody(t, map[string]any{})); !succeeded(status) {
		t.Fatalf("approving the edit: %d %v", status, out)
	}
	reads("after its text named one", map[string]bool{"store": true})
	listed, err := c.session.ListPrompts(c.ctx, nil)
	if err != nil {
		t.Fatalf("prompts/list: %v", err)
	}
	for _, p := range listed.Prompts {
		if p.Name == name && (len(p.Arguments) != 1 || p.Arguments[0].Name != "store" || !p.Arguments[0].Required) {
			t.Errorf("an agent is offered the prompt with arguments %v", p.Arguments)
		}
	}
}
