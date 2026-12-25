//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Issue #3346: tags.
//
// Wire forms: a tag is written as a string; no parameter admits a second form.

// TestIssue3346_TwoTagsBecomeOne: tables with either have the one that stays,
// and the merge is taken back.
func TestIssue3346_TwoTagsBecomeOne(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3346")
	from, into := c.defined("tag", "customers "+word, nil), c.defined("tag", "customer "+word, nil)
	ref, _ := issue1921Dataset(t)
	c.does(http.StatusOK, http.MethodPost, catalogAPI+"/definition/uses", "", map[string]any{"reference": from, "add": []any{ref.String()}})
	merged := c.does(http.StatusOK, http.MethodPost, catalogAPI+"/definition/merge", "", map[string]any{"from": from, "into": into})
	if number(t, merged, "changed") != 1 {
		t.Fatalf("merging: %v", merged)
	}
	tags := func() []any {
		out, _ := under(c.got(catalogAPI+"/dataset?ref="+url.QueryEscape(ref.String())), "aspects", "tags").([]any)
		return out
	}
	if now := tags(); len(now) != 1 || now[0] != "customer "+word {
		t.Errorf("the table has %v", now)
	}
	c.does(http.StatusOK, http.MethodPost, catalogAPI+"/put-back", "", map[string]any{"reference": into, "change_id": merged["change_id"], "everything": true})
	if now := tags(); len(now) != 1 || now[0] != "customers "+word {
		t.Errorf("after taking it back the table has %v", now)
	}
	readsOnly(t, into)
}

// TestIssue3346_ATagIsNotRenamedToOneThatATableHas, also when nobody wrote
// down what that one means: the page says so while the name is typed.
func TestIssue3346_ATagIsNotRenamedToOneThatATableHas(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3346")
	tag, name := c.defined("tag", "retuns "+word, nil), "returns "+word
	ref, _ := issue1921Dataset(t)
	c.does(http.StatusOK, http.MethodPut, catalogAPI+"/aspects", "", map[string]any{"reference": ref.String(), "aspects": map[string]any{"tags": []any{name}}})
	free := c.got(catalogAPI + "/definitions/name-available?kind=tag&name=" + url.QueryEscape(name) + "&except=" + url.QueryEscape(tag))
	if free["available"] != false || asString(free["reason"]) == "" {
		t.Errorf("a name that a table has: %v", free)
	}
	c.does(http.StatusConflict, http.MethodPut, catalogAPI+"/definition", "", map[string]any{"reference": tag, "name": name})
	c.does(http.StatusOK, http.MethodPost, catalogAPI+"/definition/merge", "", map[string]any{"from": tag, "into": "mcp:tag:" + name})
}
