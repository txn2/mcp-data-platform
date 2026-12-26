//go:build integration

package changesets_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/changesets"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const didNotWork = "It did not work. Nothing has changed."

// refused is the sentence that a request is refused with.
func (s *site) refused(who, method, path, body string, want int) string {
	s.t.Helper()
	var problem struct{ Detail string }
	require.Equal(s.t, want, s.ask(who, method, path, body, &problem), path)
	return problem.Detail
}

// The changes are for people who review insights, on every route alike.
func TestWhoMayAsk_RealDB(t *testing.T) {
	s := open(t)
	s.page("sale", "How we count a sale", "It counts when it is paid.", "1 day", s.insight("i1", "A sale counts when it is paid."))
	for path, method := range map[string]string{"/list": http.MethodGet, "/c-sale": http.MethodGet, "/c-sale/parts": http.MethodGet, "/c-sale/undo": http.MethodPost} {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest(method, base+path, http.NoBody))
		assert.Equal(t, http.StatusUnauthorized, w.Code, path)
		assert.Equal(t, "Only people who review insights can see what they changed.", s.refused("vera", method, path, "", http.StatusForbidden))
	}
	assert.Equal(t, "The address is not complete, or the change was never made.", s.refused("sam", http.MethodGet, "/none/parts", "", http.StatusNotFound))
	assert.Equal(t, "the request must be JSON with reason", s.refused("sam", http.MethodPost, "/c-sale/undo", `{"reason":`, http.StatusBadRequest))
	assert.Equal(t, changesets.InPlace, s.read("sam", "c-sale").Status, "a request that is not understood undoes nothing")
}

// An undo that fails anywhere leaves the page, the insight and the change as
// they were, also when only the reason could not be kept.
func TestUndo_RealDB_AllOrNothing(t *testing.T) {
	s := open(t)
	s.page("sale", "How we count a sale", "It counts when it is paid.", "1 day", s.insight("i1", "A sale counts when it is paid."))
	untouched := func() {
		t.Helper()
		one := s.read("sam", "c-sale")
		assert.Equal(t, changesets.InPlace, one.Status)
		assert.Empty(t, one.Targets[0].State, "the page is not in Trash")
		assert.Equal(t, "applied", one.Insights[0].Status)
		assert.Nil(t, one.Undone)
	}
	s.exec(`ALTER TABLE knowledge_changesets ADD CONSTRAINT no_reason CHECK (rolled_back_reason = '')`)
	assert.Equal(t, didNotWork, s.refused("sam", http.MethodPost, "/c-sale/undo", `{"reason":"Only for one region."}`, http.StatusInternalServerError))
	untouched()
	s.exec(`ALTER TABLE knowledge_changesets DROP CONSTRAINT no_reason`)

	undo := changesets.Config{Store: &changesets.Store{DB: s.db}, Changesets: s.sets}
	sam := changesets.Reader{Email: "sam@example.com", Reaches: func(string) bool { return true }}
	away := errors.New("the store is away")
	undo.Revert = func(context.Context, *knowledge.Changeset, string) (*knowledge.RollbackResult, error) {
		return nil, away
	}
	_, err := undo.Undo(t.Context(), sam, "c-sale", "Why.")
	require.ErrorIs(t, err, away)
	untouched()

	// Somebody saves the page after it was found to be undoable: the person is
	// told who it was, and not that the store refused.
	undo.Revert = func(context.Context, *knowledge.Changeset, string) (*knowledge.RollbackResult, error) {
		s.exec(`UPDATE portal_knowledge_pages SET current_version = 2, updated_by = 'zoe@example.com' WHERE id = 'sale'`)
		return nil, away
	}
	_, err = undo.Undo(t.Context(), sam, "c-sale", "Why.")
	var blocked *changesets.BlockedError
	require.ErrorAs(t, err, &blocked)
	assert.Equal(t, "nothing was undone: zoe@example.com changed it again since", blocked.Error())
	s.exec(`UPDATE portal_knowledge_pages SET updated_by = '' WHERE id = 'sale'`)
	assert.Equal(t, "nothing was undone: it was changed again since", s.refused("sam", http.MethodPost, "/c-sale/undo", "", http.StatusConflict), "nobody is known to have done it")
	s.exec(`UPDATE portal_knowledge_pages SET current_version = 1 WHERE id = 'sale'`)

	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodPost, "/c-sale/undo", "", nil), "and it works again after all of that")
	assert.Equal(t, changesets.Undone, s.read("sam", "c-sale").Status)
}

// What cannot be read is said to be so, and never shown as if there were none.
func TestChanges_RealDB_CannotBeRead(t *testing.T) {
	s := open(t)
	s.page("sale", "How we count a sale", "It counts when it is paid.", "1 day", s.insight("i1", "A sale counts when it is paid."))
	s.exec(`ALTER TABLE catalog_aspect_history RENAME TO elsewhere`)
	for path, method := range map[string]string{"/list": http.MethodGet, "/c-sale": http.MethodGet, "/c-sale/parts": http.MethodGet, "/c-sale/undo": http.MethodPost} {
		assert.Equal(t, didNotWork, s.refused("sam", method, path, "", http.StatusInternalServerError), path)
	}
	_, err := (&changesets.Store{DB: s.db}).Shown(t.Context(), changesets.Reader{All: true}, "")
	require.Error(t, err)
}

