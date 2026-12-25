//go:build integration

package platformfeedbackapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

type rig struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	steps *undo.Steps
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t)
	r := &rig{t: t, db: db, mux: http.NewServeMux(), steps: undo.New(db)}
	Register(r.mux, func(h http.Handler) http.Handler { return h }, &Config{
		DB: db, Trail: adminchange.Trail{Steps: r.steps, DB: db}, Version: "v1.200.0",
		Admin: func(*http.Request) string { return "dana@example.com" },
		Settings: func(context.Context) platformfeedback.Settings {
			return platformfeedback.Settings{Enabled: true, Recipients: notification.Routing{Channels: []string{"platform-team"}}}
		},
		PersonaTitle: func(name string) string { return map[string]string{"store": "Store manager"}[name] },
	})
	return r
}

func (r *rig) exec(q string, args ...any) {
	r.t.Helper()
	_, err := r.db.ExecContext(r.t.Context(), q, args...)
	require.NoError(r.t, err, q)
}

func (r *rig) ask(method, path, body string, into any) int {
	r.t.Helper()
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, httptest.NewRequestWithContext(r.t.Context(), method, "/api/v1/admin/platform-feedback"+path, strings.NewReader(body)))
	if into != nil {
		require.Equal(r.t, http.StatusOK, w.Code, w.Body.String())
		require.NoError(r.t, json.Unmarshal(w.Body.Bytes(), into))
	}
	return w.Code
}

func (r *rig) post(id, kind, tool, status string, reports int, persona string) {
	r.exec(`INSERT INTO platform_feedback (id, kind, trying_to, blocked_by, observed, proposal, benefit, benefit_kind, tool, status, report_count)
		VALUES ($1, $2, 'Export ' || $1, 'It stopped at 100,000 rows', 'Seen', 'Proposed', 'Less', 'fewer_calls', $3, $4, $5)`, id, kind, tool, status, reports)
	r.exec(`INSERT INTO platform_feedback_reports (feedback_id, persona, session_id, calls, reported_at)
		SELECT $1, $2, 's' || n % 2, ARRAY['mcp:call:ev' || n], NOW() - make_interval(hours => n) FROM generate_series(1, $3::int) n`, id, persona, reports)
}

func (r *rig) sent(post, channel, recipient, status, more string) {
	r.exec(`INSERT INTO notifications (recipient, category, channel, status, attempts, last_error, payload)
		VALUES ($1, 'channel', NULLIF($2, ''), $3, 5, 'Slack answered: channel_not_found', jsonb_build_object('document', jsonb_build_object('key', 'platform_feedback:' || $4::text)))`,
		recipient, channel, status, post+more)
}

func ids(posts []Post) string {
	out := []string{}
	for _, p := range posts {
		out = append(out, p.ID)
	}
	return strings.Join(out, " ")
}

