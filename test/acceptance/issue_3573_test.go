//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Acceptance for #3573: one apply_knowledge call writes several places. A list
// of catalog entities and knowledge pages is checked in full, shown once for
// confirmation, written in one transaction, recorded as one changeset and
// rolled back as one.
//
// Wire forms: apply_knowledge takes action and confirmation as strings, confirm
// as a boolean, insight_ids as an array of strings, and targets as an array of
// objects, each with entity_urn, a string, and changes, an array of objects
// whose fields are strings and whose edits are an array and base_version a
// number, or with page, an object whose body is a string or whose edits are an
// array, base_version a number and tags and references arrays of strings. A
// change is sent with detail and with edits; a page with slug and body and with
// id and edits. The schema admits no other form. The portal's routes take their
// parameters in the path and query.

// places3573 is a dataset, a glossary term, a page to change and the slug of a
// page to create, each holding a word of its own.
type places3573 struct {
	c             *client
	ref           catalog.Ref
	term          string
	page, slug    string
	fresh, marker string
	insight       string
}

func newPlaces3573(t *testing.T, c *client) *places3573 {
	t.Helper()
	store, _ := issue1917Store(t)
	p := &places3573{c: c, ref: issue1920Dataset(t), marker: "acc3573" + unique1579()}
	term, err := store.PutDefinition(context.Background(), catalog.DefinitionInput{Kind: catalog.KindGlossaryTerm, Name: p.marker + " net amount"})
	if err != nil {
		t.Fatalf("PutDefinition: %v", err)
	}
	p.term = term.Reference
	p.slug, p.fresh = p.marker+"-refunds", p.marker+"-returns"
	made := c.call("apply_knowledge", apply2917(map[string]any{
		"slug": p.slug, "title": "Refunds " + p.marker, "summary": "How refunds are counted.",
		"body": "# Refunds\n\nA refund is counted on the day it is asked for.\n", "force_new": true,
	}))
	if p.page = asString(made["page_id"]); p.page == "" {
		t.Fatalf("the page to change was not made: %v", made)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+p.page, http.NoBody) })
	p.insight = captured3224(t, c, p.marker)
	return p
}

// targets is the list: a column, a term, an edit to a page and a new page that
// cites it, each carrying the marker.
func (p *places3573) targets() []map[string]any {
	return []map[string]any{
		{"entity_urn": p.ref.String(), "changes": []map[string]any{issue1920Change("update_description", "column:amount", "Net of refunds, column "+p.marker+".")}},
		{"entity_urn": p.term, "changes": []map[string]any{issue1920Change("update_description", "", "Net of refunds, term "+p.marker+".")}},
		{"page": map[string]any{
			"slug": p.fresh, "title": "Returns " + p.marker, "summary": "What a return is, page " + p.marker + ".", "force_new": true,
			"body": "A return is goods sent back, page " + p.marker + ".", "references": []string{"mcp:knowledge_page:" + p.slug},
		}},
		{"page": map[string]any{
			"id": p.page, "base_version": 1, "summary": "How refunds are counted, says " + p.marker + ".", "references": []string{"mcp:knowledge_page:" + p.fresh},
			"edits": []map[string]any{{"find": "the day it is asked for", "replace": "the day it is paid, says " + p.marker}},
		}},
	}
}

func (p *places3573) names() []string {
	return []string{p.ref.String(), p.term, "kp:" + p.fresh, "kp:" + p.slug}
}

// send3573 sends a list: asks for it, then confirms what was shown.
func send3573(t *testing.T, c *client, targets []map[string]any, insights ...string) map[string]any {
	t.Helper()
	args := map[string]any{"action": "apply", "targets": targets}
	if len(insights) > 0 {
		args["insight_ids"] = insights
	}
	shown := c.call("apply_knowledge", args)
	if shown["confirmation_required"] != true || asString(shown["confirmation"]) == "" {
		t.Fatalf("the list was not shown for confirmation: %v", shown)
	}
	if got := listOf(shown, "targets"); len(got) != len(targets) {
		t.Fatalf("the confirmation shows %d of %d targets: %v", len(got), len(targets), shown)
	}
	args["confirm"], args["confirmation"] = true, shown["confirmation"]
	return c.call("apply_knowledge", args)
}

