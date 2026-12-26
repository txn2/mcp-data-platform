//go:build integration

package insights_test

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

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/insights"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const base = "/api/v1/portal/knowledge/insights"

var (
	receipts = catalog.DatasetRef("trino", "warehouse", "hive", "sales", "receipts_daily").String()
	stores   = catalog.DatasetRef("trino", "warehouse", "hive", "sales", "stores").String()
	secret   = catalog.DatasetRef("trino", "payroll", "hive", "hr", "salaries").String()
)

// site is a deployment with the real stores: priya and jordan find insights,
// lena reviews them and does not reach the connection payroll.
type site struct {
	t         *testing.T
	db        *sql.DB
	h         http.Handler
	store     knowledge.InsightStore
	told      []insights.Notice
	withdrawn []string
	rows      map[string]int64
	related   *knowledge.CandidateReview
	unrelated error
}

func open(t *testing.T) *site {
	db := testdb.New(t)
	ctx := t.Context()
	cat, pages := catalogstore.New(db), knowledgepage.NewPostgresStoreSearcher(db)
	for _, ref := range []string{receipts, stores, secret} {
		parsed, err := catalog.ParseRef(ref)
		require.NoError(t, err)
		_, err = cat.PutDataset(ctx, catalog.DatasetInput{Ref: parsed, Type: catalog.DatasetTable})
		require.NoError(t, err)
	}
	require.NoError(t, pages.Insert(ctx, knowledgepage.Page{ID: "kp1", Slug: "sale", Title: "How we count a sale", Body: "It counts when it is paid."}))
	s := &site{t: t, db: db, store: knowledge.NewMemoryInsightAdapter(memory.NewPostgresStore(db)), rows: map[string]int64{}}
	s.exec(`INSERT INTO users (email, first_name, last_name) VALUES ('priya@example.com','Zelda','Zimmer'), ('jordan@example.com','Ada','Stone')`)
	steps, mux := undo.New(db), http.NewServeMux()
	checker := access.New(access.Config{
		AdminRule: func(roles []string) bool { return len(roles) == 1 && roles[0] == "admin" },
		PersonaTools: func(roles []string) []string {
			if len(roles) == 1 && roles[0] == "reviewer" {
				return []string{"apply_knowledge"}
			}
			return nil
		},
	})
	insights.Mount(insights.Config{
		Changer: &insights.Changer{
			Store: &insights.Store{DB: db}, Own: records.Own(db, steps), Insights: s.store, Pages: pages,
			Decisions: &records.Changer{DB: db, Steps: steps, Kind: records.KindDecision},
			Tell:      func(_ context.Context, n insights.Notice) { s.told = append(s.told, n) },
		},
		Withdraw: func(_ context.Context, event string) { s.withdrawn = append(s.withdrawn, event) },
		Counted:  func(context.Context, []string) map[string]int64 { return s.rows },
		Related:  func(context.Context, string) (*knowledge.CandidateReview, error) { return s.related, s.unrelated },
		Reaches: func(*access.User) func(string) bool {
			return func(ref string) bool { return !strings.Contains(ref, "payroll") }
		},
	})(mux, checker)
	mux.HandleFunc("POST /api/v1/portal/knowledge-pages/refs/resolve", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"refs":[{"urn":"mcp:knowledge_page:kp1","type":"knowledge_page","label":"How we count a sale","exists":true,"accessible":true}]}`))
	})
	steps.Mount(mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	s.h = basedon.Guard("/api/", mux)
	return s
}

func (s *site) exec(query string, args ...any) {
	s.t.Helper()
	_, err := s.db.Exec(query, args...)
	require.NoError(s.t, err, query)
}

func (s *site) send(who, method, path, version, body string, into any) int {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if version != "" {
		r.Header.Set("If-Match", `"`+version+`"`)
	}
	role := map[string]string{"lena": "reviewer", "alex": "reviewer", "root": "admin"}[who]
	r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: who, Email: who + "@example.com", Roles: []string{role}}))
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	if into != nil {
		require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func (s *site) get(who, path string, into any) int {
	s.t.Helper()
	return s.send(who, http.MethodGet, base+path, "", "", into)
}

type item struct {
	insights.Item
	Undo *undo.Ticket `json:"undo"`
}

type problem struct {
	Detail    string `json:"detail"`
	Type      string `json:"type"`
	ChangedBy string `json:"changed_by"`
}

// found is an insight of who, noted age ago.
func (s *site) found(id, who, text, age string, refs ...string) {
	s.t.Helper()
	require.NoError(s.t, s.store.Insert(context.Background(), knowledge.Insight{
		ID: id, CapturedBy: who + "@example.com", InsightText: text, Status: knowledge.StatusPending, Category: "correction", Confidence: "high",
		EntityURNs: refs, SessionID: "session-" + id,
	}))
	s.exec(`UPDATE memory_records SET created_at = now() - $2::interval, updated_at = now() - $2::interval WHERE id = $1`, id, age)
}

func ids(p insights.Page) []string {
	out := []string{}
	for _, r := range p.Items {
		out = append(out, r.ID)
	}
	return out
}

func TestLists_RealDB(t *testing.T) {
	s := open(t)
	s.found("old", "priya", "The amount is before tax. Add tax for what was paid.", "41 days", receipts)
	s.found("mid", "jordan", "Store 17 is closed on Mondays.", "35 days", receipts, stores)
	s.found("new", "jordan", "Gift cards count when they are used.", "1 hour")
	s.found("pay", "jordan", "Salaries are paid on the 25th.", "2 hours", secret)
	require.NoError(t, s.store.UpdateStatus(t.Context(), "new", knowledge.StatusApproved, "lena@example.com", ""))

	var page insights.Page
	require.Equal(t, http.StatusOK, s.get("Priya", "/list?of=mine", &page))
	assert.Equal(t, []string{"old"}, ids(page), "capitals in the address make no other person (#3617)")
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=review", &page))
	assert.Equal(t, []string{"old", "mid", "pay"}, ids(page), "the longest wait first")
	assert.Equal(t, 3, page.Waiting.Count)
	assert.Equal(t, 2, page.Waiting.Over30Days)
	assert.WithinDuration(t, time.Now().Add(-41*24*time.Hour), *page.Waiting.OldestAt, time.Hour)
	assert.Equal(t, "The amount is before tax", page.Items[0].Name)
	assert.Empty(t, page.Items[2].Tables, "a table on a connection somebody does not reach has no name there")
	assert.Equal(t, 1, page.Items[2].HiddenTables)
	for _, v := range page.Filters["table"] {
		assert.NotContains(t, v.Value, "payroll")
	}

	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=everyone", &page))
	assert.Equal(t, []string{"new", "pay", "mid", "old"}, ids(page), "the newest first")
	for query, want := range map[string]int{
		"&q=receipts": 2, "&q=paid+tax": 1, "&f.status=approved": 1, "&f.found_by=jordan@example.com": 3, "&f.table=" + stores: 1,
		"&f.reviewed_by=": 3, "&f.reviewed_by=lena@example.com": 1, "&f.sure=low": 0, "&f.kind=correction": 4, "&f.found=24h": 2, "&q=salaries": 1, "&f.came_back=yes": 0,
	} {
		require.Equal(t, http.StatusOK, s.get("lena", "/list?of=everyone"+query, &page), query)
		assert.Equal(t, want, page.Total, query)
	}
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=everyone&sort=found_by", &page))
	assert.Equal(t, "old", page.Items[3].ID, "Zelda Zimmer comes after Ada Stone, whatever the addresses are")

	require.Equal(t, http.StatusOK, s.get("priya", "/list", &page))
	assert.Equal(t, []string{"old"}, ids(page))
	assert.Equal(t, 1, page.All)
	assert.Equal(t, http.StatusForbidden, s.get("priya", "/list?of=everyone", nil))
	assert.Equal(t, http.StatusForbidden, s.get("priya", "/list?of=review", nil))
	assert.Equal(t, http.StatusBadRequest, s.get("lena", "/list?of=nobody", nil))

	var place listquery.Place
	require.Equal(t, http.StatusOK, s.get("lena", "/mid/place?of=review", &place))
	assert.Equal(t, listquery.Place{Previous: "old", Next: "pay", Position: 2, Total: 3}, place)
	assert.Equal(t, http.StatusForbidden, s.get("priya", "/mid/place?of=review", nil))
}

func TestOne_RealDB_OwnOrReviewer(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax. Add tax.", "1 day", receipts)
	var one item
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.Equal(t, insights.May{Correct: true, TakeBack: true}, one.May)
	assert.Equal(t, "session-i1", one.Session)
	assert.False(t, one.NameIsAll)
	one = item{}
	require.Equal(t, http.StatusOK, s.get("lena", "/i1", &one))
	assert.Equal(t, insights.May{Approve: true, Decline: true, Outdate: true}, one.May)
	assert.Empty(t, one.Session, "the conversation is only for who had it")
	assert.Equal(t, http.StatusNotFound, s.get("jordan", "/i1", nil))
	assert.Equal(t, http.StatusNotFound, s.get("lena", "/none", nil))
	// A memory that is not an insight is not there, for a reviewer either.
	s.exec(`UPDATE memory_records SET dimension = 'preference' WHERE id = 'i1'`)
	assert.Equal(t, http.StatusNotFound, s.get("lena", "/i1", nil))
}

// How long a decision takes is read past a review time that is no time.
func TestOne_RealDB_DecidedSoon(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax. Add tax.", "1 day", receipts)
	for _, id := range []string{"d1", "d2", "d3", "d4"} {
		s.found(id, "priya", "This was decided before.", "3 days", receipts)
		s.exec(`UPDATE memory_records SET metadata = metadata || jsonb_build_object('insight_status', 'approved', 'reviewed_at', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')) WHERE id = $1`, id)
	}
	s.exec(`UPDATE memory_records SET metadata = metadata || '{"reviewed_at": "2026-13-99T00:00:00Z"}' WHERE id = 'd4'`)
	var one item
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.True(t, one.DecidedSoon)
	s.exec(`UPDATE memory_records SET created_at = now() - INTERVAL '30 days' WHERE id IN ('d1', 'd2')`)
	one = item{}
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.False(t, one.DecidedSoon)
}

