//go:build integration

package webhooklistapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

var errDB = errors.New("host=db password=" + hidden)

// outside is a service whose mailbox and application database answer what a
// test says; the rest is the real one.
type outside struct {
	Service
	rows   whadmin.OutboxWaiting
	outbox bool
	err    error
	asked  whadmin.RereadRequest
}

func (o *outside) Waiting(context.Context, whsource.Source) (whadmin.OutboxWaiting, bool, error) {
	return o.rows, o.outbox, o.err
}

func (o *outside) CountSince(_ context.Context, _ string, req whadmin.RereadRequest) (int, error) {
	o.asked = req
	return 1240, o.err
}

func (o *outside) StopReread(context.Context, string) (whimap.Reread, error) {
	return whimap.Reread{Folder: "INBOX"}, o.err
}

func (o *outside) NameFree(context.Context, string, string) (string, error) { return "", o.err }

// reaching serves the routes of r with a service around its own.
func (r *rig) reaching(around func(Service) Service) *rig {
	svc := whadmin.New(whadmin.Deps{Sources: r.source, Changed: func() {}, Now: time.Now})
	r.mux = http.NewServeMux()
	Register(r.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: around(svc), Facts: r.facts, Rules: whalert.NewSettingsStore(r.db), DB: r.db,
		Trail: adminchange.Trail{Audit: r.audit}, Author: func(*http.Request) string { return "admin@example.com" },
	})
	return r
}

func TestThePageCountsTheRowsThatWait_RealDB(t *testing.T) {
	r := newRig(t)
	r.fill()
	from := &outside{outbox: true, rows: whadmin.OutboxWaiting{Rows: 12}}
	r.reaching(func(s Service) Service { from.Service = s; return from })
	var page Page
	code, body := r.call(http.MethodGet, "sources/new-orders/page", "", &page)
	require.Equal(t, 200, code, body)
	require.NotNil(t, page.Waiting)
	assert.EqualValues(t, 12, page.Waiting.Rows)
	from.err = errDB
	page = Page{}
	code, body = r.call(http.MethodGet, "sources/new-orders/page", "", &page)
	require.Equal(t, 200, code, body)
	assert.Nil(t, page.Waiting)
	assert.Equal(t, "The number of waiting rows could not be loaded.", page.WaitingError, "the rest of the page stands")
	assert.Equal(t, "new-orders", page.Name)
}

func TestAReReadIsCountedAndStopped_RealDB(t *testing.T) {
	r := newRig(t)
	from := &outside{}
	r.reaching(func(s Service) Service { from.Service = s; return from })
	var n RereadCount
	code, body := r.call(http.MethodGet, "sources/inbox/reread/count?folder=INBOX&since=2026-12-01", "", &n)
	require.Equal(t, 200, code, body)
	assert.Equal(t, RereadCount{Messages: 1240, AtOnce: whimap.MaxRereadMessages}, n)
	assert.Equal(t, whadmin.RereadRequest{Folder: "INBOX", Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}, from.asked)
	var stopped whimap.Reread
	code, body = r.call(http.MethodPost, "sources/inbox/reread/stop", "", &stopped)
	require.Equal(t, 200, code, body)
	assert.Equal(t, "INBOX", stopped.Folder)
	require.Len(t, r.audit.events, 1, "a count changes nothing and is not recorded")
	assert.Equal(t, "webhook_reread_stop", r.audit.events[0].ToolName)
	assert.Equal(t, "INBOX", r.audit.events[0].Parameters["folder"])

	from.err = whsource.Refusal("the mailbox does not have this folder")
	code, body = r.call(http.MethodGet, "sources/inbox/reread/count?folder=x&since=2026-12-01", "", nil)
	assert.Equal(t, 400, code)
	assert.Contains(t, body, "does not have this folder")
	from.err = errDB
	for path, says := range map[string]string{
		"sources/inbox/reread/count?folder=x&since=2026-12-01": "The messages could not be counted. Try again.",
		"name-available?name=free-one":                         "The name could not be checked. Try again.",
	} {
		code, body = r.call(http.MethodGet, path, "", nil)
		assert.Equal(t, 500, code, path)
		assert.Contains(t, body, says)
	}
}

// What fails is said without the words of the database, and a change that was
// made is not said to have failed.
func TestAnAnswerThatFailsSaysWhatWasDone_RealDB(t *testing.T) {
	r := newRig(t)
	r.fill()
	r.exec(`ALTER TABLE webhook_pg_listeners RENAME TO gone`)
	for path, says := range map[string]string{
		"list": "ould not", "sources/new-orders/page": "ould not",
	} {
		code, body := r.call(http.MethodGet, path, "", nil)
		assert.Equal(t, 500, code, path)
		assert.Contains(t, body, says)
		assert.NotContains(t, body, "gone")
		assert.NotContains(t, body, "webhook_pg_listeners")
	}
	for path, body := range map[string]string{"sources/new-orders/enabled": `{"enabled":false}`, "sources/new-orders/silence": `{"minutes":60}`} {
		code, answer := r.call(http.MethodPut, path, body, nil)
		assert.Equal(t, 500, code)
		assert.Contains(t, answer, "The change was saved, but the source could not be loaded.")
	}
	stored, err := r.source.Get(context.Background(), "new-orders")
	require.NoError(t, err)
	assert.False(t, stored.Enabled)

	r.exec(`ALTER TABLE webhook_rejections RENAME TO gone_too`)
	code, body := r.call(http.MethodGet, "refused", "", nil)
	assert.Equal(t, 500, code)
	assert.NotContains(t, body, "webhook_rejections")

	t.Cleanup(func() { linkfilter.InstallTrees(nil) })
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) { return nil, errDB })
	for _, path := range []string{"list", "sources/new-orders/page"} {
		code, _ = r.call(http.MethodGet, path, "", nil)
		assert.Equal(t, 500, code, path)
	}
}

func TestTheOrdersAndTimesOfTheLists_RealDB(t *testing.T) {
	r := newRig(t)
	r.fill()
	for query, want := range map[string]string{
		"sort=-last_event": "new-orders", "sort=-accepted": "new-orders", "sort=-answered": "new-orders", "f.kind=imap&sort=name": "inbox",
	} {
		var out Answer
		code, body := r.call(http.MethodGet, "list?"+query, "", &out)
		require.Equal(t, 200, code, body)
		require.NotEmpty(t, out.Items, query)
		assert.Equal(t, want, out.Items[0].Name, query)
	}
	var out RefusedAnswer
	code, body := r.call(http.MethodGet, "refused?f.at=2020-01-01..2020-01-02&f.at=24h&f.source=stock-counts", "", &out)
	require.Equal(t, 200, code, body)
	assert.Len(t, out.Items, 2, "either of the times")
	assert.EqualValues(t, 142, out.Totals["unauthorized"], "the totals are of both")
	out = RefusedAnswer{}
	r.call(http.MethodGet, "refused?f.at=24h&f.at=2020-01-01..2020-01-02&f.source=stock-counts", "", &out)
	assert.EqualValues(t, 142, out.Totals["unauthorized"], "in any order")

	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/webhooks/sources/new-orders/enabled", strings.NewReader(strings.Repeat(" ", maxBody)+`{"enabled":false}`))
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	assert.Equal(t, 400, rec.Code, "a body this long is not read")
}