func TestPosts_RealDB(t *testing.T) {
	r := newRig(t)
	r.post("b1", "blocked", "trino_export", "open", 14, "analyst")
	r.post("b2", "blocked", "", "open", 3, "store+analyst")
	r.post("b3", "blocked", "trino_query", "planned", 1, "")
	r.post("i1", "improvement", "save_asset", "open", 5, "store")
	r.exec(`INSERT INTO notification_channels (name, kind) VALUES ('platform-team', 'slack')`)
	r.sent("b1", "platform-team", "", "failed", "")
	r.sent("b1", "", "dana@example.com", "inbox", "")
	r.sent("b2", "platform-team", "", "failed", "")
	r.sent("b2", "platform-team", "", "sent", ":resend:1")
	r.sent("i1", "old-channel", "", "pending", "")
	r.exec(`INSERT INTO platform_feedback_refusals (reason) VALUES ('closed'), ('closed'), ('limit')`)

	var got Posts
	r.ask("GET", "/posts/list?f.kind=blocked", "", &got)
	assert.Equal(t, "b1 b2 b3", ids(got.Items), "the most reported first")
	assert.Equal(t, "failed", got.Items[0].Delivery)
	assert.Equal(t, "sent", got.Items[1].Delivery, "it was made since")
	assert.Equal(t, []string{"analyst", "store"}, got.Items[1].PersonaNames)
	assert.Equal(t, "none", got.Items[2].Delivery)
	for _, v := range got.Filters["persona"] {
		if v.Value == "store" {
			assert.Equal(t, "Store manager", v.Label)
		}
	}
	for query, want := range map[string]string{
		"f.st=open&f.kind=blocked": "b1 b2", "f.del=failed": "b1", "f.del=waiting": "i1", "f.persona=store": "i1 b2", "f.tool=": "b2", "q=trino_exp": "b1",
		"f.bk=fewer_calls&sort=cnt": "b3 b2 i1 b1", "sort=tool&f.kind=blocked": "b1 b3 b2", "sort=-personas&f.kind=blocked": "b2 b1 b3",
	} {
		got = Posts{}
		r.ask("GET", "/posts/list?"+query, "", &got)
		assert.Equal(t, want, ids(got.Items), query)
	}
	for _, sort := range posts.Fields().Sorts {
		assert.Equal(t, 200, r.ask("GET", "/posts/list?sort=-"+sort, "", nil), sort)
	}
	assert.Equal(t, 400, r.ask("GET", "/posts/list?sort=who", "", nil))

	var week Week
	r.ask("GET", "/week", "", &week)
	assert.Equal(t, Week{
		Enabled: true, Recorded: true, Open: ByKind{2, 1}, Undelivered: ByKind{1, 0}, Reports: ByKind{18, 5}, NotAccepted: 3,
		Reasons: []Reason{{"closed", "The same thing is already shipped or declined", 2}, {"limit", "The limit of reports was reached", 1}},
	}, week)

	var page Page
	r.ask("GET", "/b2/page?f.kind=blocked&f.st=open", "", &page)
	assert.Equal(t, "b2", page.ID)
	assert.Equal(t, 2, page.Place.Position)
	assert.Equal(t, "b1", page.Place.Previous)
	assert.True(t, page.HasChannels)
	require.Len(t, page.Channels, 1)
	assert.Equal(t, "sent", page.Channels[0].Status)
	assert.Empty(t, page.Channels[0].Error)
	page = Page{}
	r.ask("GET", "/b1/page", "", &page)
	assert.Equal(t, "slack", page.Channels[0].Kind)
	assert.Equal(t, "Slack answered: channel_not_found", page.Channels[0].Error)
	assert.True(t, page.Channels[0].CanResend)
	require.Len(t, page.People, 1)
	assert.Equal(t, "dana@example.com", page.People[0].Person)
	assert.Equal(t, "inbox", page.People[0].Status)
	page = Page{}
	r.ask("GET", "/i1/page", "", &page)
	assert.Equal(t, "waiting", page.Channels[0].Status)
	assert.False(t, page.Channels[0].CanResend, "the settings do not name it any more")
	assert.Equal(t, 404, r.ask("GET", "/nothing/page", "", nil))

	var reports Reports
	r.ask("GET", "/b1/reports?per_page=5&page=3", "", &reports)
	assert.Equal(t, 14, reports.Total)
	require.Len(t, reports.Items, 4)
	assert.Equal(t, []string{"mcp:call:ev14"}, reports.Items[3].Calls)
	assert.Equal(t, []string{"analyst", "analyst"}, []string{reports.Items[3].Persona, reports.Items[3].PersonaTitle}, "a persona that is gone keeps its name")
	r.ask("GET", "/b2/reports", "", &reports)
	assert.Equal(t, []string{"store+analyst", "Store manager, analyst"}, []string{reports.Items[0].Persona, reports.Items[0].PersonaTitle})
	r.ask("GET", "/b3/reports", "", &reports)
	assert.Equal(t, "Unknown", reports.Items[0].PersonaTitle)
	assert.Equal(t, 404, r.ask("GET", "/nothing/reports", "", nil))
}