func TestCorrect_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "3 days", receipts)
	s.exec(`UPDATE memory_records SET embedding_model = 'm', related_columns = $1 WHERE id = 'i1'`, `[{"urn":"`+receipts+`","column":"amount","relevance":"before tax"}]`)
	var before, after item
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &before))

	for body, says := range map[string]string{
		`{"text":" "}`: "Enter the insight.", `{"text":"Too short"}`: "Enter at least 10 characters.",
		`{"text":"` + strings.Repeat("ä", 4001) + `"}`: "The insight can have up to 4,000 characters.",
		`{"kind":"rumor"}`:              "The kind must be correction, business_context, data_quality, usage_guidance, relationship, enhancement or general.",
		`{"tables":["` + secret + `"]}`: secret + " is not in the catalog or you do not have access to it.",
		`{"tables":["mcp:dataset:(trino,warehouse,hive.sales.nothing)"]}`: "mcp:dataset:(trino,warehouse,hive.sales.nothing) is not in the catalog or you do not have access to it.",
	} {
		var p problem
		assert.Equal(t, http.StatusBadRequest, s.send("priya", http.MethodPut, base+"/i1", "", body, &p))
		assert.Equal(t, says, p.Detail)
	}
	assert.Equal(t, http.StatusNotFound, s.send("jordan", http.MethodPut, base+"/i1", "", `{"text":"Somebody else says so."}`, nil))
	assert.Equal(t, http.StatusNotFound, s.send("lena", http.MethodPut, base+"/i1", "", `{"text":"A reviewer says so too."}`, nil), "a reviewer decides, and does not rewrite")

	require.Equal(t, http.StatusOK, s.send("priya", http.MethodPut, base+"/i1", before.Version,
		`{"text":"`+strings.Repeat("ä", 4000)+`","kind":"data_quality","tables":["`+stores+`"]}`, &after))
	assert.Equal(t, "data_quality", after.Kind)
	assert.Equal(t, stores, after.Tables[0].Reference)
	assert.Empty(t, after.Columns, "a column of a table that was taken out goes with it")
	assert.NotEqual(t, before.Version, after.Version)
	var model string
	require.NoError(t, s.db.QueryRow(`SELECT embedding_model FROM memory_records WHERE id = 'i1'`).Scan(&model))
	assert.Empty(t, model, "the search by meaning reads the new text")

	// Somebody who began before is told.
	var p problem
	assert.Equal(t, http.StatusConflict, s.send("lena", http.MethodPost, base+"/i1/decision", before.Version, `{"decision":"approve"}`, &p))
	assert.Equal(t, "priya@example.com", p.ChangedBy)
	assert.Equal(t, "urn:mcp-data-platform:problem:changed-since", p.Type)

	require.Equal(t, http.StatusOK, s.send("priya", http.MethodPost, "/api/v1/portal/undo/"+after.Undo.ID, "", "", nil))
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &after))
	assert.Equal(t, before.Version, after.Version)
	assert.Equal(t, "The amount is before tax.", after.Text)
}

