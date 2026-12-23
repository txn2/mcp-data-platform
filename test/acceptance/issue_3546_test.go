//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3546: changing only a tag, or only an argument's description
// or required mark, is saved and kept after a reload. Save turning on and the
// question before leaving are the vitest cases of
// ui/src/pages/prompts/promptEditing.test.tsx; this criterion sends the two
// changes alone to the routes the editors call and reads them back.
//
// Wire forms: POST and PUT /api/v1/portal/prompts take JSON objects whose tags
// is an array of strings and whose arguments is an array of {name,
// description, required}; GET /api/v1/admin/prompts/{id} takes no parameters.

func TestIssue3546_ATagOrAnArgumentChangedAloneIsKept(t *testing.T) {
	c := connect(t)
	content := "Report on {{store}} for the week."
	arg := func(description string, required bool) []any {
		return []any{map[string]any{"name": "store", "description": description, "required": required}}
	}
	status, made := c.rest(http.MethodPost, "/api/v1/portal/prompts", jsonBody(t, map[string]any{
		"name": "acc-3546-" + unique1579(), "description": "Acceptance #3546", "content": content,
		"arguments": arg("Store number", false), "tags": []string{"weekly"},
	}))
	id := asString(made["id"])
	if !succeeded(status) || id == "" {
		t.Fatalf("creating the prompt: %d %v", status, made)
	}
	path := "/api/v1/portal/prompts/" + id
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, path, http.NoBody) })
	stored := func() string {
		t.Helper()
		status, out := c.rest(http.MethodGet, "/api/v1/admin/prompts/"+id, http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("reading the prompt back: %d %v", status, out)
		}
		return asJSON(out)
	}
	for _, step := range []struct {
		what string
		body map[string]any
		want []string
	}{
		{"only a tag", map[string]any{"tags": []string{"weekly", "stores"}}, []string{`"stores"`, `"Store number"`}},
		{"only an argument's description", map[string]any{"arguments": arg("Store number or name", false)}, []string{`"Store number or name"`, `"stores"`}},
		{"only an argument's required mark", map[string]any{"arguments": arg("Store number or name", true)}, []string{`"required":true`}},
	} {
		if status, out := c.rest(http.MethodPut, path, jsonBody(t, step.body)); status != http.StatusOK {
			t.Fatalf("saving %s: %d %v", step.what, status, out)
		}
		got := stored()
		for _, want := range append(step.want, "Report on {{store}}") {
			if !strings.Contains(got, want) {
				t.Errorf("after saving %s the prompt has no %s: %s", step.what, want, got)
			}
		}
	}
}