// refused3573 sends a list that must be refused and returns why.
func refused3573(t *testing.T, c *client, targets []map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw("apply_knowledge", map[string]any{"action": "apply", "confirm": true, "targets": targets})
	if err != nil || !res.IsError {
		t.Fatalf("the list was not refused: %v %s", err, text)
	}
	return text
}

// written reports which of the places hold the marker's new text.
func (p *places3573) written(t *testing.T) []string {
	t.Helper()
	out := []string{}
	if d, _ := issue1920Aspects(t, p.c, p.ref, "amount")["description"].(string); strings.Contains(d, p.marker) {
		out = append(out, "column")
	}
	if strings.Contains(asString(issue1917Fetch(t, p.c, p.term)["description"]), p.marker) {
		out = append(out, "term")
	}
	if strings.Contains(asJSON(fetch2917(t, p.c, "mcp:knowledge_page:"+p.page)), "says "+p.marker) {
		out = append(out, "page")
	}
	if p.c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:" + p.fresh, "purpose": "Whether the new page exists."})["found"] == true {
		out = append(out, "new page")
	}
	return out
}

func rollback3573(c *client, id string) (bool, string) {
	c.t.Helper()
	res, text, err := c.callRaw("apply_knowledge", map[string]any{"action": "rollback", "changeset_id": id, "confirm": true})
	if err != nil {
		c.t.Fatalf("rollback: %v", err)
	}
	return !res.IsError, text
}

var all3573 = []string{"column", "term", "page", "new page"}

// TestIssue3573_OneCallWritesFourPlacesAndOneRollbackRestoresThem: a column, a
// term and two pages, each page citing the other, land in one changeset; the
// insight is applied and names it; every place lists it; and one
// rollback restores all four.
func TestIssue3573_OneCallWritesFourPlacesAndOneRollbackRestoresThem(t *testing.T) {
	c := connect(t)
	p := newPlaces3573(t, c)
	out := send3573(t, c, p.targets(), p.insight)
	id := asString(out["changeset_id"])
	if id == "" || out["insights_marked_applied"] != float64(1) || len(listOf(out, "targets")) != 4 {
		t.Fatalf("the list was not applied as one changeset: %v", out)
	}
	if got := p.written(t); !slices.Equal(got, all3573) {
		t.Fatalf("the call wrote %v, want all four", got)
	}
	if got := status3224(named3224(c, p.insight), p.insight); got != "applied" {
		t.Errorf("the insight is %q, want applied", got)
	}
	_, refs := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+p.page+"/refs", http.NoBody)
	if fresh := asString(fetch2917(t, c, "mcp:knowledge_page:"+p.fresh)["id"]); fresh != "" && !strings.Contains(asJSON(refs), strings.TrimPrefix(fresh, "mcp:knowledge_page:")) {
		t.Errorf("the page does not cite the page the same call created: %v", refs)
	}
	for _, name := range p.names() {
		listed := c.call("apply_knowledge", map[string]any{"action": "list_changesets", "entity_urn": name})
		if !slices.ContainsFunc(listOf(listed, "changesets"), func(cs map[string]any) bool {
			return cs["changeset_id"] == id && len(listOf(cs, "targets")) == 4
		}) {
			t.Errorf("list_changesets for %s does not return the changeset with its four places: %v", name, listed)
		}
	}
	if ok, text := rollback3573(c, id); !ok {
		t.Fatalf("the rollback was refused: %s", text)
	}
	if got := p.written(t); len(got) != 0 {
		t.Fatalf("after the rollback %v still hold the new text", got)
	}
	if got := status3224(named3224(c, p.insight), p.insight); got != "" {
		t.Errorf("the insight is %q after the rollback, want pending", got)
	}
}

