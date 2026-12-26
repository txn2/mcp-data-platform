//go:build integration

package webhooklistapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	hidden = "a-secret-nobody-reads"
	script = "11111111-1111-4111-8111-111111111111"
	form1  = "22222222-2222-4222-8222-222222222222"
)

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

type rig struct {
	t      *testing.T
	db     *sql.DB
	mux    *http.ServeMux
	audit  *auditLog
	sent   []whadmin.Reminder
	facts  *whstore.Store
	source *whsource.Store
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t)
	r := &rig{t: t, db: db, mux: http.NewServeMux(), audit: &auditLog{}, facts: whstore.New(db), source: whsource.NewStore(db, nil)}
	svc := whadmin.New(whadmin.Deps{
		Sources: r.source, Changed: func() {}, Now: time.Now, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Remind: func(_ context.Context, m whadmin.Reminder) error { r.sent = append(r.sent, m); return nil },
	})
	Register(r.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: svc, Facts: r.facts, Rules: whalert.NewSettingsStore(db), DB: db,
		Trail: adminchange.Trail{Audit: r.audit}, Author: func(*http.Request) string { return "admin@example.com" },
	})
	return r
}

func (r *rig) exec(query string, args ...any) {
	r.t.Helper()
	_, err := r.db.Exec(query, args...)
	require.NoError(r.t, err)
}

func (r *rig) create(s whsource.Source) {
	r.t.Helper()
	s.Connection, s.CreatedBy = "warehouse", "dana@example.com"
	require.NoError(r.t, r.source.Create(context.Background(), s.WithDefaults()))
}

func (r *rig) call(method, path, body string, into any) (int, string) {
	r.t.Helper()
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/admin/webhooks/"+path, strings.NewReader(body)))
	if into != nil && rec.Code == http.StatusOK {
		require.NoError(r.t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	assert.NotContains(r.t, rec.Body.String(), hidden)
	return rec.Code, rec.Body.String()
}

func names(items []Item) []string {
	out := []string{}
	for _, i := range items {
		out = append(out, i.Name)
	}
	return out
}

// fill makes a source of each kind and state.
func (r *rig) fill() time.Time {
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	hook := whsource.Auth{Mode: whsource.AuthHMAC, SignatureHeader: "X-Signature", Secret: hidden}
	for _, name := range []string{"new-orders", "stock-counts", "quiet-shop", "orders-old"} {
		r.create(whsource.Source{Name: name, Enabled: name != "orders-old", Auth: hook})
	}
	r.create(whsource.Source{
		Name: "inbox", Enabled: true, Auth: whsource.Auth{Mode: whsource.AuthIMAP, Username: "invoices@example.com", Secret: hidden},
		Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "mail.example.com", Folders: []string{"INBOX"}, AllowSenders: []string{"@example.com"}}},
	})
	r.create(whsource.Source{
		Name: "waiting", Auth: whsource.Auth{Mode: whsource.AuthIMAP, Username: "ap@example.com", SecretSetter: "lee@example.com"},
		Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "mail.example.com", Folders: []string{"INBOX"}, AllowSenders: []string{"@example.com"}}},
	})
	r.create(whsource.Source{Name: "form-hours", Enabled: true, Config: whsource.Config{Input: whsource.InputForm, Form: &whsource.Form{ScriptID: form1, Endpoint: "hours_old"}}})
	r.exec(`INSERT INTO scripts (id, name, display_name) VALUES ('` + script + `', 'import-orders', 'Import new orders'), ('` + form1 + `', 'hours', 'Holiday opening hours')`)
	r.exec(`INSERT INTO script_webhook_handlers (script_id, source) VALUES ('` + script + `', 'new-orders')`)
	r.exec(`INSERT INTO script_endpoints (script_id, name, methods, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit)
		VALUES ('` + form1 + `', 'hours', '{POST}', 'public', 30, 1000000, 100000, 60, 10)`)
	r.exec(`INSERT INTO webhook_imap_marks (source, folder, last_polled_at, last_error) VALUES ('inbox', 'INBOX', $1, 'the mailbox could not be reached')`, now)
	for source, ago := range map[string]time.Duration{"new-orders": time.Minute, "quiet-shop": 3 * time.Hour, "form-hours": 72 * time.Hour} {
		start := now.Add(-ago).Truncate(time.Hour)
		require.NoError(r.t, r.facts.MarkSegment(ctx, whstore.SegmentMark{Source: source, Start: start, Length: time.Hour, Bytes: 2048, Events: 7}))
		r.exec(`UPDATE webhook_windows SET last_segment_at = $2 WHERE source = $1`, source, now.Add(-ago))
	}
	require.NoError(r.t, r.facts.RecordCounts(ctx, []whstore.Count{
		{Source: "new-orders", Minute: now, Outcome: "accepted", Status: 202, Count: 40},
		{Source: "new-orders", Minute: now, Outcome: "setup_check", Status: 200, Count: 2},
		{Source: "stock-counts", Minute: now, Outcome: "unauthorized", Status: 401, Count: 142},
		{Source: "stock-counts", Minute: now, Outcome: "too_large", Status: 413, Count: 1},
	}))
	require.NoError(r.t, r.facts.RecordRejections(ctx, []whstore.Rejection{
		{Source: "stock-counts", At: now.Add(-time.Hour), Outcome: "unauthorized", Reason: "the signature does not match", Count: 141},
		{Source: "stock-counts", At: now.Add(-30 * time.Minute), Outcome: "too_large", Reason: "the body is larger than max_body_bytes", Count: 1, RequestHash: "ab12", EventIDs: []string{"evt_9"}},
		{Source: "inbox", At: now, Outcome: "unreadable", Reason: "no text", Count: 1},
	}))
	var l whstore.Latency
	l.Source, l.Minute = "new-orders", now
	l.Observe(whstore.SlowAck{At: now, TotalMS: 40})
	require.NoError(r.t, r.facts.RecordLatency(ctx, []whstore.Latency{l}))
	return now
}

