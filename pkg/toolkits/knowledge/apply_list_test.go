package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/catalogfake"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// listWorld is a toolkit over in-memory stores: a dataset, a page and an
// insight. Its transactions undo nothing; that a list is written whole or not
// at all is TestApplyList_RealDB.
type listWorld struct {
	tk    *Toolkit
	store *fullSpyStore
	sets  *spyChangesetStore
	cat   *catalogfake.Store
	pages *fakePageWriter
}

func newListWorld(t *testing.T) *listWorld {
	t.Helper()
	w := &listWorld{
		store: &fullSpyStore{Insights: []Insight{{ID: "i1", SinkClass: memory.SinkBusinessKnowledge, EntityURNs: []string{testEntityURN}}}},
		sets:  &spyChangesetStore{}, cat: newFakeCatalog(), pages: newFakePageWriter(),
	}
	w.cat.AddDataset("acme", "test.table", "amount")
	w.pages.pages["refunds"] = &knowledgepage.Page{
		ID: "kp-refunds", Slug: "refunds", Title: "Refunds", Body: "Counted when asked for.", Tags: []string{"money"}, CurrentVersion: 3,
	}
	w.tk = newApplyToolkit(t, w.store, w.sets, w.cat)
	w.tk.SetPageWriter(w.pages)
	w.tk.SetTransactions(func(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) })
	return w
}

// apply sends the input as the tool reads it, from JSON.
func (w *listWorld) apply(t *testing.T, raw string) (out map[string]any, refused string) {
	t.Helper()
	var in applyKnowledgeInput
	require.NoError(t, json.Unmarshal([]byte(raw), &in))
	res, _, err := w.tk.handleApplyKnowledge(ctxWithUser("u@example.com", "s", "admin"), nil, in)
	require.NoError(t, err)
	if res.IsError {
		text, _ := parseJSONResult(t, res)["error"].(string)
		return nil, text
	}
	return parseJSONResult(t, res), ""
}

const (
	columnTarget  = `{"entity_urn":"` + testEntityURN + `","changes":[{"change_type":"update_description","target":"column:amount","detail":"Net of refunds"}]}`
	refundsTarget = `{"page":{"id":"refunds","base_version":3,"references":["mcp:knowledge_page:returns"],"edits":[{"find":"asked for","replace":"paid"}]}}`
	returnsTarget = `{"page":{"slug":"returns","title":"Returns","body":"Goods sent back.","references":["mcp:knowledge_page:refunds"]}}`
)

func listOf(targets ...string) string {
	return `{"action":"apply","insight_ids":["i1","i1"],"targets":[` + strings.Join(targets, ",") + `]}`
}

func TestApplyList_WritesEveryTargetAsOneChangeset(t *testing.T) {
	w := newListWorld(t)
	w.tk.SetPortalBaseURL("https://portal.example.com")
	w.pages.missingTargets = map[string]bool{}
	out, refused := w.apply(t, listOf(columnTarget, refundsTarget, returnsTarget))
	require.Empty(t, refused)

	assert.Equal(t, "Net of refunds", w.cat.Aspects(catalog.ColumnRef(testDataset, "amount")).Description)
	assert.Equal(t, "Counted when paid.", w.pages.pages["refunds"].Body)
	require.Contains(t, w.pages.pages, "returns")
	cites := func(page, target string) bool {
		return slices.ContainsFunc(w.pages.refs[page], func(r knowledgepage.EntityRef) bool { return r.RefPageID == target })
	}
	assert.True(t, cites("kp-refunds", w.pages.pages["returns"].ID), "a page cites one the same call created, by its id")
	assert.True(t, cites(w.pages.pages["returns"].ID, "kp-refunds"))

	require.Len(t, w.sets.Changesets, 1)
	cs := w.sets.Changesets[0]
	assert.Equal(t, severalTargets, cs.TargetURN)
	assert.Equal(t, []string{"i1"}, cs.SourceInsightIDs, "an insight named twice is applied once")
	require.Len(t, cs.Targets, 3)
	assert.Equal(t, "kp:refunds", cs.Targets[1].TargetURN)
	assert.Equal(t, "Counted when asked for.", cs.Targets[1].PreviousValue[pageFieldBody])
	assert.Equal(t, "create_page", cs.ChangeTypeOf("kp:returns"))
	assert.Equal(t, changeMultiple, cs.ChangeTypeOf("kp:elsewhere"))
	require.Len(t, w.store.MarkAppliedCalls, 1)

	assert.Equal(t, cs.ID, out["changeset_id"])
	assert.EqualValues(t, 1, out["insights_marked_applied"])
	places, _ := out["targets"].([]any)
	require.Len(t, places, 3)
	first, _ := places[1].(map[string]any)
	assert.Equal(t, "https://portal.example.com/portal/knowledge/pages/kp-refunds", first["portal_url"])
}