func TestMark_RealDB(t *testing.T) {
	r := newRig(t)
	r.post("b1", "blocked", "", "open", 3, "analyst")
	r.post("b2", "blocked", "", "planned", 2, "analyst")
	r.exec(`UPDATE platform_feedback SET status = 'declined', status_reason = 'Too rare', status_changed_by = 'ben@example.com', status_changed_at = NOW() - INTERVAL '1 day' WHERE id = 'b2'`)
	mark := func(body string) (out Changed) { r.ask("POST", "/posts/bulk", body, &out); return out }

	got := mark(`{"action":"done","ids":["b1","b2","b9","b1"],"args":{"release":"v1.199.0"}}`)
	assert.Equal(t, []string{"b1", "b2"}, got.Applied)
	assert.Equal(t, "There is no such post.", got.Skipped[0].Reason)
	require.Len(t, got.Posts, 2)
	assert.Equal(t, "v1.199.0", got.Posts[0].StatusRelease)
	assert.Empty(t, got.Posts[1].StatusReason)
	assert.Equal(t, "dana@example.com", got.Posts[0].StatusChangedBy)
	require.NotNil(t, got.Undo)
	require.NoError(t, undotest.Take(r.steps, got.Undo.ID, "dana@example.com"))
	var list Posts
	r.ask("GET", "/posts/list", "", &list)
	assert.Equal(t, "open", list.Items[0].Status)
	assert.Nil(t, list.Items[0].StatusChangedAt)
	assert.Equal(t, "Too rare", list.Items[1].StatusReason, "each has what it had")
	assert.Equal(t, "ben@example.com", list.Items[1].StatusChangedBy)

	assert.Equal(t, "It is open already.", mark(`{"action":"open","ids":["b1"]}`).Skipped[0].Reason)
	first := mark(`{"action":"planned","ids":["b1","b2"]}`)
	mark(`{"action":"declined","ids":["b2"],"args":{"reason":"It is a setting."}}`)
	require.ErrorIs(t, undotest.Take(r.steps, first.Undo.ID, "dana@example.com"), undo.ErrChanged)
	list = Posts{}
	r.ask("GET", "/posts/list?f.st=planned", "", &list)
	assert.Equal(t, "b1", ids(list.Items), "none is taken back when one was changed since")

	for _, body := range []string{
		`{"action":"done","ids":["b1"]}`, `{"action":"declined","ids":["b1"],"args":{"reason":" "}}`, `{"action":"gone","ids":["b1"]}`, `{"action":"open"}`, `x`,
		fmt.Sprintf(`{"action":"done","ids":["b1"],"args":{"release":%q}}`, strings.Repeat("v", 101)),
	} {
		assert.Equal(t, 400, r.ask("POST", "/posts/bulk", body, nil), body)
	}
	assert.Equal(t, "v"+strings.Repeat("é", 99), mark(fmt.Sprintf(`{"action":"done","ids":["b1"],"args":{"release":%q}}`, "v"+strings.Repeat("é", 99))).Posts[0].StatusRelease)
}

