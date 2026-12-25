//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Issue #3344: the glossary: its groups and terms.
//
// Wire forms: a definition is written with strings; no parameter admits a
// second form.

// TestIssue3344_TermsStandInGroups: a term is listed with its group, a group
// can be asked for with all that is in it, and a group cannot go into itself.
func TestIssue3344_TermsStandInGroups(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3344")
	outer := c.defined("glossary_node", "Finance "+word, nil)
	inner := c.defined("glossary_node", "Sales "+word, map[string]any{"parent": outer})
	term := c.defined("glossary_term", "Net sale "+word, map[string]any{"parent": inner, "description": "What was paid."})
	list := catalogAPI + "/definitions/list?kind=glossary_term&f.group=" + url.QueryEscape(outer)
	row := named(rows(t, c.got(list), "items"), "reference", term)
	if row == nil || row["parent_name"] != "Sales "+word || row["description"] != "What was paid." {
		t.Fatalf("the term in the outer group: %v", row)
	}
	c.does(http.StatusConflict, http.MethodPut, catalogAPI+"/definition", "", map[string]any{"reference": outer, "parent": inner})
	readsOnly(t, term)
}

// TestIssue3344_ANameInUseIsSaidWhileItIsTyped.
func TestIssue3344_ANameInUseIsSaidWhileItIsTyped(t *testing.T) {
	c, name := connectAs(t, devOwnerAPIKey), "Refund "+nonce("acc3344")
	c.defined("glossary_term", name, nil)
	free := c.got(catalogAPI + "/definitions/name-available?kind=glossary_term&name=" + url.QueryEscape(name))
	if free["available"] != false || asString(free["reason"]) == "" {
		t.Errorf("a name in use: %v", free)
	}
	c.does(http.StatusConflict, http.MethodPost, catalogAPI+"/definitions", "", map[string]any{"kind": "glossary_term", "name": name})
}

// TestIssue3344_DeletingAGroupSaysWhichNamesAreThenTwice before it is done.
func TestIssue3344_DeletingAGroupSaysWhichNamesAreThenTwice(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3344")
	outer := c.defined("glossary_node", "Finance "+word, nil)
	inner := c.defined("glossary_node", "Sales "+word, map[string]any{"parent": outer})
	c.defined("glossary_term", "Return "+word, map[string]any{"parent": outer})
	twin := c.defined("glossary_term", "Return "+word, map[string]any{"parent": inner})
	group := c.got(catalogAPI + "/definition?ref=" + url.QueryEscape(inner))
	if twice, _ := group["twice_after_delete"].([]any); len(twice) != 1 || twice[0] != "Return "+word {
		t.Fatalf("before deleting the group: %v", group["twice_after_delete"])
	}
	c.does(http.StatusOK, http.MethodDelete, catalogAPI+"/definition?take_off=true&ref="+url.QueryEscape(inner), "", nil)
	moved := c.got(catalogAPI + "/definition?ref=" + url.QueryEscape(twin))
	if same := rows(t, moved, "same_name"); moved["parent"] != outer || len(same) != 1 || same[0]["parent"] != outer {
		t.Errorf("after deleting it: %v", moved)
	}
}