func TestApplyList_OfOneIsRecordedAsItsSingleCall(t *testing.T) {
	w := newListWorld(t)
	_, refused := w.apply(t, listOf(columnTarget))
	require.Empty(t, refused)
	cs := w.sets.Changesets[0]
	assert.Equal(t, testEntityURN, cs.TargetURN)
	assert.Empty(t, cs.Targets)
	assert.Len(t, cs.Places(), 1)
	rollbackOK(t, w.tk, cs.ID)
}

func TestApplyList_RefusalNamesEveryTargetAtFault(t *testing.T) {
	prompt := `{"entity_urn":"` + testEntityURN + `","changes":[{"change_type":"add_prompt","target":"p","detail":"x"}]}`
	term := `{"entity_urn":"` + testEntityURN + `","changes":[{"change_type":"add_glossary_term","target":"","detail":"Net amount"}]}`
	cases := map[string]struct {
		raw       string
		want, not []string
	}{
		"a stale page and an unknown entity": {
			listOf(columnTarget, `{"page":{"id":"refunds","base_version":2,"body":"x"}}`, `{"entity_urn":"mcp:glossary_term:none","changes":[{"change_type":"update_description","target":"","detail":"x"}]}`),
			[]string{"targets[1] (refunds)", "version 3", "with fetch", "targets[2] (mcp:glossary_term:none)"},
			[]string{"targets[0]"},
		},
		"a place twice": {listOf(columnTarget, columnTarget), []string{"targets[1]", "targets[0] names the same place"}, nil},
		"one value from two targets": {
			listOf(columnTarget, `{"entity_urn":"mcp:column:(trino,acme,test.table,amount)","changes":[{"change_type":"update_description","target":"","detail":"x"}]}`),
			[]string{"targets[1]", "targets[0] also writes the description of mcp:column:"},
			nil,
		},
		"a prompt":                  {listOf(prompt), []string{"add_prompt cannot be in a list"}, nil},
		"a term not held":           {listOf(term), []string{`no glossary term named "Net amount"`}, nil},
		"no place":                  {listOf(`{}`), []string{"targets[0]: a target needs entity_urn with changes, or page"}, nil},
		"two places":                {listOf(`{"entity_urn":"` + testEntityURN + `","page":{"slug":"x"}}`), []string{"not both"}, nil},
		"no changes":                {listOf(`{"entity_urn":"` + testEntityURN + `"}`), []string{"changes is required"}, nil},
		"not a reference":           {listOf(`{"entity_urn":"orders","changes":[{"change_type":"add_tag","target":"","detail":"x"}]}`), []string{"not a catalog reference"}, nil},
		"an insight nobody holds":   {`{"action":"apply","insight_ids":["none"],"targets":[` + columnTarget + `]}`, []string{"insight_ids: insight none not found"}, []string{"targets[0]"}},
		"a bad reference":           {listOf(`{"page":{"id":"refunds","references":["nonsense"]}}`), []string{"targets[0] (kp:refunds): invalid page reference"}, nil},
		"agent instructions":        {`{"action":"apply","sink":"agent_instructions","targets":[` + columnTarget + `]}`, []string{"agent instructions cannot be one of several targets"}, nil},
		"a list and a single place": {`{"action":"apply","entity_urn":"` + testEntityURN + `","targets":[` + columnTarget + `]}`, []string{"put every place in targets"}, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := newListWorld(t)
			_, refused := w.apply(t, tc.raw)
			for _, want := range tc.want {
				assert.Contains(t, refused, want)
			}
			for _, not := range tc.not {
				assert.NotContains(t, refused, not+" ")
			}
			assert.Empty(t, w.sets.Changesets)
			assert.Empty(t, w.store.MarkAppliedCalls)
		})
	}
}

