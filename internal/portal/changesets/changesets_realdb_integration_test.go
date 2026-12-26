//go:build integration

package changesets_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/changesets"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const base = "/api/v1/portal/knowledge/changes"

var orders = catalog.DatasetRef("trino", "warehouse", "hive", "sales", "orders")

// site is a deployment with the real stores. sam reviews insights and reaches
// the connection warehouse, ben reviews them and does not, and vera does not
// review any.
type site struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	cat   *catalogstore.Store
	pages interface {
		knowledgepage.Store
		knowledge.PageReverter
	}
	insights knowledge.InsightStore
	sets     knowledge.ChangesetStore
}

func open(t *testing.T) *site {
	db := testdb.New(t)
	s := &site{
		t: t, db: db, mux: http.NewServeMux(), cat: catalogstore.New(db), pages: knowledgepage.NewPostgresStoreSearcher(db),
		insights: knowledge.NewMemoryInsightAdapter(memory.NewPostgresStore(db)), sets: knowledge.NewPostgresChangesetStore(sharedtx.Over(db)),
	}
	ctx := context.Background()
	_, err := s.cat.PutDataset(ctx, catalog.DatasetInput{Ref: orders, Type: catalog.DatasetTable, Columns: []catalog.ColumnInput{{Name: "amount", DataType: "double"}}})
	require.NoError(t, err)
	s.exec(`INSERT INTO users (email, first_name, last_name) VALUES ('sam@example.com','Sam','Zimmer'), ('zoe@example.com','Ada','Stone')`)
	run := func(ctx context.Context, fn func(context.Context) error) error { return sharedtx.Run(ctx, db, fn) }
	checker := access.New(access.Config{
		AdminRule: func(roles []string) bool { return len(roles) == 1 && roles[0] == "admin" },
		PersonaTools: func(roles []string) []string {
			if len(roles) == 1 && roles[0] == "reviewer" {
				return []string{"apply_knowledge"}
			}
			return nil
		},
	})
	s.mux.HandleFunc("POST /api/v1/portal/knowledge-pages/refs/resolve", func(w http.ResponseWriter, r *http.Request) {
		// Whoever asks may open everything but what is secret.
		var in struct{ URNs []string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		refs := []map[string]any{}
		for _, urn := range in.URNs {
			refs = append(refs, map[string]any{"urn": urn, "label": "Name of " + urn[strings.LastIndex(urn, ":")+1:], "exists": true, "accessible": !strings.Contains(urn, "secret")})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"refs": refs})
	})
	changesets.Mount(changesets.Config{
		Store: &changesets.Store{DB: db}, Changesets: s.sets,
		Revert: func(ctx context.Context, cs *knowledge.Changeset, by string) (*knowledge.RollbackResult, error) {
			return knowledge.RevertChangeset(ctx, knowledge.RollbackDeps{Catalog: s.cat, Changesets: s.sets, Insights: s.insights, Pages: s.pages, Transactions: run}, cs, by)
		},
		Reaches: func(u *access.User) func(string) bool {
			return func(ref string) bool { return u.Email != "ben@example.com" || !strings.Contains(ref, "warehouse") }
		},
	})(s.mux, checker)
	return s
}

func (s *site) exec(query string, args ...any) {
	s.t.Helper()
	_, err := s.db.Exec(query, args...)
	require.NoError(s.t, err, query)
}