func TestDeclineCorrectAndSendAgain_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The load is done by 5 AM.", "40 days", receipts)
	s.found("i2", "jordan", "Store 17 is closed on Mondays.", "2 days")
	var p problem
	assert.Equal(t, http.StatusBadRequest, s.send("lena", http.MethodPost, base+"/i1/decision", "", `{"decision":"decline","note":" "}`, &p))
	assert.Equal(t, "Enter a reason. It is shown to the author.", p.Detail)
	assert.Equal(t, http.StatusForbidden, s.send("priya", http.MethodPost, base+"/i1/decision", "", `{"decision":"approve"}`, nil))

	var one item
	require.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, base+"/i1/decision", "", `{"decision":"decline","note":"What about Mondays?"}`, &one))
	assert.Equal(t, insights.Declined, one.Status)
	require.Len(t, s.told, 1)
	assert.Equal(t, "priya@example.com", s.told[0].To)
	assert.Equal(t, "What about Mondays?", s.told[0].Note)
	assert.Equal(t, one.Undo.Until.Unix(), s.told[0].At.Unix(), "nobody is told of a decision that can still be taken back")

	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.Equal(t, "What about Mondays?", one.Decision.Note)
	assert.True(t, one.May.Correct)
	assert.False(t, one.May.TakeBack)
	assert.Equal(t, http.StatusBadRequest, s.send("priya", http.MethodPut, base+"/i1", "", `{"text":"The load is done by 5 AM."}`, &p))
	assert.Equal(t, "The text is the same as the declined version. Make the changes the reviewer asked for.", p.Detail)

	one = item{}
	require.Equal(t, http.StatusOK, s.send("priya", http.MethodPut, base+"/i1", "", `{"text":"The load is done by 5 AM, on Mondays by 9."}`, &one))
	assert.Equal(t, insights.Waiting, one.Status)
	assert.Nil(t, one.Decision)
	assert.Equal(t, "lena@example.com", one.DeclinedBefore.By)
	assert.Equal(t, "What about Mondays?", one.DeclinedBefore.Note)
	var page insights.Page
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=review", &page))
	assert.Equal(t, []string{"i2", "i1"}, ids(page), "it goes to the end")
	assert.Zero(t, page.Waiting.Over30Days)
	stats, err := s.store.Stats(t.Context(), knowledge.InsightFilter{Status: knowledge.StatusPending})
	require.NoError(t, err)
	assert.Zero(t, stats.PendingOver30d, "the alert about a long queue counts the same way")
}

