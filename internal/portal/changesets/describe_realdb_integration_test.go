//go:build integration

package changesets_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/changesets"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// entry is one part of a catalog entry as somebody writes it.
type entry struct {
	ref    catalog.Ref
	aspect catalog.AspectName
	value  string
}

// wrote puts values into the catalog and answers the ids of the changes.
func (s *site) wrote(by string, entries ...entry) []string {
	s.t.Helper()
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		change, err := s.cat.WriteAspect(s.t.Context(), e.ref, e.aspect, json.RawMessage(e.value), by)
		require.NoError(s.t, err)
		ids = append(ids, change.ID)
	}
	return ids
}

func (s *site) read(who, id string) changesets.Change {
	s.t.Helper()
	var one changesets.Change
	require.Equal(s.t, http.StatusOK, s.ask(who, http.MethodGet, "/"+id, "", &one))
	return one
}

func asked(kind, target, detail string) map[string]any {
	return map[string]any{"change_type": kind, "target": target, "detail": detail}
}

// A change of a table says for each part what came and what went. A reference
// is shown by its name, and one that the reader may not open without it.
func TestOne_RealDB_SaysWhatCameAndWhatWent(t *testing.T) {
	s := open(t)
	s.wrote("ann@example.com", entry{orders, catalog.AspectTags, `["daily","old"]`}, entry{orders, catalog.AspectDescription, `"Orders."`})
	column := orders
	column.Kind, column.Column = catalog.KindColumn, "amount"
	ids := s.wrote("zoe@example.com",
		entry{orders, catalog.AspectTags, `["daily","sales"]`},
		entry{orders, catalog.AspectGlossaryTerms, `["mcp:glossary_term:sale","mcp:glossary_term:secret"]`},
		entry{orders, catalog.AspectOwners, `[{"owner":"lena@example.com"}]`},
		entry{orders, catalog.AspectCustomProperties, `{"source":"shop","load":"nightly"}`},
		entry{orders, catalog.AspectStructuredProperties, `{"tier":["gold","silver"],"rows":[1000000]}`},
		entry{orders, catalog.AspectDocumentationLinks, `[{"url":"https://example.com/a","description":"Handbook"},{"url":"https://example.com/b"}]`},
		entry{orders, catalog.AspectCuratedQueries, `[{"name":"Per day","sql":"SELECT 1"}]`},
		entry{orders, catalog.AspectIncidents, `[{"id":"1","title":"Late","state":"active"}]`},
		entry{orders, catalog.AspectContextDocuments, `[{"id":"1","title":"Load","content":"At night."}]`},
		entry{orders, catalog.AspectDomain, `"mcp:domain:retail"`},
		entry{orders, catalog.AspectDescription, `""`},
		entry{column, catalog.AspectDescription, `"The price."`},
	)
	s.record(knowledge.Changeset{
		ID: "all", TargetURN: orders.String(), ChangeType: "multiple", AppliedBy: "zoe@example.com",
		NewValue: map[string]any{"catalog_changes": ids},
	}, "1 day")

	one := s.read("sam", "all")
	assert.Equal(t, "Description of amount added, 2 tags changed, 2 terms changed, 1 owner changed, 2 facts changed, 2 properties changed, 2 links changed, "+
		"1 query changed, 1 problem changed, 1 note changed, Domain added, Description removed", one.How)
	assert.Equal(t, 12, one.PartsTotal)
	var more struct{ Parts []changesets.Part }
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/all/parts?limit=50", "", &more))
	assert.Equal(t, []changesets.Part{
		{Label: "Tags", Words: true, Added: []string{"sales"}, Removed: []string{"old"}, Kept: []string{"daily"}},
		{Label: "Terms", Words: true, Added: []string{"Name of sale", "Something you cannot open"}},
		{Label: "Owners", Words: true, Added: []string{"lena@example.com"}},
		{Label: "Facts", Words: true, Added: []string{"load: nightly", "source: shop"}},
		{Label: "Properties", Words: true, Added: []string{"rows: 1000000", "tier: gold, silver"}},
		{Label: "Links", Words: true, Added: []string{"Handbook: https://example.com/a", "https://example.com/b"}},
		{Label: "Queries", Words: true, Added: []string{"Per day: SELECT 1"}},
		{Label: "Problems", Words: true, Added: []string{"Late: active"}},
		{Label: "Notes", Words: true, Added: []string{"Load: At night."}},
		{Label: "Domain", After: "Name of retail"},
		{Label: "Description", Before: "Orders."},
		{Label: "Description of the column amount", After: "The price."},
	}, more.Parts)
	assert.Equal(t, more.Parts[:5], one.Parts, "the page begins with the first of them")

	// Descriptions of several columns are one thing in the list, and what was
	// written as it already was is no difference.
	same := s.wrote("zoe@example.com", entry{orders, catalog.AspectTags, `["daily","sales"]`})
	s.record(knowledge.Changeset{
		ID: "same", TargetURN: orders.String(), ChangeType: "add_tag", AppliedBy: "zoe@example.com",
		NewValue: map[string]any{"catalog_changes": same},
	}, "1 hour")
	assert.Equal(t, "Nothing was different", s.read("sam", "same").How)
	assert.Empty(t, s.read("sam", "same").Parts)
}