func TestApplyList_Limits(t *testing.T) {
	w := newListWorld(t)
	_, refused := w.apply(t, listOf(slices.Repeat([]string{columnTarget}, MaxApplyTargets+1)...))
	assert.Contains(t, refused, "targets takes at most 20 (got 21)")
	ids := make([]string, MaxInsightIDs+1)
	for i := range ids {
		ids[i] = fmt.Sprintf(`"i%d"`, i)
	}
	_, refused = w.apply(t, `{"action":"apply","insight_ids":[`+strings.Join(ids, ",")+`],"targets":[`+columnTarget+`]}`)
	assert.Contains(t, refused, "insight_ids takes at most 50 (got 51)")
	w.tk.SetTransactions(nil)
	_, refused = w.apply(t, listOf(columnTarget))
	assert.Contains(t, refused, "needs a database")
}

// A page the store refuses at the write is named, and a page citing it is not
// at fault.
func TestApplyList_ARefusalAtTheWriteIsNamed(t *testing.T) {
	w := newListWorld(t)
	w.pages.insertErr = errKP
	_, refused := w.apply(t, listOf(refundsTarget, returnsTarget))
	assert.Contains(t, refused, "targets[1] (kp:returns): creating knowledge page: kp boom")
	assert.NotContains(t, refused, "targets[0]")

	w = newListWorld(t)
	w.pages.validateErr = errKP
	_, refused = w.apply(t, listOf(refundsTarget))
	assert.Contains(t, refused, "validating page references: kp boom")

	w = newListWorld(t)
	w.pages.filterErr = errKP
	_, refused = w.apply(t, listOf(refundsTarget))
	assert.Contains(t, refused, "filtering insight references")
}

func TestApplyList_ASimilarPageIsNamed(t *testing.T) {
	w := newListWorld(t)
	w.tk.SetPageGuards(knowledgepage.PageGuards{DedupThreshold: 0.9}, fakeEmbedder{})
	w.pages.searchResults = []knowledgepage.ScoredPage{{Page: *w.pages.pages["refunds"], Score: 0.99}}
	_, refused := w.apply(t, listOf(returnsTarget))
	assert.Contains(t, refused, `a similar knowledge page already exists: "Refunds" (mcp:knowledge_page:refunds)`)
	w.pages.searchErr = errKP
	_, refused = w.apply(t, listOf(returnsTarget))
	assert.Contains(t, refused, "checking for duplicate pages")
}

func TestApplyList_UnavailableSinks(t *testing.T) {
	w := newListWorld(t)
	w.tk.SetPageWriter(nil)
	w.tk.curator.store = nil
	_, refused := w.apply(t, listOf(columnTarget, returnsTarget))
	assert.Contains(t, refused, "no platform catalog is available")
	assert.Contains(t, refused, "knowledge-page promotion is not configured")
}

// The confirmation shows each target's change and holds for exactly the list,
// the person and the versions shown.
func TestApplyList_AConfirmationIsOfOneList(t *testing.T) {
	w := newListWorld(t)
	w.tk.requireConfirmation = true
	confirm := func(raw, with string) map[string]any {
		// The stores of this test undo nothing, so each ask starts from a new world.
		w = newListWorld(t)
		w.tk.requireConfirmation = true
		out, refused := w.apply(t, strings.Replace(raw, `{`, `{"confirm":true,"confirmation":"`+with+`",`, 1))
		require.Empty(t, refused)
		return out
	}
	list := listOf(columnTarget, refundsTarget)
	out, refused := w.apply(t, list)
	require.Empty(t, refused)
	require.Equal(t, true, out["confirmation_required"])
	assert.Empty(t, w.sets.Changesets)
	shown, _ := json.Marshal(out["targets"])
	for _, want := range []string{"Net of refunds", "-Counted when asked for.", "+Counted when paid.", `"field":"description"`} {
		assert.Contains(t, string(shown), want)
	}
	word, _ := out["confirmation"].(string)
	require.Len(t, word, 64)

	assert.Equal(t, true, confirm(list, "")["confirmation_required"], "confirm alone confirms nothing")
	assert.Equal(t, true, confirm(listOf(refundsTarget, columnTarget), word)["confirmation_required"], "another order is another list")
	assert.Equal(t, true, confirm(strings.Replace(list, "paid", "sent", 1), word)["confirmation_required"])
	assert.Equal(t, true, confirm(strings.Replace(list, `"i1","i1"`, "", 1), word)["confirmation_required"], "other insights")
	assert.NotEmpty(t, confirm(list, word)["changeset_id"])
}

