//go:build integration

package desktopalerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// page is the routes as a signed-in person's page asks them.
type page struct {
	t   *testing.T
	db  *sql.DB
	api *API
	mux *http.ServeMux
}

func opened(t *testing.T) *page {
	t.Helper()
	db := testdb.New(t)
	alerts := alertsOf()
	alerts.Store, alerts.Now = Store{DB: db}, time.Now
	alerts.MayTell = func(context.Context, notification.Notification) (bool, error) { return true, nil }
	p := &page{t: t, db: db, mux: http.NewServeMux(), api: &API{Alerts: alerts, UserEmail: func(r *http.Request) string { return r.Header.Get("X-Who") }}}
	p.api.Mount(p.mux, func(h http.Handler) http.Handler { return h })
	return p
}

func (p *page) ask(who, method, path, body string, out any) int {
	p.t.Helper()
	r := httptest.NewRequestWithContext(p.t.Context(), method, "/api/v1/portal/desktop/alerts"+path, strings.NewReader(body))
	r.Header.Set("X-Who", who)
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r)
	if out != nil {
		require.NoError(p.t, json.Unmarshal(w.Body.Bytes(), out), w.Body.String())
	}
	return w.Code
}

// TestChoicesArePersonalRealDB (#3752): what a person chooses is theirs on every
// computer, a change leaves the rest as it was, and what is no choice is refused.
func TestChoicesArePersonalRealDB(t *testing.T) {
	p := opened(t)
	const dana, sam = "Dana@Example.com", "sam@example.com"
	var got Settings
	require.Equal(t, 200, p.ask(dana, http.MethodGet, "?tz=America/Chicago", "", &got))
	assert.Equal(t, defaults(chicago), got)

	require.Equal(t, 200, p.ask(dana, http.MethodPut, "?tz=America/Chicago", `{"kinds":["mention","share"]}`, &got))
	want := Settings{Kinds: []string{"mention", "share"}, Quiet: Quiet{From: "19:00", To: "07:30", Zone: chicago}, ShowMessage: true}
	assert.Equal(t, want, got)
	require.Equal(t, 200, p.ask(dana, http.MethodPut, "?tz=America/Chicago", `{"show_message":false}`, &got))
	want.ShowMessage = false
	assert.Equal(t, want, got)
	require.Equal(t, 200, p.ask(dana, http.MethodPut, "?tz=America/Chicago", `{"quiet":{"on":true,"from":"20:00","to":"06:00","zone":"Europe/Berlin"}}`, &got))
	want.Quiet = Quiet{On: true, From: "20:00", To: "06:00", Zone: "Europe/Berlin"}
	assert.Equal(t, want, got)
	require.Equal(t, 200, p.ask("dana@example.com", http.MethodGet, "?tz=America/Chicago", "", &got), "another computer, in another place")
	assert.Equal(t, want, got)
	require.Equal(t, 200, p.ask(dana, http.MethodPut, "", `{"kinds":[]}`, &got))
	assert.Equal(t, []string{}, got.Kinds)

	require.Equal(t, 200, p.ask(sam, http.MethodGet, "", "", &got))
	assert.Equal(t, defaults(""), got, "somebody else's are their own")

	for body, words := range map[string]string{
		`{"kinds":["account"]}`: "no type of notification that alerts",
		`{"quiet":{"on":true,"from":"7","to":"08:00","zone":"UTC"}}`:           "a time of day",
		`{"quiet":{"on":true,"from":"07:00","to":"08:00","zone":"Moon/Base"}}`: "no time zone",
		`{"kinds":"mention"}`: "could not be read",
		`[`:                   "could not be read",
	} {
		var problem struct{ Detail string }
		assert.Equal(t, 400, p.ask(dana, http.MethodPut, "", body, &problem), body)
		assert.Contains(t, problem.Detail, words, body)
	}
	for _, path := range []string{"", "/7"} {
		assert.Equal(t, 401, p.ask("", http.MethodGet, path, "", nil))
	}
	assert.Equal(t, 401, p.ask("", http.MethodPost, "/test", "", nil))

	// A type that a later release adds starts as it does for everybody.
	_, err := p.db.ExecContext(t.Context(), `UPDATE notification_desktop_alerts SET kinds = kinds - 'assigned'`)
	require.NoError(t, err)
	require.Equal(t, 200, p.ask(dana, http.MethodGet, "", "", &got))
	assert.Equal(t, []string{"assigned"}, got.Kinds)
}