// A change of several places names each, and the list counts the others.
func TestOne_RealDB_SeveralPlaces(t *testing.T) {
	s := open(t)
	s.page("sale", "How we count a sale", "It counts when it is paid.", "2 days", s.insight("i1", "A sale counts when it is paid."))
	ids := s.wrote("zoe@example.com", entry{orders, catalog.AspectDescription, `"Orders of the shop."`})
	page := func(title, summary string, version int, tags, refs []string) map[string]any {
		return map[string]any{"title": title, "summary": summary, "body": "It counts when it is paid.", "tags": tags, "entity_urns": refs, "version": version}
	}
	s.exec(`INSERT INTO config_entries (key, value_text, updated_by) VALUES ('server.agent_instructions', 'Count with tax.', 'root@example.com')
		ON CONFLICT (key) DO UPDATE SET value_text = EXCLUDED.value_text, updated_by = EXCLUDED.updated_by`)
	s.record(knowledge.Changeset{ID: "several", TargetURN: orders.String(), ChangeType: "multiple", AppliedBy: "zoe@example.com", Targets: []knowledge.ChangesetTarget{
		{TargetURN: orders.String(), ChangeType: "update_description", NewValue: map[string]any{"catalog_changes": ids}},
		{
			TargetURN: "kp:sale", ChangeType: "update_page", PreviousValue: page("Sales", "", 0, []string{"sales"}, nil),
			NewValue: page("How we count a sale", "Paid is sold.", 1, []string{"sales", "money"}, []string{orders.String()}),
		},
		{TargetURN: "ai:Money", ChangeType: "update_instructions", PreviousValue: map[string]any{"text": "Count."}, NewValue: map[string]any{"text": "Count with tax."}},
	}}, "1 day")

	one := s.read("sam", "several")
	assert.Equal(t, "Description added, Title changed, Summary changed, 1 tag changed, 1 reference changed, Rule about Money", one.How)
	assert.Equal(t, "orders", one.Name)
	assert.Equal(t, 2, one.More)
	require.Len(t, one.Targets, 3)
	assert.Equal(t, changesets.Target{Kind: "instructions", Name: "Money"}, one.Targets[2])
	assert.Equal(t, changesets.Part{Label: "orders: description", After: "Orders of the shop."}, one.Parts[0])
	assert.Equal(t, changesets.Part{Label: "How we count a sale: title", Before: "Sales", After: "How we count a sale"}, one.Parts[1])
	assert.Equal(t, changesets.InPlace, one.Status)
	assert.Equal(t, http.StatusNotFound, s.ask("ben", http.MethodGet, "/several", "", nil), "one place out of reach hides all of it")

	// Each place that is written again keeps the whole from being undone.
	s.exec(`UPDATE config_entries SET value_text = 'Count without tax.', updated_by = 'root@example.com', updated_at = now() WHERE key = 'server.agent_instructions'`)
	block := s.read("sam", "several").Block
	require.NotNil(t, block)
	assert.Equal(t, changesets.ChangedLater, block.Why)
	assert.Equal(t, "root@example.com", block.By)
	s.exec(`UPDATE portal_knowledge_pages SET current_version = 7, updated_by = 'ann@example.com' WHERE id = 'sale'`)
	assert.Equal(t, "ann@example.com", s.read("sam", "several").Block.By)
	s.exec(`UPDATE portal_knowledge_pages SET deleted_at = now() WHERE id = 'sale'`)
	one = s.read("sam", "several")
	assert.Equal(t, changesets.Deleted, one.Status)
	assert.Equal(t, "trash", one.Targets[1].State)
	var problem struct{ Detail string }
	assert.Equal(t, http.StatusConflict, s.ask("sam", http.MethodPost, "/several/undo", "", &problem))
	assert.Equal(t, "nothing was undone: what it changed was deleted since", problem.Detail)
}