func TestApplyList_ATagAddedAndDeletedIsRefused(t *testing.T) {
	w := newListWorld(t)
	_, refused := w.apply(t, listOf(
		`{"entity_urn":"`+testEntityURN+`","changes":[{"change_type":"add_tag","target":"","detail":"stale"}]}`,
		`{"entity_urn":"mcp:tag:stale","changes":[{"change_type":"delete_tag","target":""}]}`))
	assert.Contains(t, refused, "targets[1] (mcp:tag:stale): another target also writes the tags of "+testEntityURN)
}

func TestTargetList_DigestCoversPersonAndVersions(t *testing.T) {
	list := func(by string, version int) string {
		return (&targetList{by: by, insights: []string{}, targets: []*listedTarget{{
			name: "x", written: curationResult{changes: []catalog.Change{{Reference: "r", Aspect: "tags", Version: version}}},
		}}}).digest()
	}
	assert.Equal(t, list("a", 1), list("a", 1))
	assert.NotEqual(t, list("a", 1), list("b", 1))
	assert.NotEqual(t, list("a", 1), list("a", 2))
}

func TestApplyList_FailuresOfTheRecordWriteNothing(t *testing.T) {
	w := newListWorld(t)
	w.sets.InsertErr = errors.New("no room")
	_, refused := w.apply(t, listOf(columnTarget))
	assert.Contains(t, refused, "nothing was written: recording the changeset: no room")
	w = newListWorld(t)
	w.store.MarkAppliedErr = errors.New("gone")
	_, refused = w.apply(t, listOf(columnTarget))
	assert.Contains(t, refused, "marking insight i1 applied: gone")
}

func TestApplyList_ALongValueIsCut(t *testing.T) {
	w := newListWorld(t)
	w.tk.requireConfirmation = true
	long := strings.Repeat("ünit ", 4000)
	out, refused := w.apply(t, listOf(strings.Replace(columnTarget, "Net of refunds", long, 1)))
	require.Empty(t, refused)
	shown, _ := json.Marshal(out["targets"])
	assert.Less(t, len(shown), 2*previewValueMost)
	assert.Contains(t, string(shown), "bytes in all]")
}

// Reach: a caller is refused a list holding a place their persona does not
// reach in the single call's words, and a changeset does not name it to them.
func TestApplyList_ReachIsTheSingleCalls(t *testing.T) {
	w := newListWorld(t)
	out, refused := w.apply(t, listOf(columnTarget, refundsTarget))
	require.Empty(t, refused)
	id, _ := out["changeset_id"].(string)
	w.tk.SetCatalogReach(func(_ context.Context, ref string) bool { return ref != testEntityURN })

	_, refused = w.apply(t, listOf(columnTarget, returnsTarget))
	assert.Contains(t, refused, unreachable(testEntityURN))
	assert.NotContains(t, w.pages.pages, "returns", "the fake undoes nothing, so nothing was tried")

	listed, _ := w.apply(t, `{"action":"list_changesets","entity_urn":"mcp:knowledge_page:refunds"}`)
	assert.Equal(t, "kp:refunds", w.sets.LastFilter.EntityURN)
	raw, _ := json.Marshal(listed)
	assert.NotContains(t, string(raw), testEntityURN)
	assert.Contains(t, string(raw), `"hidden_targets":1`)
	_, refused = w.apply(t, `{"action":"rollback","changeset_id":"`+id+`"}`)
	assert.Contains(t, refused, "also wrote a place your persona does not reach")
	assert.NotContains(t, refused, testEntityURN)
}

