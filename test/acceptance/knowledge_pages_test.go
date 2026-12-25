//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// What the criteria of the Knowledge and Catalog pages share (#3333 to #3348).

const (
	pagesAPI    = "/api/v1/portal/knowledge-pages"
	catalogAPI  = "/api/v1/portal/catalog"
	insightsAPI = "/api/v1/portal/knowledge/insights"
	changesAPI  = "/api/v1/portal/knowledge/changes"
	memoryAPI   = "/api/v1/portal/memory/records"
)

// nonce is a word no other run uses.
func nonce(label string) string { return fmt.Sprintf("%s%d", label, time.Now().UnixNano()) }

// does sends a change that must be answered with status.
func (c *client) does(status int, method, path, version string, body any) map[string]any {
	c.t.Helper()
	got, out := c.based(method, path, version, body)
	if got != status {
		c.t.Fatalf("%s %s: %d %v, want %d", method, path, got, out, status)
	}
	return out
}

// says fails unless the answer's sentence has these words.
func says(t *testing.T, out map[string]any, words string) {
	t.Helper()
	if detail, _ := out["detail"].(string); !strings.Contains(detail, words) {
		t.Errorf("the answer says %q, want %q", detail, words)
	}
}

// under is a value inside an answer, "" and nothing when a step is missing.
func under(out map[string]any, keys ...string) any {
	var now any = out
	for _, k := range keys {
		m, _ := now.(map[string]any)
		now = m[k]
	}
	return now
}

// named is the row of a list with this value under key.
func named(list []map[string]any, key string, value any) map[string]any {
	for _, r := range list {
		if r[key] == value {
			return r
		}
	}
	return nil
}

// undoes takes a change back with the ticket its answer carries.
func (c *client) undoes(out map[string]any) {
	c.t.Helper()
	id, _ := under(out, "undo", "id").(string)
	if id == "" {
		c.t.Fatalf("the answer cannot be undone: %v", out)
	}
	c.does(http.StatusOK, http.MethodPost, "/api/v1/portal/undo/"+id, "", nil)
}

// page writes a knowledge page and deletes it at the end.
func (c *client) page(title, body string, tags ...string) (id string) {
	c.t.Helper()
	out := c.does(http.StatusCreated, http.MethodPost, pagesAPI, "", map[string]any{"title": title, "body": body, "summary": "Written by the acceptance run.", "tags": tags, "force_new": true})
	id, _ = out["id"].(string)
	c.t.Cleanup(func() { c.rest(http.MethodDelete, pagesAPI+"/"+id, http.NoBody) })
	return id
}

// defined makes a definition through the portal and deletes it at the end.
func (c *client) defined(kind, name string, more map[string]any) string {
	c.t.Helper()
	body := map[string]any{"kind": kind, "name": name}
	for k, v := range more {
		body[k] = v
	}
	out := c.does(http.StatusCreated, http.MethodPost, catalogAPI+"/definitions", "", body)
	ref, _ := out["reference"].(string)
	c.t.Cleanup(func() {
		c.rest(http.MethodDelete, catalogAPI+"/definition?take_off=true&ref="+url.QueryEscape(ref), http.NoBody)
	})
	return ref
}

// definition reads one as its page does.
func (c *client) definition(ref string) map[string]any {
	c.t.Helper()
	return c.got(catalogAPI + "/definition?ref=" + url.QueryEscape(ref))
}

// tableNamed is the row of a table in the list of tables.
func (c *client) tableNamed(ref catalog.Ref, filters string) map[string]any {
	c.t.Helper()
	out := c.got(catalogAPI + "/tables/list?q=" + url.QueryEscape(ref.Path[len(ref.Path)-1]) + filters)
	return named(rows(c.t, out, "items"), "reference", ref.String())
}

// onUse puts a definition on a table and says it is counted there and taken
// off again, as every page of a term, tag, domain and data product does.
func onUse(t *testing.T, c *client, definition string) {
	t.Helper()
	ref, _ := issue1921Dataset(t)
	c.does(http.StatusOK, http.MethodPost, catalogAPI+"/definition/uses", "", map[string]any{"reference": definition, "add": []any{ref.String()}})
	uses := c.got(catalogAPI + "/definition/uses/list?ref=" + url.QueryEscape(definition))
	if named(rows(t, uses, "items"), "reference", ref.String()) == nil {
		t.Errorf("the table is not listed as using %s: %v", definition, uses)
	}
	c.does(http.StatusOK, http.MethodPost, catalogAPI+"/definition/uses", "", map[string]any{"reference": definition, "remove": []any{ref.String()}})
	if left := number(t, c.got(catalogAPI+"/definition/uses/list?ref="+url.QueryEscape(definition)), "total"); left != 0 {
		t.Errorf("%v still use %s after it was taken off", left, definition)
	}
}

// deletedAndBack deletes a definition with take_off and undoes it.
func deletedAndBack(t *testing.T, c *client, definition string) {
	t.Helper()
	at := catalogAPI + "/definition?ref=" + url.QueryEscape(definition)
	gone := c.does(http.StatusOK, http.MethodDelete, at+"&take_off=true", "", nil)
	if status, out := c.rest(http.MethodGet, at, http.NoBody); status != http.StatusNotFound {
		t.Errorf("a deleted definition reads %d %v", status, out)
	}
	c.undoes(gone)
	c.got(at)
}

// readsOnly fails unless a person without the grant to write knowledge is
// refused each change and offered none.
func readsOnly(t *testing.T, definition string) {
	t.Helper()
	analyst := connectAs(t, devAnalystKey)
	if view := analyst.definition(definition); view["writable"] != false {
		t.Errorf("a person who only reads is offered changes: %v", view["writable"])
	}
	analyst.does(http.StatusForbidden, http.MethodPut, catalogAPI+"/definition", "", map[string]any{"reference": definition, "description": "x"})
}