func TestTheListSaysWhatIsWrong_RealDB(t *testing.T) {
	r := newRig(t)
	t.Cleanup(func() { linkfilter.InstallTrees(nil); linkfilter.InstallRows(nil) })
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "p1", Name: "Stores"}}}, nil
	})
	linkfilter.InstallRows(func(_ context.Context, kind string, _ []string) (map[string]linkfilter.Row, error) {
		assert.Equal(t, project.KindWebhookSource, kind)
		return map[string]linkfilter.Row{"new-orders": {Projects: []project.Ref{{ID: "p1", Name: "Stores"}}}}, nil
	})
	r.fill()
	code, body := r.call(http.MethodPut, "sources/quiet-shop/silence", `{"minutes":60}`, nil)
	require.Equal(t, 200, code, body)

	var out Answer
	code, body = r.call(http.MethodGet, "list", "", &out)
	require.Equal(t, 200, code, body)
	assert.Equal(t, 3, out.NeedAttention)
	assert.Equal(t, []string{"inbox", "quiet-shop", "stock-counts", "form-hours", "new-orders", "orders-old", "waiting"}, names(out.Items))
	by := map[string]Item{}
	for _, i := range out.Items {
		by[i.Name] = i
	}
	assert.Equal(t, "failing", by["inbox"].State)
	assert.Equal(t, "cannot_read", by["inbox"].Problem.Kind)
	assert.Equal(t, "invoices@example.com", by["inbox"].What)
	assert.Equal(t, "silent", by["stock-counts"].State)
	assert.Equal(t, "all_refused", by["stock-counts"].Problem.Kind)
	assert.Equal(t, "the signature does not match", by["stock-counts"].Problem.Note)
	assert.EqualValues(t, 143, by["stock-counts"].Refused)

	assert.Equal(t, "silent_too_long", by["quiet-shop"].Problem.Kind)
	assert.Equal(t, 60, by["quiet-shop"].SilentAfterMinutes)
	assert.True(t, by["quiet-shop"].SilentOwn)

	orders := by["new-orders"]
	assert.Equal(t, "receiving", orders.State)
	assert.EqualValues(t, 40, orders.Accepted)
	assert.Zero(t, orders.Refused, "a sender's check of the address is no refusal")
	assert.EqualValues(t, 7, orders.Events)
	assert.EqualValues(t, 2048, orders.Bytes)
	require.NotNil(t, orders.AnsweredMS)
	require.Len(t, orders.Automations, 1)
	assert.Equal(t, "Import new orders", orders.Automations[0].Name)

	assert.Equal(t, "silent", by["form-hours"].State)
	assert.Nil(t, by["form-hours"].Problem, "a form nobody sends is no problem")
	assert.Equal(t, Form{Title: "Holiday opening hours", ScriptID: form1, Endpoint: "hours"}, *by["form-hours"].Form)
	assert.Equal(t, "lee@example.com", by["waiting"].WaitsFor)

	for query, want := range map[string][]string{
		"q=orders":                  {"orders-old", "new-orders"},
		"q=orders&sort=name":        {"new-orders", "orders-old"},
		"q=holiday":                 {"form-hours"},
		"q=import":                  {"new-orders"},
		"q=invoices@example.com":    {"inbox"},
		"f.attention=yes&sort=name": {"inbox", "quiet-shop", "stock-counts"},
		"f.refused=yes":             {"stock-counts"},
		"f.kind=form":               {"form-hours"},
		"f.state=off&sort=-name":    {"waiting", "orders-old"},
		"f.project=p1":              {"new-orders"},
		"sort=-refused&per_page=1":  {"stock-counts"},
		"sort=-bytes&per_page=1":    {"quiet-shop"},
	} {
		code, body = r.call(http.MethodGet, "list?"+query, "", &out)
		require.Equal(t, 200, code, body)
		assert.Equal(t, want, names(out.Items)[:min(len(want), len(out.Items))], query)
		assert.Equal(t, 3, out.NeedAttention)
	}
	code, _ = r.call(http.MethodGet, "list?sort=color", "", nil)
	assert.Equal(t, 400, code)

	var page Page
	code, body = r.call(http.MethodGet, "sources/new-orders/page?q=orders", "", &page)
	require.Equal(t, 200, code, body)
	assert.Equal(t, "orders-old", page.Place.Previous)
	assert.Equal(t, 2, page.Place.Position)
	assert.Equal(t, 2, page.Place.Total)
	assert.Nil(t, page.Waiting)
	code, _ = r.call(http.MethodGet, "sources/nope/page", "", nil)
	assert.Equal(t, 404, code)
}