// TestIssue3573_SearchReturnsTheNewTextOfEveryTarget: search finds a column by
// its new description and shows it, and the term and both pages by theirs. The
// catalog's index is built only where there is an embedding model, so this runs
// in the embeddings environment.
func TestIssue3573_SearchReturnsTheNewTextOfEveryTarget(t *testing.T) {
	c := connectFor(t, 2*indexTimeout)
	p := newPlaces3573(t, c)
	id := asString(send3573(t, c, p.targets())["changeset_id"])
	t.Cleanup(func() { rollback3573(c, id) })
	for source, phrases := range map[string][]string{
		"catalog": {"column " + p.marker}, "governance": {"term " + p.marker}, "knowledge_pages": {"says " + p.marker, "page " + p.marker},
	} {
		deadline := time.Now().Add(indexTimeout)
		for {
			got := asJSON(c.call("search", map[string]any{"intent": "refunds " + p.marker, "sources": []string{source}, "purpose": "Acceptance #3573: the text just written."}))
			missing := slices.DeleteFunc(slices.Clone(phrases), func(want string) bool { return strings.Contains(got, want) })
			if len(missing) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("search of %s did not return %q within %s: %s", source, missing, indexTimeout, got)
				break
			}
			time.Sleep(3 * time.Second)
		}
	}
}

// TestIssue3573_AnyRefusedTargetWritesNothingAndEachIsNamed: an out-of-date
// version on the last target, two targets at fault, a place named twice, a
// prompt, a term that does not exist and agent instructions each refuse the
// whole list.
func TestIssue3573_AnyRefusedTargetWritesNothingAndEachIsNamed(t *testing.T) {
	c := connect(t)
	p := newPlaces3573(t, c)
	c.call("apply_knowledge", apply2917(map[string]any{"id": p.page, "summary": "How refunds are counted, again."}))
	refusals := map[string]struct {
		targets []map[string]any
		want    []string
	}{
		"a stale version": {p.targets(), []string{"targets[3]", p.page, "current version 2"}},
		"two at fault": {
			append(p.targets(), map[string]any{"entity_urn": "mcp:glossary_term:none-" + p.marker, "changes": []map[string]any{issue1920Change("update_description", "", "x")}}),
			[]string{"targets[3]", "targets[4]", "none-" + p.marker, p.page},
		},
		"a place twice":        {append(p.targets()[:2], p.targets()[0]), []string{"targets[2]", p.ref.String()}},
		"a prompt":             {append(p.targets()[:2], map[string]any{"entity_urn": p.ref.Dataset().String(), "changes": []map[string]any{issue1920Change("add_prompt", "x", "y")}}), []string{"targets[2]", "add_prompt"}},
		"a term not held":      {[]map[string]any{{"entity_urn": p.ref.String(), "changes": []map[string]any{issue1920Change("add_glossary_term", "", "New "+p.marker)}}}, []string{"targets[0]", "New " + p.marker}},
		"a target of no place": {append(p.targets()[:1], map[string]any{}), []string{"targets[1]", "entity_urn", "page"}},
	}
	for name, r := range refusals {
		text := refused3573(t, c, r.targets)
		for _, want := range r.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the refusal does not name %q: %s", name, want, text)
			}
		}
	}
	res, text, err := c.callRaw("apply_knowledge", map[string]any{
		"action": "apply", "confirm": true, "sink": "agent_instructions", "targets": p.targets()[:2],
		"instructions": map[string]any{"section": "Refunds", "body": "Count refunds."},
	})
	if err != nil || !res.IsError {
		t.Errorf("agent instructions in a list were not refused: %v %s", err, text)
	}
	if got := p.written(t); len(got) != 0 {
		t.Fatalf("a refused list wrote %v", got)
	}
}