func TestDecideAndUndo_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "1 day")
	s.found("i2", "lena", "A sale counts when it is paid.", "2 days")
	var one item
	require.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, base+"/i1/decision", "", `{"decision":"approve"}`, &one))
	assert.Equal(t, insights.Approved, one.Status)
	assert.Equal(t, insights.May{Decline: true}, one.May)
	assert.Equal(t, http.StatusConflict, s.send("lena", http.MethodPost, base+"/i1/decision", "", `{"decision":"approve"}`, nil))
	assert.Equal(t, http.StatusNotFound, s.send("alex", http.MethodPost, "/api/v1/portal/undo/"+one.Undo.ID, "", "", nil), "only who decided takes it back")
	require.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, "/api/v1/portal/undo/"+one.Undo.ID, "", "", nil))
	assert.Equal(t, []string{s.told[0].Event}, s.withdrawn, "the notice goes with the decision")
	require.Equal(t, http.StatusOK, s.get("lena", "/i1", &one))
	assert.Equal(t, insights.Waiting, one.Status)

	// Decided again by somebody else, the first undo has nothing to put back.
	require.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, base+"/i1/decision", "", `{"decision":"approve"}`, &one))
	require.Equal(t, http.StatusOK, s.send("alex", http.MethodPost, base+"/i1/decision", "", `{"decision":"decline","note":"Not so."}`, nil))
	assert.Equal(t, http.StatusConflict, s.send("lena", http.MethodPost, "/api/v1/portal/undo/"+one.Undo.ID, "", "", nil))

	// Marked as outdated by a page, which has a name.
	assert.Equal(t, http.StatusBadRequest, s.send("lena", http.MethodPost, base+"/i2/decision", "", `{"decision":"outdated","replaced_by":"mcp:knowledge_page:none"}`, nil))
	one = item{}
	require.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, base+"/i2/decision", "", `{"decision":"outdated","replaced_by":"mcp:knowledge_page:kp1"}`, &one))
	assert.Equal(t, &insights.Replacement{Reference: "mcp:knowledge_page:kp1", Kind: "knowledge_page", Name: "How we count a sale"}, one.ReplacedBy)
	for _, n := range s.told {
		assert.NotEqual(t, "lena@example.com", n.To, "nobody is told of their own decision")
	}
}