// Something that is no longer there keeps the name it can still be given.
func TestOne_RealDB_WhatIsGone(t *testing.T) {
	s := open(t)
	record := func(id, urn, kind, age string, prev, next map[string]any, insights ...string) {
		s.record(knowledge.Changeset{ID: id, TargetURN: urn, ChangeType: kind, PreviousValue: prev, NewValue: next, SourceInsightIDs: insights, AppliedBy: "zoe@example.com"}, age)
	}
	written := map[string]any{"catalog_changes": []string{"6f1c1e52-6a3c-4d7e-9a51-1f6d5c1f0a11"}}
	table := catalog.DatasetRef("trino", "warehouse", "hive", "sales", "refunds")
	record("table", table.String(), "update_description", "9 days", nil, written)
	record("term", "mcp:glossary_term:sale", "update_description", "8 days", nil, written)
	record("prompt", "urn:none", "add_prompt", "7 days", nil, map[string]any{"change_0": asked("add_prompt", "Check a table", "x")})
	page := map[string]any{"title": "How we count", "body": "a", "tags": []string{"sales"}, "version": 1}
	record("page", "kp:old-page", "update_page", "6 days", page, page)
	record("nameless", "kp:old-page", "create_page", "5 days", nil, map[string]any{"version": 1})
	record("rules", "ai:Money", "update_instructions", "4 days", nil, map[string]any{"text": "Count with tax."}, s.insight("i1", "Tax counts."))
	s.exec(`DELETE FROM config_entries WHERE key = 'server.agent_instructions'`)
	s.exec(`UPDATE memory_records SET status = 'archived', metadata = metadata - 'insight_status' WHERE id = 'i1'`)

	for id, want := range map[string]struct {
		target changesets.Target
		how    string
		why    string
	}{
		"table":    {changesets.Target{Kind: "table", Name: "refunds", Reference: table.String(), State: "deleted"}, "Nothing was different", "deleted"},
		"term":     {changesets.Target{Kind: "term", Name: "sale", Reference: "mcp:glossary_term:sale", State: "deleted"}, "Nothing was different", "deleted"},
		"prompt":   {changesets.Target{Kind: "other", Name: "Check a table"}, "Add prompt", "prompt"},
		"page":     {changesets.Target{Kind: "page", Name: "How we count", State: "deleted"}, "Nothing was different", "deleted"},
		"nameless": {changesets.Target{Kind: "page", Name: "old-page", State: "deleted"}, "New page", "deleted"},
		"rules":    {changesets.Target{Kind: "instructions", Name: "Money"}, "Rule about Money", "changed_later"},
	} {
		one := s.read("root", id)
		assert.Equal(t, []changesets.Target{want.target}, one.Targets, id)
		assert.Equal(t, want.how, one.How, id)
		if assert.NotNil(t, one.Block, id) {
			assert.Equal(t, want.why, one.Block.Why, id)
			assert.Nil(t, one.Block.At, "%s: nobody knows when", id)
		}
	}
	assert.Equal(t, []changesets.Insight{{ID: "i1", Gone: true}}, s.read("root", "rules").Insights, "one that was taken back is not read out")

	for sort, want := range map[string]string{
		"at": "table term prompt page nameless rules", "-at": "rules nameless page prompt term table",
		"kind": "rules prompt nameless page table term", "how": "prompt nameless page table term rules",
	} {
		var page changesets.Page
		require.Equal(t, http.StatusOK, s.ask("root", http.MethodGet, "/list?sort="+sort, "", &page))
		ids := []string{}
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		if sort == "kind" || sort == "how" {
			assert.Equal(t, strings.Fields(want)[0], ids[0], sort)
			assert.Equal(t, strings.Fields(want)[5], ids[5], sort)
			continue
		}
		assert.Equal(t, strings.Fields(want), ids, sort)
	}
}

// Descriptions of several columns are one thing in the list, and a text of any
// length is cut where a page still opens.
func TestOne_RealDB_LongAndMany(t *testing.T) {
	s := open(t)
	_, err := s.cat.PutDataset(t.Context(), catalog.DatasetInput{Ref: orders, Type: catalog.DatasetTable, Columns: []catalog.ColumnInput{
		{Name: "amount", DataType: "double"}, {Name: "tax", DataType: "double"},
	}})
	require.NoError(t, err)
	amount, tax := orders, orders
	amount.Kind, amount.Column, tax.Kind, tax.Column = catalog.KindColumn, "amount", catalog.KindColumn, "tax"
	long := strings.Repeat("ä", 20001)
	ids := s.wrote("zoe@example.com", entry{amount, catalog.AspectDescription, `"The price."`}, entry{tax, catalog.AspectDescription, `"` + long + `"`})
	s.record(knowledge.Changeset{
		ID: "columns", TargetURN: orders.String(), ChangeType: "update_description", AppliedBy: "zoe@example.com", NewValue: map[string]any{"catalog_changes": ids},
	}, "1 day")
	one := s.read("sam", "columns")
	assert.Equal(t, "Descriptions of 2 columns changed", one.How)
	require.Len(t, one.Parts, 2)
	assert.False(t, one.Parts[0].Cut)
	assert.True(t, one.Parts[1].Cut)
	assert.Equal(t, strings.Repeat("ä", 20000), one.Parts[1].After, "whole letters")
}
