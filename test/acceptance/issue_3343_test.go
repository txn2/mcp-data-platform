//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Issue #3343: one table: its columns, what is written on it, and its history.
//
// Wire forms: an entry's item is untyped JSON in the aspect's own shape, sent
// as a string (a tag) and as an object (a fact, an owner); an aspect is sent as
// a string.

// TestIssue3343_TwoPeopleAddTagsAndNeitherTakesTheOthersOff.
func TestIssue3343_TwoPeopleAddTagsAndNeitherTakesTheOthersOff(t *testing.T) {
	c, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	ref, _ := issue1921Dataset(t)
	item := func(who *client, status int, aspect, action string, value any) map[string]any {
		return who.does(status, http.MethodPost, catalogAPI+"/item", "", map[string]any{"reference": ref.String(), "aspect": aspect, "action": action, "item": value})
	}
	item(c, http.StatusOK, "tags", "add", "daily")
	both := item(peer, http.StatusOK, "tags", "add", "finance")
	if tags, _ := both["value"].([]any); len(tags) != 2 || under(both, "versions", "tags") == nil {
		t.Fatalf("after two people added a tag: %v", both)
	}
	item(c, http.StatusOK, "custom_properties", "add", map[string]any{"name": "Loaded at", "value": "5 AM"})
	item(peer, http.StatusConflict, "custom_properties", "add", map[string]any{"name": "Loaded at", "value": "6 AM"})
	says(t, item(c, http.StatusBadRequest, "owners", "add", map[string]any{"owner": "nobody-here@example.com", "type": "technical_owner"}), "There is no account with this address.")
}

// TestIssue3343_AColumnIsDescribedAndTheSecondSaverIsTold.
func TestIssue3343_AColumnIsDescribedAndTheSecondSaverIsTold(t *testing.T) {
	c, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	ref, _ := issue1921Dataset(t)
	column := catalog.ColumnRef(ref, "amount").String()
	write := func(who *client, status int, text string) map[string]any {
		return who.does(status, http.MethodPut, catalogAPI+"/aspects", "", map[string]any{
			"reference": column, "aspects": map[string]any{"description": text}, "versions": map[string]any{"description": "0"},
		})
	}
	write(c, http.StatusOK, "The price before tax.")
	if out := write(peer, http.StatusConflict, "The price."); out["changed_by"] != devOwnerEmail {
		t.Errorf("the refusal does not say who saved first: %v", out)
	}
	cols := rows(t, c.got(catalogAPI+"/dataset/columns/list?q=before+tax&ref="+url.QueryEscape(ref.String())), "items")
	if len(cols) != 1 || cols[0]["name"] != "amount" {
		t.Errorf("found by its description: %v", cols)
	}
}

// TestIssue3343_AnyChangeIsPutBackAlone: a change is taken back and a newer one
// stays.
func TestIssue3343_AnyChangeIsPutBackAlone(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	ref, _ := issue1921Dataset(t)
	for _, tag := range []string{"daily", "finance"} {
		c.does(http.StatusOK, http.MethodPost, catalogAPI+"/item", "", map[string]any{"reference": ref.String(), "aspect": "tags", "action": "add", "item": tag})
	}
	changes := rows(t, c.got(catalogAPI+"/history?ref="+url.QueryEscape(ref.String())), "changes")
	c.does(http.StatusOK, http.MethodPost, catalogAPI+"/put-back", "", map[string]any{"reference": ref.String(), "change_id": changes[len(changes)-1]["id"]})
	tags, _ := under(c.got(catalogAPI+"/dataset?ref="+url.QueryEscape(ref.String())), "aspects", "tags").([]any)
	if len(tags) != 1 || tags[0] != "finance" {
		t.Errorf("after taking back the first tag: %v", tags)
	}
}