func (s *site) ask(who, method, path, body string, into any) int {
	s.t.Helper()
	r := httptest.NewRequest(method, base+path, strings.NewReader(body))
	role := map[string]string{"sam": "reviewer", "ben": "reviewer", "root": "admin"}[who]
	r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: who, Email: who + "@example.com", Roles: []string{role}}))
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if into != nil {
		require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

// insight is one that sam approved.
func (s *site) insight(id, text string) string {
	s.t.Helper()
	require.NoError(s.t, s.insights.Insert(context.Background(), knowledge.Insight{ID: id, CapturedBy: "ann@example.com", InsightText: text, Status: knowledge.StatusPending}))
	require.NoError(s.t, s.insights.UpdateStatus(context.Background(), id, knowledge.StatusApproved, "sam@example.com", ""))
	return id
}

func (s *site) record(cs knowledge.Changeset, age string) {
	s.t.Helper()
	ctx := context.Background()
	require.NoError(s.t, s.sets.InsertChangeset(ctx, cs))
	for _, id := range cs.SourceInsightIDs {
		require.NoError(s.t, s.insights.MarkApplied(ctx, id, cs.AppliedBy, cs.ID))
	}
	s.exec(`UPDATE knowledge_changesets SET created_at = now() - $2::interval WHERE id = $1`, cs.ID, age)
}

// describe writes a description of the column amount, as an assistant does.
func (s *site) describe(id, text, age, insight string) {
	s.t.Helper()
	raw, _ := json.Marshal(text)
	ref := orders
	ref.Kind, ref.Column = catalog.KindColumn, "amount"
	change, err := s.cat.WriteAspect(context.Background(), ref, catalog.AspectDescription, raw, "zoe@example.com")
	require.NoError(s.t, err)
	s.record(knowledge.Changeset{
		ID: id, TargetURN: orders.String(), ChangeType: "update_description", PreviousValue: map[string]any{}, AppliedBy: "zoe@example.com",
		NewValue:         map[string]any{"change_0": map[string]any{"change_type": "update_description", "target": "column:amount", "detail": text}, "catalog_changes": []string{change.ID}},
		SourceInsightIDs: []string{insight},
	}, age)
}

func (s *site) page(id, title, body, age, insight string) {
	s.t.Helper()
	require.NoError(s.t, s.pages.Insert(context.Background(), knowledgepage.Page{ID: id, Slug: id, Title: title, Body: body, Tags: []string{"sales"}}))
	s.exec(`UPDATE portal_knowledge_pages SET created_at = now() - $2::interval WHERE id = $1`, id, age)
	s.record(knowledge.Changeset{
		ID: "c-" + id, TargetURN: "kp:" + id, ChangeType: "create_page", PreviousValue: map[string]any{}, AppliedBy: "sam@example.com",
		NewValue: map[string]any{"title": title, "body": body, "tags": []string{"sales"}, "version": 1}, SourceInsightIDs: []string{insight},
	}, age)
}

func TestList_RealDB(t *testing.T) {
	s := open(t)
	s.describe("old", "The price a customer paid.", "3 days", s.insight("i1", "Amount is what was paid. Asked in the shop."))
	s.describe("new", "The price before tax.", "2 days", s.insight("i2", "Amount is before tax."))
	s.page("sale", "How we count a sale", "It counts when it is paid.", "1 day", s.insight("i3", "A sale counts when it is paid."))

	var page changesets.Page
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/list", "", &page))
	require.Len(t, page.Items, 3)
	first := page.Items[0]
	assert.Equal(t, "How we count a sale", first.Name)
	assert.Equal(t, "New page", first.How)
	assert.Equal(t, "page", first.Kind)
	assert.Equal(t, changesets.InPlace, first.Status)
	assert.Equal(t, "sam@example.com", first.ApprovedBy, "who approved it is kept with the change")
	assert.Equal(t, "orders", page.Items[1].Name)
	assert.Equal(t, "Description of amount changed", page.Items[1].How)
	assert.Equal(t, "Description of amount added", page.Items[2].How)
	assert.Equal(t, changesets.ChangedLater, page.Items[2].Status)
	assert.Equal(t, changesets.ChangedLater, page.Items[2].Cannot)

	for query, want := range map[string]int{
		"?q=asked+shop": 0, "?q=what+was+paid": 1, "?q=orders": 2, "?f.kind=page": 1, "?f.status=changed_later": 1,
		"?f.changed_by=zoe@example.com": 2, "?f.on=" + strings.ReplaceAll(orders.String(), " ", ""): 2, "?f.at=24h": 0,
	} {
		require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/list"+query, "", &page), query)
		assert.Equal(t, want, page.Total, query)
	}
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/list?sort=changed_by", "", &page))
	assert.Equal(t, "zoe@example.com", page.Items[0].ChangedBy, "Ada Stone stands before Sam Zimmer, whatever the addresses are")

	require.Equal(t, http.StatusOK, s.ask("ben", http.MethodGet, "/list", "", &page))
	assert.Equal(t, 1, page.All, "a table on a connection somebody does not reach is not even counted")
	assert.Equal(t, http.StatusNotFound, s.ask("ben", http.MethodGet, "/new", "", nil))
	// The older routes ask which ones somebody may open.
	store := &changesets.Store{DB: s.db}
	ben := changesets.Reader{Email: "ben@example.com", Reaches: func(ref string) bool { return !strings.Contains(ref, "warehouse") }}
	ids, err := store.Shown(t.Context(), ben, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"c-sale"}, ids)
	ids, err = store.Shown(t.Context(), ben, "new")
	require.NoError(t, err)
	assert.Equal(t, []string{}, ids)
	_, total, err := s.sets.ListChangesets(t.Context(), knowledge.ChangesetFilter{IDs: []string{"c-sale", "gone"}})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	_, total, err = s.sets.ListChangesets(t.Context(), knowledge.ChangesetFilter{IDs: ids})
	require.NoError(t, err)
	assert.Zero(t, total, "no ids are none, and not every one")
	assert.Equal(t, http.StatusForbidden, s.ask("vera", http.MethodGet, "/list", "", nil))
	assert.Equal(t, http.StatusBadRequest, s.ask("sam", http.MethodGet, "/list?sort=nothing", "", nil))
}