// TestReadingAnAlertRealDB (#3752): each type alerts when it is on and not when it
// is off, and nothing does in the quiet hours or once it may not be told.
func TestReadingAnAlertRealDB(t *testing.T) {
	p := opened(t)
	const dana = "dana@example.com"
	asked := ""
	category := notification.CategoryMention
	p.api.Alerts.Inbox = func(_ context.Context, person string, id int64) (*notification.Notification, bool, error) {
		asked = person
		if id != 7 {
			return nil, false, nil
		}
		return &notification.Notification{ID: 7, Recipient: person, Category: category, Payload: notification.Payload{Kind: notification.KindMention, Actor: dana, ItemTitle: "Report", Message: "Look at row 3"}}, true, nil
	}
	alert := func(id string) (int, Alert) {
		var a Alert
		return p.ask("Sam@Example.com", http.MethodGet, "/"+id, "", &a), a
	}
	for _, k := range kinds {
		category = k.name
		for _, on := range []bool{true, false} {
			body := `{"kinds":[]}`
			if on {
				body = `{"kinds":["` + k.name + `"]}`
			}
			require.Equal(t, 200, p.ask("sam@example.com", http.MethodPut, "", body, nil))
			want := map[bool]int{true: 200, false: 404}[on]
			code, a := alert("7")
			assert.Equal(t, want, code, "%s %v", k.name, on)
			if on {
				assert.Equal(t, []string{"7", "Dana Park mentioned you on “Report”", "Look at row 3"}, []string{a.ID, a.Title, a.Body})
			}
		}
	}
	assert.Equal(t, "sam@example.com", asked)
	require.Equal(t, 200, p.ask("sam@example.com", http.MethodPut, "", `{"kinds":["script_run"],"show_message":false,"quiet":{"on":true,"from":"19:00","to":"07:00","zone":"America/Chicago"}}`, nil))
	for when, want := range map[string]int{"2026-12-09 18:59": 200, "2026-12-09 23:30": 404, "2026-12-10 06:59": 404, "2026-12-10 07:00": 200} {
		p.api.Alerts.Now = func() time.Time { return at(t, chicago, when) }
		code, a := alert("7")
		assert.Equal(t, want, code, when)
		assert.NotContains(t, a.Title+a.Body, "row 3")
	}
	p.api.Alerts.Now = func() time.Time { return at(t, chicago, "2026-12-10 12:00") }
	code, _ := alert("7")
	require.Equal(t, 200, code, "outside the quiet hours, so that what follows is refused for its own reason")
	for _, id := range []string{"8", "x", "-1", "99999999999999999999"} {
		code, _ := alert(id)
		assert.Equal(t, 404, code, id)
	}
	p.api.Alerts.MayTell = func(context.Context, notification.Notification) (bool, error) { return false, nil }
	code, _ = alert("7")
	assert.Equal(t, 404, code, "they left the project since")
	p.api.Alerts.MayTell = func(context.Context, notification.Notification) (bool, error) {
		return false, errors.New("secret table")
	}
	var problem struct{ Detail string }
	assert.Equal(t, 500, p.ask("sam@example.com", http.MethodGet, "/7", "", &problem))
	assert.Equal(t, "the alert could not be read", problem.Detail)
}

// TestATestAlertRealDB: the computers it went to, and why there is none.
func TestATestAlertRealDB(t *testing.T) {
	p := opened(t)
	for _, c := range []struct {
		to   []string
		err  error
		code int
		says string
	}{
		{[]string{"Dana-MacBook-Pro"}, nil, 200, `{"sent_to":["Dana-MacBook-Pro"]}`},
		{nil, nil, 200, `{"sent_to":[]}`},
		{nil, ErrBusy, 409, "try again in a moment"},
		{nil, ErrNotReady, 503, "live updates are interrupted"},
		{nil, errors.New("secret table"), 500, "could not be sent"},
	} {
		p.api.Test = func(context.Context, string) ([]string, error) { return c.to, c.err }
		var got json.RawMessage
		assert.Equal(t, c.code, p.ask("dana@example.com", http.MethodPost, "/test", "", &got))
		assert.Contains(t, string(got), c.says)
		assert.NotContains(t, string(got), "secret")
	}
	require.NoError(t, p.db.Close())
	assert.Equal(t, 500, p.ask("dana@example.com", http.MethodGet, "", "", nil))
	assert.Equal(t, 500, p.ask("dana@example.com", http.MethodPut, "", `{"show_message":true}`, nil))
}