func TestBulk_RealDB(t *testing.T) {
	s := open(t)
	for _, id := range []string{"a", "b", "c"} {
		s.found(id, "priya", "Insight "+id+" is long enough.", "1 day")
	}
	require.NoError(t, s.store.UpdateStatus(t.Context(), "c", knowledge.StatusRejected, "alex@example.com", "No."))
	var out struct {
		bulkroute.Result
		Undo *undo.Ticket `json:"undo"`
	}
	assert.Equal(t, http.StatusBadRequest, s.send("lena", http.MethodPost, base+"/bulk", "", `{"action":"decline","ids":["a"]}`, nil))
	assert.Equal(t, http.StatusForbidden, s.send("priya", http.MethodPost, base+"/bulk", "", `{"action":"approve","ids":["a"]}`, nil))
	require.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, base+"/bulk", "", `{"action":"decline","ids":["a","b","c","none"],"args":{"reason":"It was true last year."}}`, &out))
	assert.Equal(t, []string{"a", "b"}, out.Applied)
	assert.Equal(t, []bulkroute.Skipped{{ID: "c", Reason: "It is already declined."}, {ID: "none", Reason: bulkroute.ReasonHidden}}, out.Skipped)
	assert.Len(t, s.told, 2)
	require.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, "", "", nil))
	var page insights.Page
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=review", &page))
	assert.Equal(t, []string{"a", "b"}, ids(page))
	assert.Len(t, s.withdrawn, 2)
}

func TestTakeBack_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "1 day")
	assert.Equal(t, http.StatusNotFound, s.send("jordan", http.MethodPost, base+"/i1/take-back", "", "", nil))
	var out struct{ Undo *undo.Ticket }
	require.Equal(t, http.StatusOK, s.send("priya", http.MethodPost, base+"/i1/take-back", "", "", &out))
	assert.Equal(t, http.StatusNotFound, s.get("priya", "/i1", nil))
	assert.Equal(t, http.StatusNotFound, s.send("lena", http.MethodPost, base+"/i1/decision", "", `{"decision":"approve"}`, nil))
	var page insights.Page
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=everyone", &page))
	assert.Zero(t, page.All)
	require.Equal(t, http.StatusOK, s.send("priya", http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, "", "", nil))
	assert.Equal(t, http.StatusOK, s.get("lena", "/i1", nil))
	require.NoError(t, s.store.UpdateStatus(t.Context(), "i1", knowledge.StatusApproved, "lena@example.com", ""))
	assert.Equal(t, http.StatusConflict, s.send("priya", http.MethodPost, base+"/i1/take-back", "", "", nil))
}

