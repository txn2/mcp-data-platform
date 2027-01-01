//go:build integration

package notifyhttp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

type listFixture struct {
	db  *sql.DB
	mux *http.ServeMux
	ids []int64
	// planned is how far ahead something of everybody's is planned.
	planned string
}

func newListFixture(t *testing.T) *listFixture {
	t.Helper()
	f := &listFixture{db: testdb.New(t), mux: http.NewServeMux()}
	exec := func(q string, args ...any) {
		_, err := f.db.Exec(q, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO users (email, first_name, last_name) VALUES ('sam@example.com', 'Samuel', 'Ortiz')`)
	exec(`INSERT INTO portal_threads (id, kind, target_type, author_id, author_email) VALUES ('th-1', 'question', 'standalone', 'sam', 'sam@example.com')`)
	exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body) VALUES ('ev-1', 'th-1', 'comment', 'sam', 'sam@example.com', 'x')`)
	add := func(to, category, channel, payload string, minutes int) {
		var id int64
		require.NoError(t, f.db.QueryRow(`INSERT INTO notifications (recipient, category, channel, payload, visible_at, status)
			VALUES ($1, $2, NULLIF($3, ''), $4::jsonb, NOW() - make_interval(mins => $5), 'inbox') RETURNING id`, to, category, channel, payload, minutes).Scan(&id))
		f.ids = append(f.ids, id)
	}
	add("ann@example.com", "share", "", `{"kind":"asset","actor":"sam@example.com","item_title":"Returns by region","persona":"Analyst"}`, 5)
	add("ann@example.com", "mention", "", `{"kind":"mention","actor":"sam@example.com","item_title":"Totals","message":"is a gift card a sale?","event_id":"ev-1"}`, 6)
	add("ann@example.com", "channel", "store-news", `{"kind":"channel","item_title":"","document":{"title":"Slow on Sunday","body":"We move 50% of it"}}`, 7)
	add("ann@example.com", "share", "", `{"kind":"asset","item_title":"Not there yet"}`, -30)
	add("ben@example.com", "share", "", `{"kind":"asset","item_title":"Salaries"}`, 1)

	steps := undo.New(f.db)
	who := func(r *http.Request) string { return r.Header.Get("X-User") }
	wrap := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			feedback := r.Header.Get("X-Less") == ""
			perms := persona.PortalAccess{Feedback: &feedback}
			h.ServeHTTP(w, r.WithContext(portalperm.WithAccess(r.Context(), perms)))
		})
	}
	(&ListAPI{DB: f.db, Steps: steps, UserEmail: who, Retention: 90 * 24 * time.Hour}).Mount(f.mux, wrap)
	(&MyTimeline{DB: f.db, UserEmail: who, NextDay: func(context.Context, string) (string, error) { return f.planned, nil }}).Mount(f.mux, wrap)
	steps.Mount(f.mux, undo.Portal{SignedIn: wrap, Gate: undotest.Open, Who: who})
	return f
}