// A change of a tag, a term or something from the older catalog.
func TestOne_RealDB_OtherThingsThanTables(t *testing.T) {
	s := open(t)
	tag, err := s.cat.PutDefinition(t.Context(), catalog.DefinitionInput{Kind: catalog.KindTag, Name: "old"})
	require.NoError(t, err)
	term, err := s.cat.PutDefinition(t.Context(), catalog.DefinitionInput{Kind: catalog.KindGlossaryTerm, Name: "Sale"})
	require.NoError(t, err)
	termRef, err := catalog.ParseRef(term.Reference)
	require.NoError(t, err)
	s.wrote("ann@example.com", entry{orders, catalog.AspectTags, `["old"]`})
	s.record(knowledge.Changeset{
		ID: "tag", TargetURN: tag.Reference, ChangeType: "delete_tag", AppliedBy: "zoe@example.com",
		NewValue: map[string]any{"catalog_changes": s.wrote("zoe@example.com", entry{orders, catalog.AspectTags, `[]`}), "change_0": asked("delete_tag", "", "")},
	}, "4 days")
	s.record(knowledge.Changeset{
		ID: "term", TargetURN: term.Reference, ChangeType: "update_description", AppliedBy: "zoe@example.com",
		NewValue: map[string]any{"catalog_changes": s.wrote("zoe@example.com", entry{termRef, catalog.AspectDescription, `"What was paid."`})},
	}, "3 days")
	s.record(knowledge.Changeset{
		ID: "older", TargetURN: orders.String(), ChangeType: "multiple", AppliedBy: "zoe@example.com",
		PreviousValue: map[string]any{"description": "Orders."},
		NewValue:      map[string]any{"change_0": asked("update_description", "", "Orders of the shop."), "change_1": asked("add_tag", "column:amount", "money")},
	}, "2 days")
	s.record(knowledge.Changeset{
		ID: "foreign", TargetURN: "urn:li:dataset:x", ChangeType: "add_tag", AppliedBy: "zoe@example.com",
		NewValue: map[string]any{"change_0": asked("add_tag", "", "money")},
	}, "1 day")

	one := s.read("sam", "tag")
	assert.Equal(t, "Taken off 1 table", one.How)
	assert.Equal(t, "tag", one.Kind)
	assert.Equal(t, []changesets.Part{{Label: "Tables with this tag", Words: true, Removed: []string{"orders"}}}, one.Parts)
	assert.Equal(t, http.StatusNotFound, s.ask("ben", http.MethodGet, "/tag", "", nil), "it was on a table that ben does not reach")

	one = s.read("sam", "term")
	assert.Equal(t, "Meaning added", one.How)
	assert.Equal(t, "term", one.Kind)
	assert.Equal(t, "Sale", one.Name)

	one = s.read("sam", "older")
	assert.Equal(t, "Update description, Add tag", one.How)
	assert.Equal(t, []changesets.Part{
		{Label: "Update description", Before: "Orders.", After: "Orders of the shop."}, {Label: "Add tag, column amount", After: "money"},
	}, one.Parts)
	assert.Equal(t, "old_catalog", one.Block.Why)
	var problem struct{ Detail string }
	assert.Equal(t, http.StatusConflict, s.ask("sam", http.MethodPost, "/older/undo", "", &problem))
	assert.Equal(t, "nothing was undone: it was written into the catalog that was used before this one", problem.Detail)

	one = s.read("sam", "foreign")
	assert.Equal(t, changesets.Target{Kind: "other", Name: "urn:li:dataset:x"}, one.Targets[0], "an address of the older catalog leads nowhere")

	// In the order of where each stands, and of their names.
	s.exec(`UPDATE catalog_entities SET removed_at = now() WHERE reference = $1`, orders.String())
	var page changesets.Page
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/list?sort=-status", "", &page))
	assert.Equal(t, changesets.Deleted, page.Items[0].Status)
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/list?sort=name", "", &page))
	names := []string{}
	for _, it := range page.Items {
		names = append(names, it.Name)
	}
	assert.Equal(t, []string{"old", "orders", "Sale", "urn:li:dataset:x"}, names)
	require.NoError(t, func() error {
		got, err := (&changesets.Store{DB: s.db}).WrittenBy(t.Context(), changesets.Reader{Reaches: func(string) bool { return false }}, "term")
		assert.Nil(t, got, "nothing is said about what somebody may not open")
		return err
	}())
}