func TestTablesPagesAndWhereItWent_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "Adding up receipts is slow. It has 41 rows today, and 17 stores.", "1 day", receipts)
	s.rows[receipts] = 19680
	var now insights.Tables
	require.Equal(t, http.StatusOK, s.get("lena", "/i1/tables", &now))
	assert.Equal(t, "exists", now.Items[0].State)
	assert.EqualValues(t, 19680, *now.Items[0].Rows)
	assert.EqualValues(t, 41, now.Different.Said)
	s.exec(`UPDATE catalog_entities SET removed_at = now() WHERE reference = $1`, receipts)
	now = insights.Tables{}
	require.Equal(t, http.StatusOK, s.get("lena", "/i1/tables", &now))
	assert.Equal(t, "deleted", now.Items[0].State)
	assert.NotNil(t, now.Items[0].DeletedAt)
	assert.Nil(t, now.Items[0].Rows)
	// Naming a table in an insight does not tell whether it is there.
	s.found("i2", "priya", "What people earn has 12 rows.", "1 day", secret)
	s.rows[secret] = 812
	now = insights.Tables{}
	require.Equal(t, http.StatusOK, s.get("priya", "/i2/tables", &now))
	assert.Equal(t, "unknown", now.Items[0].State)
	assert.Nil(t, now.Items[0].Rows)
	assert.Nil(t, now.Different)

	s.related = &knowledge.CandidateReview{
		Pages:    map[string][]knowledge.CandidatePage{"i1": {{ID: "kp1", Title: "How we count a sale", Section: "s1"}}},
		Sections: []knowledge.PageSection{{Key: "s1", PageID: "kp1", Heading: "## What counts", Text: "## What counts\n\nIt counts when it is paid."}},
	}
	var pages struct{ Items []insights.RelatedPage }
	require.Equal(t, http.StatusOK, s.get("lena", "/i1/pages", &pages))
	assert.Equal(t, "What counts", pages.Items[0].Heading)
	assert.Equal(t, "It counts when it is paid.", pages.Items[0].Text)
	assert.False(t, pages.Items[0].ChangedAt.IsZero())
	assert.Equal(t, http.StatusForbidden, s.get("priya", "/i1/pages", nil))

	// Applied to a page: whoever found it reads where, and only a reviewer
	// which change it was.
	sets := knowledge.NewPostgresChangesetStore(sharedtx.Over(s.db))
	require.NoError(t, s.store.UpdateStatus(t.Context(), "i1", knowledge.StatusApproved, "lena@example.com", "Checked."))
	require.NoError(t, sets.InsertChangeset(t.Context(), knowledge.Changeset{
		ID: "c1", TargetURN: "kp:sale", ChangeType: "update_page", PreviousValue: map[string]any{"title": "x", "version": 0},
		NewValue: map[string]any{"title": "How we count a sale", "version": 1}, SourceInsightIDs: []string{"i1"}, AppliedBy: "lena@example.com",
	}))
	require.NoError(t, s.store.MarkApplied(t.Context(), "i1", "lena@example.com", "c1"))
	var one item
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.Equal(t, insights.Applied, one.Status)
	assert.Equal(t, "How we count a sale", one.Written.Where[0].Name)
	assert.Empty(t, one.Written.Change)
	assert.Equal(t, "Checked.", one.Decision.Note)
	one = item{}
	require.Equal(t, http.StatusOK, s.get("lena", "/i1", &one))
	assert.Equal(t, "c1", one.Written.Change)
	assert.Equal(t, insights.May{Outdate: true}, one.May)

	// Undone, it waits again and says so.
	s.exec(`UPDATE knowledge_changesets SET rolled_back = true, rolled_back_by = 'alex@example.com', rolled_back_at = now(), rolled_back_reason = 'Only one region.' WHERE id = 'c1'`)
	_, err := s.store.ReturnToReview(t.Context(), "i1", "alex@example.com", "c1")
	require.NoError(t, err)
	one = item{}
	require.Equal(t, http.StatusOK, s.get("lena", "/i1", &one))
	assert.True(t, one.CameBack)
	assert.Equal(t, insights.Waiting, one.Status)
	assert.Equal(t, "Only one region.", one.Written.Undone.Reason)
	var page insights.Page
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=review&f.came_back=yes", &page))
	assert.Equal(t, 1, page.Total)
}