func TestRollbackList(t *testing.T) {
	written := func(t *testing.T) (*listWorld, string) {
		t.Helper()
		w := newListWorld(t)
		out, refused := w.apply(t, listOf(columnTarget, refundsTarget, returnsTarget))
		require.Empty(t, refused)
		id, _ := out["changeset_id"].(string)
		return w, `{"action":"rollback","changeset_id":"` + id + `"`
	}
	t.Run("restores every place", func(t *testing.T) {
		w, call := written(t)
		out, refused := w.apply(t, call+`,"entity_urn":"`+testEntityURN+`"}`)
		require.Empty(t, refused)
		assert.Len(t, out["reverted_changes"], 3)
		assert.Equal(t, []any{"i1"}, out["insights_returned_to_review"])
		assert.Empty(t, w.cat.Aspects(catalog.ColumnRef(testDataset, "amount")).Description)
		assert.Equal(t, "Counted when asked for.", w.pages.pages["refunds"].Body)
		assert.Len(t, w.pages.deleted, 1)
		_, refused = w.apply(t, call+`}`)
		assert.Contains(t, refused, "already been rolled back")
	})
	t.Run("names each place written since", func(t *testing.T) {
		w, call := written(t)
		w.pages.pages["refunds"].CurrentVersion = 9
		delete(w.pages.pages, "returns")
		_, refused := w.apply(t, call+`}`)
		assert.Contains(t, refused, "nothing was restored")
		assert.Contains(t, refused, "kp:refunds: ")
		assert.Contains(t, refused, "kp:returns: ")
		assert.NotContains(t, refused, testEntityURN)
		assert.Empty(t, w.store.ReturnToReviewIDs)
	})
	t.Run("refuses an entity it did not write", func(t *testing.T) {
		w, call := written(t)
		_, refused := w.apply(t, call+`,"entity_urn":"kp:other"}`)
		assert.Contains(t, refused, "does not belong to entity kp:other")
	})
	t.Run("needs transactions", func(t *testing.T) {
		w, call := written(t)
		w.tk.SetTransactions(nil)
		_, refused := w.apply(t, call+`}`)
		assert.Contains(t, refused, "not configured")
	})
	t.Run("fails whole when the record cannot be written", func(t *testing.T) {
		w, call := written(t)
		w.sets.RollbackErr = errors.New("no room")
		_, refused := w.apply(t, call+`}`)
		assert.Contains(t, refused, "recording the rollback")
	})
}

func TestPlacesChangedError_OfNewerWrites(t *testing.T) {
	edited := &PageEditedError{Slug: "a"}
	assert.True(t, (&PlacesChangedError{Places: []string{"a", "b"}, Reasons: []error{edited, fmt.Errorf("reading b: %w", ErrPageGone)}}).OfNewerWrites())
	fault := &PlacesChangedError{Places: []string{"a", "b"}, Reasons: []error{edited, errKP}}
	assert.False(t, fault.OfNewerWrites())
	require.ErrorIs(t, fault, errKP)
}

func TestReturnListed(t *testing.T) {
	cs := &Changeset{ID: "c", SourceInsightIDs: []string{"i1"}}
	_, err := returnListed(t.Context(), returnFails{err: errKP}, cs, "u")
	require.ErrorIs(t, err, errKP)
	moved, err := returnListed(t.Context(), returnFails{err: memory.ErrRecordNotFound}, cs, "u")
	require.NoError(t, err, "a forgotten insight does not hold the rollback up")
	assert.Equal(t, []string{}, moved)
}

type returnFails struct {
	InsightStore
	err error
}

func (r returnFails) ReturnToReview(context.Context, string, string, string) (bool, error) {
	return false, r.err
}

func TestApplySinks(t *testing.T) {
	assert.Equal(t, []string{""}, applyKnowledgeInput{}.sinks())
	assert.Equal(t, []string{opsobs.SinkCatalog, opsobs.SinkKnowledgePage},
		applyKnowledgeInput{Targets: []applyTargetInput{{}, {Page: &pagePromotionInput{}}}}.sinks())
}

// The list's schema carries the fields one place takes, without repeating what
// they mean.
func TestTargetsSchema(t *testing.T) {
	var schema struct {
		Properties struct {
			Targets struct {
				Type  string `json:"type"`
				Items struct {
					Properties map[string]struct {
						Properties map[string]any `json:"properties"`
						Items      map[string]any `json:"items"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"targets"`
			Confirmation map[string]any `json:"confirmation"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(applyKnowledgeSchema, &schema))
	assert.Equal(t, "array", schema.Properties.Targets.Type)
	page := schema.Properties.Targets.Items.Properties["page"]
	assert.Contains(t, page.Properties, "base_version")
	assert.Equal(t, map[string]any{"type": "string"}, page.Properties["body"])
	assert.Contains(t, schema.Properties.Targets.Items.Properties["changes"].Items, "properties")
	assert.Equal(t, "string", schema.Properties.Confirmation["type"])
}