// A change of something that did not exist before has a JSON null as its old
// value, and the list reads it like any other.
func TestList_RealDB_NothingWasThereBefore(t *testing.T) {
	s := open(t)
	s.page("sale", "How we count a sale", "It counts when it is paid.", "1 day", s.insight("i1", "A sale counts when it is paid."))
	s.exec(`UPDATE knowledge_changesets SET previous_value = 'null', targets = '[]'`)
	var page changesets.Page
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/list", "", &page))
}

func TestList_RealDB_ProjectPagesStayWithTheProject(t *testing.T) {
	s := open(t)
	s.page("plan", "Store plan", "Where stores open.", "1 day", s.insight("i1", "Stores open in May."))
	s.exec(`INSERT INTO projects (id, name, created_by) VALUES ('p1','Stores','x')`)
	s.exec(`UPDATE portal_knowledge_pages SET project_id = 'p1' WHERE id = 'plan'`)
	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		u := access.GetUser(ctx)
		if u != nil && u.Email == "sam@example.com" {
			return knowledgepage.ProjectAccess{Projects: []string{"p1"}}
		}
		return knowledgepage.ProjectAccess{All: u == nil || u.Email != "ben@example.com"}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	var page changesets.Page
	require.Equal(t, http.StatusOK, s.ask("ben", http.MethodGet, "/list", "", &page))
	assert.Zero(t, page.All)
	assert.Equal(t, http.StatusNotFound, s.ask("ben", http.MethodGet, "/c-plan", "", nil))
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/list", "", &page))
	assert.Equal(t, "read_only", page.Items[0].Cannot, "who only reads the project is told before")
	assert.Equal(t, http.StatusForbidden, s.ask("sam", http.MethodPost, "/c-plan/undo", "", nil))
	s.exec(`DELETE FROM portal_knowledge_pages WHERE id = 'plan'`)
	require.Equal(t, http.StatusOK, s.ask("ben", http.MethodGet, "/list", "", &page))
	assert.Zero(t, page.All, "nor after the page is deleted for good")
	require.Equal(t, http.StatusOK, s.ask("root", http.MethodGet, "/list", "", &page))
	assert.Equal(t, 1, page.All)
	assert.Equal(t, changesets.Deleted, page.Items[0].Status)
}