// Several insights decided on as they were read (#3584): one that changed
// since, or at the same moment, is named and left as it is, and the others go
// through.
func TestBulkDecidesOnWhatWasRead_RealDB(t *testing.T) {
	s := open(t)
	versions := map[string]string{}
	for _, id := range []string{"a", "b"} {
		s.found(id, "priya", "Insight "+id+" is long enough."+strings.Repeat(" It says é more.", 60), "1 day")
		var one item
		require.Equal(t, http.StatusOK, s.get("lena", "/"+id, &one))
		versions[id] = one.Version
		kept, err := s.store.Get(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, one.Version, kept.Version, "an assistant and the page read the same version")
	}
	var page insights.Page
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=review", &page))
	require.Len(t, page.Items, 2)
	for _, row := range page.Items {
		assert.Equal(t, versions[row.ID], row.Version, "a list reads the version of the whole text")
	}
	said, err := json.Marshal(versions)
	require.NoError(t, err)
	bulk := `{"action":"approve","ids":["a","b"],"versions":` + string(said) + `}`
	var out bulkroute.Result
	require.NoError(t, testdb.Meanwhile(t, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE memory_records SET content = 'Insight b says something else.', updated_at = NOW() WHERE id = 'b'`)
		return err
	}, func() error {
		if code := s.send("lena", http.MethodPost, base+"/bulk", "", bulk, &out); code != http.StatusOK {
			return fmt.Errorf("status %d", code)
		}
		return nil
	}))
	assert.Equal(t, []string{"a"}, out.Applied)
	require.Len(t, out.Skipped, 1)
	assert.Equal(t, "b", out.Skipped[0].ID)
	assert.Contains(t, out.Skipped[0].Reason, "since you opened it.")

	var refused problem
	assert.Equal(t, http.StatusConflict, s.send("lena", http.MethodPost, base+"/b/decision", versions["b"], `{"decision":"approve"}`, &refused))
	assert.Contains(t, refused.Type, "changed-since")
	var one item
	require.Equal(t, http.StatusOK, s.get("lena", "/b", &one))
	assert.Equal(t, insights.Waiting, one.Status)
	assert.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, base+"/bulk", "", `{"action":"approve","ids":["b"]}`, &out), "a client that does not say decides as before")
	assert.Equal(t, []string{"b"}, out.Applied)
}

// What replaced an insight is named to who may open it.
func TestReplacedByAnotherInsight_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "3 days")
	s.found("i2", "jordan", "The amount includes tax since May.", "1 day")
	s.exec(`UPDATE memory_records SET status = 'superseded', metadata = metadata || '{"insight_status":"superseded","superseded_by":"i2"}' WHERE id = 'i1'`)
	var one item
	require.Equal(t, http.StatusOK, s.get("lena", "/i1", &one))
	assert.Equal(t, &insights.Replacement{Reference: "mcp:insight:i2", Kind: "insight", Name: "The amount includes tax since May"}, one.ReplacedBy)
	one = item{}
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.Equal(t, &insights.Replacement{}, one.ReplacedBy, "it waits, and is of somebody else")
}

// An identity without an address found nothing, also not what was kept without
// one.
func TestWithoutAnAddress_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "3 days")
	s.exec(`UPDATE memory_records SET created_by = '' WHERE id = 'i1'`)
	ask := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, base+path, http.NoBody)
		r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: "key"}))
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, r)
		return w
	}
	assert.Equal(t, http.StatusNotFound, ask("/i1").Code)
	assert.NotContains(t, ask("/list").Body.String(), "before tax")
}