func (f *listFixture) send(t *testing.T, method, user, path string, body, into any, header ...string) int {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	r := httptest.NewRequestWithContext(context.Background(), method, path, bytes.NewReader(raw))
	r.Header.Set("X-User", user)
	for _, h := range header {
		r.Header.Set(h, "1")
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if into != nil && w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

const listPath = "/api/v1/portal/notifications/list"

func TestNotificationsList_RealDB(t *testing.T) {
	f := newListFixture(t)
	var p ListPage
	require.Equal(t, 200, f.send(t, http.MethodGet, "ann@example.com", listPath, nil, &p))
	require.Len(t, p.Items, 3, "one that is not shown yet, and another person's, are not here")
	assert.Equal(t, 90, p.RetentionDays)
	assert.Equal(t, "Analyst", p.Items[0].Persona)
	assert.Equal(t, "th-1", p.Items[1].ThreadID)
	assert.Equal(t, "store-news", p.Items[2].Channel)
	assert.Equal(t, []listquery.Value{{Value: "channel", Count: 1}, {Value: "mention", Count: 1}, {Value: "share", Count: 1}}, p.Filters["category"])
	for q, want := range map[string]int{"gift+card": 1, "samuel": 2, "example.com": 0, "mentioned+you": 1, "50%25": 1, "store-news": 1, "salaries": 0, "yet": 0} {
		require.Equal(t, 200, f.send(t, http.MethodGet, "ann@example.com", listPath+"?q="+q, nil, &p), q)
		assert.Equal(t, want, p.Total, q)
	}
	require.Equal(t, 200, f.send(t, http.MethodGet, "ann@example.com", listPath, nil, &p, "X-Less"))
	assert.Equal(t, 2, p.All, "without the Feedback area the mention is neither shown nor counted")
	assert.Equal(t, 400, f.send(t, http.MethodGet, "ann@example.com", listPath+"?f.unread=no", nil, nil))
	assert.Equal(t, 401, f.send(t, http.MethodGet, "", listPath, nil, nil))
}

func TestNotificationsMarking_RealDB(t *testing.T) {
	f := newListFixture(t)
	unread := func() int {
		var n int
		require.NoError(t, f.db.QueryRow(`SELECT count(*) FROM notifications WHERE read_at IS NULL`).Scan(&n))
		return n
	}
	_, err := f.db.Exec(`UPDATE notifications SET read_at = NOW() - INTERVAL '1 hour' WHERE id = ANY(ARRAY[$1::bigint, $2::bigint])`, f.ids[0], f.ids[4])
	require.NoError(t, err)
	require.Equal(t, 3, unread())

	var all ReadAllResponse
	require.Equal(t, 200, f.send(t, http.MethodPost, "ann@example.com", "/api/v1/portal/notifications/read-all", nil, &all))
	assert.Equal(t, int64(2), all.Marked)
	require.Equal(t, 1, unread(), "the one not shown yet stays unread")
	require.NotNil(t, all.Undo)
	assert.Equal(t, 404, f.send(t, http.MethodPost, "ben@example.com", "/api/v1/portal/undo/"+all.Undo.ID, nil, nil))
	require.Equal(t, 200, f.send(t, http.MethodPost, "ann@example.com", "/api/v1/portal/undo/"+all.Undo.ID, nil, nil))
	assert.Equal(t, 3, unread(), "the one read before stays read")

	var one MarkReadResponse
	require.Equal(t, 200, f.send(t, http.MethodPost, "ann@example.com", "/api/v1/portal/notifications/unread", MarkUnreadRequest{IDs: []int64{f.ids[0], f.ids[4]}}, &one))
	assert.Equal(t, int64(1), one.Marked, "another person's row stays as it is")
	assert.Equal(t, 400, f.send(t, http.MethodPost, "ann@example.com", "/api/v1/portal/notifications/unread", MarkUnreadRequest{}, nil))
}

// TestSearchFindsEverySentence_RealDB: a row is found by each word of the
// sentence the Inbox shows, whatever its kind, and by the sentence it was told
// in before #3531, because older rows and emails stay.
func TestSearchFindsEverySentence_RealDB(t *testing.T) {
	f := newListFixture(t)
	const who, title = "cara@example.com", "Weekly totals"
	about := func(kind, status string) notification.Payload {
		return notification.Payload{Kind: kind, Status: status, Actor: "sam@example.com", ItemTitle: title}
	}
	with := func(p notification.Payload, change func(*notification.Payload)) notification.Payload {
		change(&p)
		return p
	}
	connection := func(change func(*notification.ConnectionAuth)) notification.Payload {
		c := &notification.ConnectionAuth{Kind: "trino", Name: "warehouse"}
		change(c)
		return with(about("connection_auth", ""), func(p *notification.Payload) { p.Connection = c })
	}
	cases := []struct {
		p      notification.Payload
		before string
	}{
		{about("asset", ""), "shared the asset with you"},
		{about("collection", ""), "shared"},
		{about("prompt", ""), "shared"},
		{about("resource", ""), "shared the file"},
		{about("site", ""), "shared the site"},
		{about("comment", ""), "commented on"},
		{about("feedback", ""), "left feedback on"},
		{about("mention", ""), "mentioned you on"},
		{about("feedback_received", ""), "your feedback was received"},
		{with(about("thread_status", "resolved"), func(p *notification.Payload) { p.Yours = true }), "resolved your feedback on"},
		{about("thread_status", "open"), "reopened the feedback"},
		{about("thread_status", "wont_fix"), "marked won't fix"},
		{about("thread_status", "answered"), "marked answered"},
		{about("thread_status", "acknowledged"), "marked acknowledged"},
		{about("thread_status", "moved"), "changed the status of"},
		{about("validation_request", ""), "asks you to validate your feedback"},
		{about("validation_answer", "validated"), ""},
		{about("validation_answer", "disputed"), ""},
		{about("approval_request", ""), "asked for approval of"},
		{about("request_handed", ""), ""},
		{about("request_reminder", ""), ""},
		{about("approval_decision", "approved"), "decided your request for approval of"},
		{about("approval_decision", "denied"), "decided"},
		{about("approval_decision", "expired"), "decided"},
		{about("approval_decision", "other"), "decided"},
		{with(about("approval_queue", ""), func(p *notification.Payload) { p.Review = &notification.ReviewQueue{Pending: 3} }), "3 waiting for a decision in approvals"},
		{about("access_request", ""), "asked for access to"},
		{with(about("access_request", ""), func(p *notification.Payload) { p.Access = "editor" }), "asked for access to"},
		{about("access_decision", "approved"), "answered your request for access to"},
		{about("access_decision", "declined"), "answered"},
		{about("access_decision", "pending"), "answered"},
		{about("access_decision", "other"), "answered"},
		{with(about("review_queue", ""), func(p *notification.Payload) { p.Review = &notification.ReviewQueue{Pending: 1} }), "waiting for review"},
		{about("insight_decision", "approved"), ""},
		{about("insight_decision", "declined"), ""},
		{about("insight_decision", "superseded"), ""},
		{about("verification_expiring", ""), "the verification of expires soon"},
		{about("asset_gone", ""), ""},
		{about("address_added", ""), "address was added"},
		{with(about("vendor_library_untrusted", ""), func(p *notification.Payload) { p.Message = "Nightly, Weekly" }), "the catalog is no longer trusted"},
		{about("script_run", ""), "automation failed"},
		{with(about("script_run", ""), func(p *notification.Payload) { p.Repeats = 3 }), "failed"},
		{with(about("script_run", ""), func(p *notification.Payload) { p.Cause = "refused" }), "failed"},
		{with(about("script_run", ""), func(p *notification.Payload) { p.Recovery = &notification.ScriptRecovery{FailedRuns: 2} }), "recovered"},
		{connection(func(*notification.ConnectionAuth) {}), "needs to be reauthorized"},
		{connection(func(c *notification.ConnectionAuth) { c.EndsAt = time.Now().AddDate(0, 0, 3) }), ""},
		{connection(func(c *notification.ConnectionAuth) { c.Escalated = true }), "still unauthorized"},
		{connection(func(c *notification.ConnectionAuth) { c.SignedAssertion = true }), "cannot get an access token"},
		{with(about("message", ""), func(p *notification.Payload) { p.People = &notification.PeopleMessage{SenderName: "Samuel Ortiz"} }), "sent you"},
		{about("chat", ""), ""},
		{with(about("chat", ""), func(p *notification.Payload) { p.Chat = &notification.ChatNews{Messages: 1, Named: true} }), ""},
		{with(about("chat", ""), func(p *notification.Payload) {
			p.ItemTitle, p.Chat = "", &notification.ChatNews{Messages: 2, People: 2}
		}), ""},
		{with(about("chat", ""), func(p *notification.Payload) {
			p.ItemTitle, p.Chat = "", &notification.ChatNews{Messages: 2, People: 3}
		}), ""},
		{with(about("chat", ""), func(p *notification.Payload) {
			p.ItemTitle, p.Chat = "", &notification.ChatNews{Messages: 2, People: 3, Named: true}
		}), ""},
		{with(about("budget", ""), func(p *notification.Payload) {
			p.Budget = &notification.BudgetMark{Percent: 80, Of: "hours", Used: "32h", Budget: "40h", Reference: "WEB-12"}
		}), "hours budget"},
		{with(about("budget", ""), func(p *notification.Payload) {
			p.About, p.Budget = &notification.About{Kind: "epic"}, &notification.BudgetMark{Percent: 80, Of: "hours", Used: "32h", Budget: "40h"}
		}), "the epic"},
		{with(about("budget", ""), func(p *notification.Payload) {
			p.Budget = &notification.BudgetMark{Percent: 100, Of: "answers", Goal: true, Used: "500", Budget: "500"}
		}), "reached 100% of its goal"},
		{with(about("assigned", ""), func(p *notification.Payload) {
			p.Assigned = &notification.AssignedWork{Items: []string{"kp1"}, Reference: "WEB-12", Projects: []string{"p1"}, Project: "Harbor Street"}
		}), "WEB-12 Harbor Street"},
		{with(about("assigned", ""), func(p *notification.Payload) {
			p.ItemTitle, p.Assigned = "", &notification.AssignedWork{Items: []string{"kp1", "kp2"}, Projects: []string{"p1"}, Project: "Harbor Street"}
		}), "2 work items Harbor Street"},
		{with(about("alert", ""), func(p *notification.Payload) { p.Document = &notification.Document{Title: "Storage is almost full"} }), ""},
		{with(about("channel", ""), func(p *notification.Payload) { p.Document = &notification.Document{Title: "Slow on Sunday"} }), ""},
	}

	declared, err := os.ReadFile("../../../pkg/notification/notification.go")
	require.NoError(t, err)
	tried := map[string]bool{}
	for _, c := range cases {
		tried[c.p.Kind] = true
	}
	for _, m := range regexp.MustCompile(`(?m)^\tKind\w+ += "(\w+)"`).FindAllStringSubmatch(string(declared), -1) {
		assert.True(t, tried[m[1]], "the kind %s has no case here", m[1])
	}

	// A day of another year is written with its year.
	day := regexp.MustCompile(`before \w+ \d+(, \d+)?`)
	for _, c := range cases {
		category, _ := notification.KindCategory(c.p.Kind)
		raw, err := json.Marshal(c.p)
		require.NoError(t, err)
		_, err = f.db.Exec(`DELETE FROM notifications WHERE recipient = $1`, who)
		require.NoError(t, err)
		_, err = f.db.Exec(`INSERT INTO notifications (recipient, category, payload, visible_at, status) VALUES ($1, $2, $3::jsonb, NOW(), 'inbox')`, who, category, raw)
		require.NoError(t, err)

		now := notifyrender.Subject(notification.Notification{Recipient: who, Category: category, Payload: c.p})
		for _, q := range []string{strings.NewReplacer("“", "", "”", "", `"`, "").Replace(day.ReplaceAllString(now, "before")), c.before} {
			var p ListPage
			require.Equal(t, 200, f.send(t, http.MethodGet, who, listPath+"?q="+url.QueryEscape(q), nil, &p), q)
			assert.Equal(t, 1, p.Total, "%s %s: %q", c.p.Kind, c.p.Status, q)
		}
	}
}

// TestWorkInAProjectSomebodyLeftIsNotTold_RealDB (#3756): the title of an item that
// was assigned to a person is not in the Inbox, its count or its search once they do
// not open the project.
func TestWorkInAProjectSomebodyLeftIsNotTold_RealDB(t *testing.T) {
	f := newListFixture(t)
	in := knowledgepage.ProjectAccess{Projects: []string{"p1"}}
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess { return in })
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by, work_key) VALUES ('p1', 'Stores', 'x', 'STO'), ('p2', 'Other', 'x', 'OTH')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id, work_kind) VALUES ('kp1', 'kp1', 'Order the tills', '', 'p1', 'work_item')`,
		`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ('kp1', 'p1', 'work_item', 12)`,
		`INSERT INTO notifications (recipient, category, payload, visible_at, status) VALUES ('eve@example.com', 'assigned',
			'{"kind":"assigned","item_id":"kp1","item_title":"Order the tills","actor":"dana@example.com","assigned":{"items":["kp1"],"projects":["p1"],"project":"Stores","reference":"STO-12"}}', NOW(), 'inbox')`,
	} {
		_, err := f.db.Exec(q)
		require.NoError(t, err)
	}
	shown := func() (n int, body string) {
		var p ListPage
		require.Equal(t, 200, f.send(t, http.MethodGet, "eve@example.com", listPath+"?q=tills", nil, &p))
		raw, err := json.Marshal(p)
		require.NoError(t, err)
		return p.Total, string(raw)
	}
	n, body := shown()
	assert.Equal(t, 1, n)
	assert.Contains(t, body, "dana@example.com assigned “Order the tills” to you")
	assert.Contains(t, body, "STO-12 in Stores")
	in = knowledgepage.ProjectAccess{Projects: []string{"p2"}}
	n, body = shown()
	assert.Zero(t, n)
	assert.NotContains(t, body, "tills to you")
	assert.NotContains(t, body, "STO-12")
}

// TestABudgetSomebodyMayNotReadIsNotTold_RealDB (#3738): its figures are not in
// the Inbox, its count or its search for a person who does not open the item now,
// or who may not read what is compared, whatever they could when it was written.
func TestABudgetSomebodyMayNotReadIsNotTold_RealDB(t *testing.T) {
	f := newListFixture(t)
	in := knowledgepage.ProjectAccess{}
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess { return in })
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	exec := func(q string, args ...any) {
		_, err := f.db.Exec(q, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO projects (id, name, created_by, work_key) VALUES ('p1', 'Stores', 'x', 'STO')`)
	exec(`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id, work_kind) VALUES ('kp1', 'kp1', 'Order the tills', '', 'p1', 'work_item')`)
	exec(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ('kp1', 'p1', 'work_item', 12)`)
	exec(`INSERT INTO attribute_groups (id, key, label, kinds) VALUES ('g1', 'planning', 'Planning', '{project,work_item}')`)
	exec(`INSERT INTO attributes (id, group_id, key, label, type, visibility) VALUES ('hours', 'g1', 'hours', 'Hours', 'duration', 'readers'), ('estimate', 'g1', 'estimate', 'Estimate', 'duration', 'readers')`)
	for _, about := range [][]string{{"work_item", "kp1"}, {"project", "p1"}} {
		exec(`INSERT INTO notifications (recipient, category, payload, visible_at, status) VALUES ('eve@example.com', 'budget', jsonb_build_object('kind', 'budget', 'item_title', 'Order the tills',
			'about', jsonb_build_object('kind', $1::text, 'id', $2::text),
			'budget', '{"percent":80,"of":"hours","used":"32h","budget":"40h","reference":"STO-12","log_id":"g2","field_id":"hours","attribute_id":"estimate"}'::jsonb), NOW(), 'inbox')`, about[0], about[1])
	}
	seen := func(why string, want int) {
		t.Helper()
		var p ListPage
		for _, path := range []string{listPath, listPath + "?q=hours+budget", listPath + "?f.category=budget"} {
			require.Equal(t, 200, f.send(t, http.MethodGet, "eve@example.com", path, nil, &p))
			assert.Equal(t, []int{want, want}, []int{p.Total, len(p.Items)}, "%s: %s", why, path)
		}
		n, err := notifyqueue.NewPostgresStore(f.db).Count(context.Background(), notification.HistoryFilter{Recipient: "eve@example.com", Unread: true, Inbox: true, Opened: true})
		require.NoError(t, err)
		assert.Equal(t, want, n, why)
	}
	seen("she opens no project", 0)
	in.Projects = []string{"p1"}
	seen("a Member reads both", 2)
	for _, attr := range []string{"hours", "estimate"} {
		exec(`UPDATE attributes SET visibility = 'managers' WHERE id = $1`, attr)
		in.Leads = nil
		seen(attr+" is for Leads", 0)
		in.Leads = []string{"p1"}
		seen("a Lead reads "+attr, 2)
		exec(`UPDATE attributes SET visibility = 'readers' WHERE id = $1`, attr)
	}
	in.Projects, in.Leads = []string{"p2"}, []string{"p1"}
	seen("a team she was taken off", 0)
	in.Projects = []string{"p1"}
	exec(`DELETE FROM project_work`)
	seen("the work item is gone, the project is not", 1)
	exec(`DELETE FROM attributes WHERE id = 'estimate'`)
	seen("nobody can say who reads what is gone", 0)
	in = knowledgepage.ProjectAccess{All: true}
	seen("an administrator reads everything", 2)
}

// TestWhatAPersonWasToldOfAProjectTheyLeft_RealDB: it is not in the Inbox, its
// counts or its search, and is again when they are back on the team (#3596).
func TestWhatAPersonWasToldOfAProjectTheyLeft_RealDB(t *testing.T) {
	f := newListFixture(t)
	projects := []string{"p1"}
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: projects}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Stores', 'x')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id) VALUES ('kp1', 'kp1', 'Order the tills', '', 'p1')`,
		`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email) VALUES ('th-2', 'comment', 'knowledge_page', 'kp1', 'sam', 'sam@example.com')`,
		`INSERT INTO notifications (recipient, category, payload, visible_at, status) VALUES
			('ann@example.com', 'comment', '{"kind":"comment","item_id":"th-2","item_title":"Order the tills","message":"the price is agreed"}', NOW(), 'inbox')`,
	} {
		_, err := f.db.Exec(q)
		require.NoError(t, err)
	}
	seen := func() (listed, found int, unread int) {
		var p ListPage
		require.Equal(t, 200, f.send(t, http.MethodGet, "ann@example.com", listPath, nil, &p))
		listed = p.Total
		require.Equal(t, 200, f.send(t, http.MethodGet, "ann@example.com", listPath+"?q=agreed", nil, &p))
		n, err := notifyqueue.NewPostgresStore(f.db).Count(context.Background(), notification.HistoryFilter{Recipient: "ann@example.com", Unread: true, Inbox: true, Opened: true})
		require.NoError(t, err)
		return listed, p.Total, n
	}
	listed, found, unread := seen()
	assert.Equal(t, []int{4, 1, 4}, []int{listed, found, unread})
	projects = []string{}
	listed, found, unread = seen()
	assert.Equal(t, []int{3, 0, 3}, []int{listed, found, unread})
	require.Equal(t, 200, f.send(t, http.MethodPost, "ann@example.com", "/api/v1/portal/notifications/read-all", nil, nil))
	projects = []string{"p1"}
	_, _, unread = seen()
	assert.Equal(t, 1, unread, "marking all read leaves what was not shown")
}