func TestTheRefusedRequests_RealDB(t *testing.T) {
	r := newRig(t)
	r.fill()
	for query, want := range map[string][]string{
		"":                             {"unreadable", "too_large", "unauthorized"},
		"?sort=-count":                 {"unauthorized", "unreadable", "too_large"},
		"?q=evt_9":                     {"too_large"},
		"?q=stock":                     {"too_large", "unauthorized"},
		"?f.outcome=unauthorized":      {"unauthorized"},
		"?f.source=inbox":              {"unreadable"},
		"?f.at=1h&sort=-at":            {"unreadable", "too_large"},
		"?f.at=2020-01-01..2020-02-01": {},
	} {
		var out RefusedAnswer
		code, body := r.call(http.MethodGet, "refused"+query, "", &out)
		require.Equal(t, 200, code, body)
		got := []string{}
		for _, l := range out.Items {
			got = append(got, l.Outcome)
		}
		if strings.Contains(query, "-count") {
			assert.Equal(t, "unauthorized", got[0])
			continue
		}
		assert.Equal(t, want, got, query)
	}
	var out RefusedAnswer
	r.call(http.MethodGet, "refused?f.source=stock-counts&f.at=24h", "", &out)
	assert.Equal(t, map[string]int64{"unauthorized": 142, "too_large": 1}, out.Totals)
	assert.Equal(t, 50, out.Kept)
	r.call(http.MethodGet, "refused?f.at=2020-01-01..2020-02-01", "", &out)
	assert.Empty(t, out.Items)
	code, _ := r.call(http.MethodGet, "refused?f.at=soon", "", nil)
	assert.Equal(t, 400, code)
}

