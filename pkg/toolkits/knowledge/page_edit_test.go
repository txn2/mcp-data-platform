package knowledge

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// pageEdit is a toolkit over two pages, one with no slug, and what a call with
// the page payload as sent on the wire answers.
func pageEdit(t *testing.T) (*fakePageWriter, *spyChangesetStore, func(page string) (map[string]any, string)) {
	t.Helper()
	pw := newFakePageWriter()
	pw.pages["guide"] = &knowledgepage.Page{ID: "p1", Slug: "guide", Title: "Guide", Body: "# Guide\n\nCall us at noon.\n", Tags: []string{"ops"}, CurrentVersion: 3}
	pw.pages["-"] = &knowledgepage.Page{ID: "p2", Title: "Unnamed", Body: "Old text.", CurrentVersion: 1}
	pw.pages["builtin"] = &knowledgepage.Page{ID: "p3", Slug: "builtin", Title: "Docs", Body: "secret", Builtin: true}
	gone := time.Now()
	pw.pages["gone"] = &knowledgepage.Page{ID: "p4", Slug: "gone", Title: "Gone", Body: "x", DeletedAt: &gone}
	store := &fullSpyStore{Insights: []Insight{{ID: "i1", SinkClass: "business_knowledge"}}}
	cs := &spyChangesetStore{}
	tk := newApplyToolkit(t, store, cs, newFakeCatalog())
	tk.SetPageWriter(pw)
	return pw, cs, func(page string) (map[string]any, string) {
		t.Helper()
		var in applyKnowledgeInput
		require.NoError(t, json.Unmarshal([]byte(`{"action":"apply","sink":"knowledge_page","insight_ids":["i1"],"confirm":true,"page":`+page+`}`), &in))
		res, _, err := tk.handleApplyKnowledge(pageCtx(), &mcp.CallToolRequest{}, in)
		require.NoError(t, err)
		text, ok := res.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		if res.IsError {
			return nil, text.Text
		}
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(text.Text), &out))
		return out, ""
	}
}

const noonEdit = `"edits":[{"find":"noon","replace":"one"}]`

// TestPageEdit_ChangesOnlyWhatIsSent: an existing page named by id, slug or
// reference keeps every field a call does not send (#2917).
func TestPageEdit_ChangesOnlyWhatIsSent(t *testing.T) {
	for _, key := range []string{`"id":"p1"`, `"id":"guide"`, `"id":"mcp:knowledge_page:guide"`, `"id":"mcp:knowledge_page:p1"`, `"slug":"guide"`} {
		pw, cs, apply := pageEdit(t)
		out, refusal := apply(`{` + key + `,"base_version":3,` + noonEdit + `}`)
		require.Empty(t, refusal, key)
		page := pw.pages["guide"]
		assert.Equal(t, "# Guide\n\nCall us at one.\n", page.Body, key)
		assert.Equal(t, "Guide", page.Title)
		assert.Equal(t, []string{"ops"}, page.Tags)
		assert.Contains(t, out["diff"], "+Call us at one.")
		assert.EqualValues(t, 4, out["version"])
		require.Len(t, cs.Changesets, 1)
		assert.Equal(t, "kp:guide", cs.Changesets[0].TargetURN)
	}
	pw, _, apply := pageEdit(t)
	_, refusal := apply(`{"id":"guide","title":"New title"}`)
	require.Empty(t, refusal)
	assert.Equal(t, "New title", pw.pages["guide"].Title)
	assert.Contains(t, pw.pages["guide"].Body, "noon")
}

// TestPageEdit_APageWithNoSlug is recorded under its id, and not renamed.
func TestPageEdit_APageWithNoSlug(t *testing.T) {
	pw, cs, apply := pageEdit(t)
	_, refusal := apply(`{"id":"p2","edits":[{"find":"Old","replace":"New"}]}`)
	require.Empty(t, refusal)
	assert.Equal(t, "New text.", pw.pages["-"].Body)
	assert.Empty(t, pw.pages["-"].Slug)
	require.Len(t, cs.Changesets, 1)
	assert.Equal(t, "kp:p2", cs.Changesets[0].TargetURN)
}

// TestPageEdit_Refusals write nothing.
func TestPageEdit_Refusals(t *testing.T) {
	for page, want := range map[string]string{
		`{"id":"nope",` + noonEdit + `}`:                               `no knowledge page \"nope\"`,
		`{"id":"gone","title":"T"}`:                                    "no knowledge page",
		`{` + noonEdit + `}`:                                           "page.id",
		`{"id":"p1","slug":"other",` + noonEdit + `}`:                  "not both",
		`{"id":"p1","body":"b",` + noonEdit + `}`:                      "not both",
		`{"id":"p1","base_version":2,` + noonEdit + `}`:                "fetch",
		`{"id":"builtin","edits":[{"find":"zzz","replace":""}]}`:       "read-only",
		`{"id":"p1","edits":[{"find":"absent","replace":""}]}`:         "absent",
		`{"slug":"guide","title":"T","body":"b","base_version":1}`:     "fetch",
		`{"slug":"brand-new","title":"T","body":"b","base_version":1}`: "no page with slug",
	} {
		pw, cs, apply := pageEdit(t)
		_, refusal := apply(page)
		assert.Contains(t, refusal, want, page)
		assert.NotContains(t, refusal, "secret")
		assert.Empty(t, pw.updated, page)
		assert.Empty(t, cs.Changesets, page)
	}
	pw, cs, apply := pageEdit(t)
	pw.moved = true
	_, refusal := apply(`{"id":"p1",` + noonEdit + `}`)
	assert.Contains(t, refusal, "fetch", "a save between the read and the write is not undone")
	assert.Empty(t, cs.Changesets)
	pw.getErr = errors.New("down")
	_, refusal = apply(`{"id":"p1",` + noonEdit + `}`)
	assert.Contains(t, refusal, "down")
}

// TestPageReferences_ASlugIsStoredAsTheID (#2917).
func TestPageReferences_ASlugIsStoredAsTheID(t *testing.T) {
	pw, _, apply := pageEdit(t)
	_, refusal := apply(`{"slug":"new","title":"New","body":"b","references":["mcp:knowledge_page:guide"]}`)
	require.Empty(t, refusal)
	refs := pw.refs[pw.pages["new"].ID]
	require.Len(t, refs, 1)
	assert.Equal(t, "p1", refs[0].RefPageID)
}

// TestApplyKnowledgeSchema_TakesPageEdits from the shared edit grammar.
func TestApplyKnowledgeSchema_TakesPageEdits(t *testing.T) {
	var schema map[string]any
	require.NoError(t, json.Unmarshal(applyKnowledgeSchema, &schema))
	props := schema["properties"].(map[string]any)["page"].(map[string]any)["properties"].(map[string]any) //nolint:errcheck,forcetypeassert // a wrong shape fails the test
	for _, name := range []string{"id", "edits", "base_version", "slug"} {
		assert.Contains(t, props, name)
	}
}