func TestReleasesAndTask_RealDB(t *testing.T) {
	r := newRig(t)
	r.post("b1", "blocked", "", "open", 1, "analyst")
	r.exec(`UPDATE platform_feedback SET status_release = 'v1.196.0'`)
	for _, v := range []string{"1.200.0", "v1.99.0", "1.200.0", "dev"} {
		require.NoError(t, Ran(t.Context(), r.db, v))
	}
	var got []Release
	r.ask("GET", "/releases", "", &got)
	require.Len(t, got, 3)
	assert.Equal(t, "v1.200.0", got[0].Version)
	assert.True(t, got[0].Current)
	assert.NotNil(t, got[0].Since)
	assert.Equal(t, "v1.196.0", got[1].Version)
	assert.Nil(t, got[1].Since)
	assert.Equal(t, "v1.99.0", got[2].Version)

	r.exec(`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Web', 'dana@example.com')`)
	r.exec(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ('kp1', 'p1', 'work_item', 4), ('kp2', 'p1', 'epic', 5)`)
	var post Post
	r.ask("PUT", "/b1/task", `{"task":"kp1"}`, &post)
	assert.Equal(t, "kp1", post.Task)
	assert.Equal(t, 404, r.ask("PUT", "/b1/task", `{"task":"kp2"}`, nil), "an epic is no task")
	assert.Equal(t, 404, r.ask("PUT", "/b9/task", `{"task":"kp1"}`, nil))
	assert.Equal(t, 400, r.ask("PUT", "/b1/task", `x`, nil))
	post = Post{}
	r.ask("PUT", "/b1/task", `{"task":""}`, &post)
	assert.Empty(t, post.Task)
}

func TestAsked_RealDB(t *testing.T) {
	r := newRig(t)
	r.post("b1", "blocked", "", "open", 5, "analyst")
	r.exec(`INSERT INTO platform_feedback_reports (feedback_id, persona, reported_at) VALUES ('b1', 'analyst', NOW() - INTERVAL '9 days'), ('b1', 'quiet', NOW() - INTERVAL '1 day')`)
	add := func(n int, persona, label, ago string) {
		r.exec(`INSERT INTO audit_logs (success, id, timestamp, tool_name, persona, feedback_prompt) SELECT TRUE, replace(gen_random_uuid()::text, '-', ''), NOW() - $4::interval, 'trino_query', $2, $3 FROM generate_series(1, $1::int)`, n, persona, label, ago)
	}
	add(6, "analyst", "refusal", "1 day")
	add(3, "analyst", "pattern:paging", "2 days")
	add(2, "store", "gate", "1 day")
	add(1, "", "missing", "1 day")
	add(7, "analyst", "query_corrected", "1 day")
	add(4, "analyst", "refusal", "10 days")

	var got AskedList
	r.ask("GET", "/asked/list", "", &got)
	assert.Equal(t, Sums{Asked: 12, Reports: 6}, got.Sums)
	assert.Nil(t, got.Before, "the log does not reach back 14 days")
	require.Len(t, got.Items, 4)
	assert.Equal(t, Asked{Persona: "analyst", Title: "analyst", Refusal: 6, Pattern: 3, All: 9, Reports: 5, Per100: new(56)}, got.Items[0])
	assert.Equal(t, "Store manager", got.Items[1].Title)
	assert.Equal(t, "Unknown", got.Items[2].Title)
	assert.Nil(t, got.Items[3].Per100, "it was not asked")

	add(1, "store", "gate", "15 days")
	got = AskedList{}
	r.ask("GET", "/asked/list?q=store&sort=-gate", "", &got)
	assert.Len(t, got.Items, 1)
	assert.Equal(t, &Sums{Asked: 4, Reports: 1}, got.Before)
	assert.Equal(t, 400, r.ask("GET", "/asked/list?days=8", "", nil))
	assert.Equal(t, 400, r.ask("GET", "/asked/list?sort=who", "", nil))
	var week Week
	r.ask("GET", "/week", "", &week)
	assert.Equal(t, 12, week.Asked)

	require.NoError(t, r.db.Close())
	for _, path := range []string{"/asked/list", "/week", "/posts/list", "/releases", "/b1/page", "/b1/reports"} {
		assert.Equal(t, 500, r.ask("GET", path, "", nil), path)
	}
	assert.Equal(t, 500, r.ask("POST", "/posts/bulk", `{"action":"open","ids":["b1"]}`, nil))
	assert.Equal(t, 500, r.ask("PUT", "/b1/task", `{"task":""}`, nil))
}