func TestOne_RealDB_SaysWhyItCannotBeUndone(t *testing.T) {
	s := open(t)
	s.describe("old", "The price a customer paid.", "3 days", s.insight("i1", "Amount is what was paid."))
	s.describe("new", "The price before tax.", "2 days", s.insight("i2", "Amount is before tax."))

	var one changesets.Change
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/new", "", &one))
	assert.Equal(t, []changesets.Part{{Label: "Description of the column amount", Before: "The price a customer paid.", After: "The price before tax."}}, one.Parts)
	assert.Equal(t, 1, one.PartsTotal)
	assert.Equal(t, []changesets.Insight{{ID: "i2", Name: "Amount is before tax", Status: "applied"}}, one.Insights)
	assert.Nil(t, one.Block)
	assert.Equal(t, "restore", one.Undoing)

	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/old", "", &one))
	require.NotNil(t, one.Block)
	assert.Equal(t, "zoe@example.com", one.Block.By)
	assert.Equal(t, "new", one.Block.Change)
	var problem struct{ Detail string }
	assert.Equal(t, http.StatusConflict, s.ask("sam", http.MethodPost, "/old/undo", "", &problem))
	assert.Equal(t, "the change was not undone: zoe@example.com has changed the item again", problem.Detail)

	// One from before the catalog, and one that also made a prompt.
	s.record(knowledge.Changeset{ID: "datahub", TargetURN: orders.String(), ChangeType: "update_description", NewValue: map[string]any{
		"change_0": map[string]any{"change_type": "update_description", "target": "", "detail": "Orders."},
	}}, "9 days")
	s.record(knowledge.Changeset{ID: "prompt", TargetURN: orders.String(), ChangeType: "add_prompt", NewValue: map[string]any{
		"catalog_changes": []string{}, "change_0": map[string]any{"change_type": "add_prompt", "target": "Check a table", "detail": "x"},
	}}, "8 days")
	s.record(knowledge.Changeset{ID: "foreign", TargetURN: orders.String(), ChangeType: "update_description", NewValue: map[string]any{
		"catalog_changes": []string{"not-an-id"},
	}}, "7 days")
	var foreign changesets.Change
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/foreign", "", &foreign), "an id that is none fails nothing")
	assert.Equal(t, "deleted", foreign.Block.Why)
	var why changesets.Change
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/datahub", "", &why))
	assert.Equal(t, "old_catalog", why.Block.Why)
	assert.Equal(t, "Orders.", why.Parts[0].After)
	why = changesets.Change{}
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/prompt", "", &why))
	assert.Equal(t, changesets.Block{Why: "prompt", Prompt: "Check a table"}, *why.Block)
	assert.Equal(t, http.StatusConflict, s.ask("sam", http.MethodPost, "/prompt/undo", "", nil))
}