func TestChangesOfASource_RealDB(t *testing.T) {
	r := newRig(t)
	r.fill()
	var before, item Item
	r.call(http.MethodPut, "sources/new-orders/enabled", `{"enabled":true}`, &before)
	code, body := r.call(http.MethodPut, "sources/new-orders/enabled", `{"enabled":false}`, &item)
	require.Equal(t, 200, code, body)
	assert.Equal(t, "off", item.State)
	assert.NotEqual(t, before.Version, item.Version)
	stored, err := r.source.Get(context.Background(), "new-orders")
	require.NoError(t, err)
	assert.False(t, stored.Enabled)
	assert.Equal(t, hidden, stored.Auth.Secret)
	last := r.audit.events[len(r.audit.events)-1]
	assert.Equal(t, "webhook_source_enabled", last.ToolName)
	assert.Equal(t, "admin@example.com", last.UserEmail)

	var said SilenceAnswer
	r.call(http.MethodPut, "sources/new-orders/silence", `{"minutes":30}`, &said)
	assert.Nil(t, said.Before.Minutes)
	assert.Equal(t, 30, said.SilentAfterMinutes)
	r.call(http.MethodPut, "sources/new-orders/silence", `{"minutes":0}`, &said)
	assert.Equal(t, 30, *said.Before.Minutes)
	assert.True(t, said.SilentOwn)
	r.call(http.MethodPut, "sources/new-orders/silence", `{"minutes":null}`, &said)
	assert.False(t, said.SilentOwn)
	view, err := whalert.Read(context.Background(), whalert.NewSettingsStore(r.db))
	require.NoError(t, err)
	assert.Empty(t, view.Sources, "a source without levels of its own is not in the settings")

	for path, body := range map[string]string{
		"sources/new-orders/silence":   `{"minutes":4}`,
		"sources/new-orders/enabled":   `{}`,
		"sources/stock-counts/enabled": `{"on":true}`,
	} {
		code, _ := r.call(http.MethodPut, path, body, nil)
		assert.Equal(t, 400, code, path)
	}
	for _, path := range []string{"sources/nope/silence", "sources/nope/enabled"} {
		code, _ := r.call(http.MethodPut, path, map[bool]string{true: `{"minutes":60}`, false: `{"enabled":true}`}[strings.HasSuffix(path, "silence")], nil)
		assert.Equal(t, 404, code, path)
	}

	var to Reminded
	code, body = r.call(http.MethodPost, "sources/waiting/remind", "", &to)
	require.Equal(t, 200, code, body)
	assert.Equal(t, "lee@example.com", to.To)
	require.Len(t, r.sent, 1)
	code, _ = r.call(http.MethodPost, "sources/waiting/remind", "", nil)
	assert.Equal(t, 429, code)
	code, _ = r.call(http.MethodPost, "sources/new-orders/remind", "", nil)
	assert.Equal(t, 400, code)
	var page Page
	r.call(http.MethodGet, "sources/waiting/page", "", &page)
	assert.NotNil(t, page.RemindedAt)

	code, _ = r.call(http.MethodPost, "sources/inbox/reread/stop", "", nil)
	assert.Equal(t, 409, code)
	code, _ = r.call(http.MethodGet, "sources/inbox/reread/count?folder=INBOX&since=yesterday", "", nil)
	assert.Equal(t, 400, code)

	var name NameAnswer
	r.call(http.MethodGet, "name-available?name=new-orders", "", &name)
	assert.False(t, name.Available)
	name = NameAnswer{}
	r.call(http.MethodGet, "name-available?name=free-one", "", &name)
	assert.Equal(t, NameAnswer{Available: true, Path: "/hooks/free-one", Table: "webhook_free_one"}, name)
}

// Two administrators set the time of different sources at the same moment, and
// both times are kept.
func TestSilenceOfManySourcesAtOnce_RealDB(t *testing.T) {
	r := newRig(t)
	const sources = 8
	for i := range sources {
		r.create(whsource.Source{Name: fmt.Sprintf("orders-%d", i), Auth: whsource.Auth{Mode: whsource.AuthHeaderToken, Header: "X-Token", Secret: hidden}})
	}
	h := &handler{cfg: Config{Service: whadmin.New(whadmin.Deps{Sources: r.source, Changed: func() {}, Now: time.Now}), Rules: whalert.NewSettingsStore(r.db)}}
	errs := make([]error, sources)
	var wg sync.WaitGroup
	for i := range sources {
		wg.Go(func() {
			minutes := 10 + i
			_, errs[i] = h.setSilence(context.Background(), fmt.Sprintf("orders-%d", i), SilenceInput{Minutes: &minutes}, "admin@example.com")
		})
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	view, err := whalert.Read(context.Background(), whalert.NewSettingsStore(r.db))
	require.NoError(t, err)
	require.Len(t, view.Sources, sources)
	for i := range sources {
		assert.Equal(t, 10+i, *view.Sources[fmt.Sprintf("orders-%d", i)].SilentAfterMinutes)
	}
}