// TestIssue3573_AConfirmationHoldsForTheListShown: confirming without having
// been shown the list, or sending another list with its confirmation, shows the
// list and writes nothing.
func TestIssue3573_AConfirmationHoldsForTheListShown(t *testing.T) {
	c := connect(t)
	p := newPlaces3573(t, c)
	shown := c.call("apply_knowledge", map[string]any{"action": "apply", "confirm": true, "targets": p.targets()})
	if shown["confirmation_required"] != true {
		t.Fatalf("a list nobody was shown was written: %v", shown)
	}
	for _, want := range []string{"column " + p.marker, "term " + p.marker, "says " + p.marker, "page " + p.marker} {
		if !strings.Contains(asJSON(shown), want) {
			t.Errorf("the confirmation does not show %q", want)
		}
	}
	other := p.targets()
	other[1]["changes"] = []map[string]any{issue1920Change("update_description", "", "Something else, term "+p.marker+".")}
	again := c.call("apply_knowledge", map[string]any{"action": "apply", "confirm": true, "confirmation": shown["confirmation"], "targets": other})
	if again["confirmation_required"] != true {
		t.Fatalf("one list's confirmation wrote another: %v", again)
	}
	if got := p.written(t); len(got) != 0 {
		t.Fatalf("an unconfirmed list wrote %v", got)
	}
}

// TestIssue3573_ARollbackAfterAnEditIsRefusedWhole: after an edit to one of the
// four, the rollback names it and changes nothing.
func TestIssue3573_ARollbackAfterAnEditIsRefusedWhole(t *testing.T) {
	c := connect(t)
	p := newPlaces3573(t, c)
	id := asString(send3573(t, c, p.targets())["changeset_id"])
	c.call("apply_knowledge", apply2917(map[string]any{"id": p.page, "summary": "Edited since."}))
	ok, text := rollback3573(c, id)
	if ok || !strings.Contains(text, p.slug) || strings.Contains(text, p.fresh) || strings.Contains(text, p.term) {
		t.Fatalf("the rollback did not name the one page edited since: %v %s", ok, text)
	}
	if got := p.written(t); !slices.Equal(got, all3573) {
		t.Fatalf("a refused rollback changed the places: %v hold the new text", got)
	}
	status, out := c.rest(http.MethodPost, "/api/v1/portal/knowledge/changesets/"+id+"/rollback", http.NoBody)
	if status != http.StatusConflict || !strings.Contains(asJSON(out), p.slug) {
		t.Errorf("the portal's rollback: %d %v, want 409 naming the page", status, out)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+p.fresh, http.NoBody) })
}

// TestIssue3573_ACallerWhoMayNotWriteOnePlaceWritesNone: a persona that writes
// pages and reaches no catalog connection is refused the whole list in the
// words of the single call, and is shown the changeset without the places it
// does not reach.
func TestIssue3573_ACallerWhoMayNotWriteOnePlaceWritesNone(t *testing.T) {
	c := connect(t)
	p := newPlaces3573(t, c)
	persona := newPersona2290(t, c, "3573", map[string]any{"allow_connections": []any{"none-3573"}})
	writer := newPerson2906(t, c, persona, "3573").mcp
	res, single, err := writer.callRaw("apply_knowledge", map[string]any{
		"action": "apply", "confirm": true, "entity_urn": p.ref.String(), "changes": p.targets()[0]["changes"],
	})
	if err != nil || !res.IsError {
		t.Fatalf("the persona writes the catalog on its own: %v %s", err, single)
	}
	text := refused3573(t, writer, p.targets())
	if why := refusal3263(single); !strings.Contains(refusal3263(text), why) || !strings.Contains(text, "targets[0]") {
		t.Errorf("the list says %q of the dataset, want the single call's %q", text, why)
	}
	if got := p.written(t); len(got) != 0 {
		t.Fatalf("the refused list wrote %v", got)
	}

	id := asString(send3573(t, c, p.targets())["changeset_id"])
	listed := asJSON(writer.call("apply_knowledge", map[string]any{"action": "list_changesets", "entity_urn": "kp:" + p.slug}))
	if !strings.Contains(listed, id) || strings.Contains(listed, p.ref.String()) {
		t.Errorf("the changeset names a dataset the persona does not reach: %s", listed)
	}
	if ok, text := rollback3573(writer, id); ok || strings.Contains(text, p.ref.String()) {
		t.Errorf("a rollback past the persona's reach: %v %s", ok, text)
	}
	if ok, text := rollback3573(c, id); !ok {
		t.Errorf("the administrator's rollback: %s", text)
	}
}