func TestUndo_RealDB(t *testing.T) {
	s := open(t)
	s.page("sale", "How we count a sale", "It counts when it is paid.", "1 day", s.insight("i3", "A sale counts when it is paid."))
	assert.Equal(t, http.StatusForbidden, s.ask("vera", http.MethodPost, "/c-sale/undo", "", nil))
	assert.Equal(t, http.StatusBadRequest, s.ask("sam", http.MethodPost, "/c-sale/undo", `{"reason":"`+strings.Repeat("a", 2001)+`"}`, nil))

	var undone struct {
		changesets.Change
		InsightsBack []string `json:"insights_back"`
	}
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodPost, "/c-sale/undo", `{"reason":" Only for one region. "}`, &undone))
	assert.Equal(t, []string{"i3"}, undone.InsightsBack)
	assert.Equal(t, changesets.Undone, undone.Status)
	assert.Equal(t, "trash", undone.Undoing)
	assert.Equal(t, "trash", undone.Targets[0].State)
	assert.Equal(t, "Only for one region.", undone.Undone.Reason)
	assert.Equal(t, "sam@example.com", undone.Undone.By)
	assert.Equal(t, "waiting", undone.Insights[0].Status)
	back, err := s.insights.Get(context.Background(), "i3")
	require.NoError(t, err)
	assert.Equal(t, "Only for one region.", back.ReviewNotes, "the next reviewer reads why")

	assert.Equal(t, http.StatusConflict, s.ask("sam", http.MethodPost, "/c-sale/undo", "", nil))
	assert.Equal(t, http.StatusNotFound, s.ask("sam", http.MethodPost, "/none/undo", "", nil))
}

func TestParts_RealDB_OnlyThePassagesThatDiffer(t *testing.T) {
	s := open(t)
	s.page("long", "Handbook", "x", "2 days", s.insight("i1", "The handbook is long."))
	var before, after []string
	for i := range 30 {
		same := "Paragraph " + strings.Repeat("i", i+1)
		before, after = append(before, same, "Old "+same), append(after, same, "New "+same)
	}
	image := func(body []string, version int) map[string]any {
		return map[string]any{"title": "Handbook", "body": strings.Join(body, "\n\n"), "tags": []string{"sales"}, "version": version}
	}
	s.record(knowledge.Changeset{ID: "edit", TargetURN: "kp:long", ChangeType: "update_page", PreviousValue: image(before, 1), NewValue: image(after, 2), AppliedBy: "sam@example.com"}, "1 day")
	var one changesets.Change
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/edit", "", &one))
	assert.Equal(t, "Text changed", one.How)
	assert.Len(t, one.Parts, 5)
	assert.Equal(t, 30, one.PartsTotal)
	var more struct {
		Parts []changesets.Part
		Total int
	}
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/edit/parts?offset=25", "", &more))
	assert.Len(t, more.Parts, 5)
	assert.Equal(t, 30, more.Total)
	require.Equal(t, http.StatusOK, s.ask("sam", http.MethodGet, "/edit/parts?offset=900", "", &more))
	assert.Empty(t, more.Parts)
}

// manyChanges are 900 changes of pages with long texts, among 3,000 pages
// (#3613).
const manyChanges = `
WITH texts AS (SELECT i, (SELECT string_agg(md5(i || '-' || k), ' of the week ') FROM generate_series(1, 60 + i * 37 % 600) k) AS body FROM generate_series(1, 900) i)
INSERT INTO knowledge_changesets (id, created_at, target_urn, change_type, previous_value, new_value, applied_by)
SELECT 'many-' || i, NOW() - i * INTERVAL '1 minute', 'kp:page-' || i, 'update_page', jsonb_build_object('title', 'Page ' || i, 'body', body, 'version', 1),
	jsonb_build_object('title', 'Page ' || i, 'body', body || CASE WHEN i = 1 THEN '' ELSE ' and more' END, 'version', 2), 'zoe@example.com' FROM texts`

func TestTheChangesOpenFast_RealDB(t *testing.T) {
	s := open(t)
	s.exec(`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_at) SELECT 'id-' || i, 'page-' || i, 'Page ' || i, '', NOW() - INTERVAL '1 year' FROM generate_series(1, 3000) i`)
	s.exec(manyChanges)
	s.exec("ANALYZE knowledge_changesets, portal_knowledge_pages")
	testdb.Within(t, time.Second, "900 changes", func() error {
		var got struct{ Total int }
		if code := s.ask("root", http.MethodGet, "/list", "", &got); code != http.StatusOK || got.Total != 900 {
			return fmt.Errorf("%d with %d changes", code, got.Total)
		}
		return nil
	})
}