// TestIssue3573_MoreThanTheLimitIsRefusedWithTheLimit: 21 targets are refused
// naming 20, and 20 are taken.
func TestIssue3573_MoreThanTheLimitIsRefusedWithTheLimit(t *testing.T) {
	c := connect(t)
	marker := "acc3573many" + unique1579()
	pages := make([]map[string]any, 21)
	for i := range pages {
		pages[i] = map[string]any{"page": map[string]any{
			"slug": fmt.Sprintf("%s-%d", marker, i), "title": fmt.Sprintf("Many %s %d", marker, i), "body": "One of many.", "force_new": true,
		}}
	}
	if text := refused3573(t, c, pages); !strings.Contains(text, "20") || !strings.Contains(text, "21") {
		t.Errorf("the refusal does not name the limit: %s", text)
	}
	out := send3573(t, c, pages[:20])
	if ok, text := rollback3573(c, asString(out["changeset_id"])); !ok {
		t.Errorf("rolling back twenty pages: %s", text)
	}
}

// TestIssue3573_ThePortalShowsAndRollsBackOneEntry: the route Knowledge review
// reads answers one changeset with each place's change, a changeset of one
// place answers an empty list and never null, and its rollback restores all.
// The entry and its drawer are the vitest cases of
// ui/src/pages/knowledge/capture/ChangesetTargets.test.tsx.
func TestIssue3573_ThePortalShowsAndRollsBackOneEntry(t *testing.T) {
	c := connect(t)
	p := newPlaces3573(t, c)
	id := asString(send3573(t, c, p.targets(), p.insight)["changeset_id"])
	const route = "/api/v1/portal/knowledge/changesets"
	for _, name := range p.names() {
		status, list := c.rest(http.MethodGet, route+"?per_page=100&entity_urn="+url.QueryEscape(name), http.NoBody)
		held := 0
		for _, cs := range listOf(list, "data") {
			if cs["id"] == id {
				held++
				if got := listOf(cs, "targets"); len(got) != 4 {
					t.Errorf("the entry carries %d places, want 4: %v", len(got), cs)
				}
			} else if _, isList := cs["targets"].([]any); !isList {
				t.Errorf("a changeset of one place answers targets %v, want []", cs["targets"])
			}
		}
		if status != http.StatusOK || held != 1 {
			t.Errorf("the list for %s: %d, held %d times", name, status, held)
		}
	}
	_, one := c.rest(http.MethodGet, route+"/"+id, http.NoBody)
	for _, want := range append(p.names(), "column "+p.marker, "term "+p.marker, "says "+p.marker, "page "+p.marker) {
		if !strings.Contains(asJSON(listOf(one, "targets")), want) {
			t.Errorf("the changeset does not show %q", want)
		}
	}
	if status, out := c.rest(http.MethodPost, route+"/"+id+"/rollback", http.NoBody); status != http.StatusOK {
		t.Fatalf("rolling back from the portal: %d %v", status, out)
	}
	if got := p.written(t); len(got) != 0 {
		t.Fatalf("after the portal's rollback %v still hold the new text", got)
	}
}
