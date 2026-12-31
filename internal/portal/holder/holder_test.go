package holder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	ann, bea = "ann@example.com", "bea@example.com" // administrators
	cho      = "cho@example.com"                    // reads the request and may not decide it
	eve      = "eve@example.com"                    // may read nothing
	vic      = "vic@example.org"                    // named to decide, of an external persona
	note     = "You know this site better."
)

// desk is one request of the kind approval, and what the service does with it.
type desk struct {
	t       *testing.T
	mu      sync.Mutex
	changes []holding.Change
	person  map[string]time.Time
	once    map[string]bool
	// between runs once, between reading the request and writing the change.
	between func()

	on     waitson.On
	since  time.Time
	ended  string
	decide []string
	muted  bool
	handed []Notice
	// unsent are the notices of a hand-over that did not go out yet.
	unsent []Notice
	remind []Notice
	// lost is whom the store cannot remind.
	lost  string
	audit []middleware.AuditEvent
	days  holding.Days
	svc   *Service
	mux   *http.ServeMux
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	d := &desk{
		t: t, person: map[string]time.Time{}, once: map[string]bool{}, on: waitson.InQueue(), since: time.Now().Add(-time.Hour),
		decide: []string{ann, bea, vic}, days: holding.Days{Remind: 2, Show: 5}, mux: http.NewServeMux(),
	}
	d.svc = &Service{
		Store: d, Tell: d, Audit: d, Days: func(context.Context) holding.Days { return d.days },
		People: func(context.Context) (map[string]Person, error) {
			return map[string]Person{ann: {Name: "Ann Reyes"}, bea: {Name: "Bea Ito"}, cho: {Name: "Cho Park"}, vic: {Name: "Vic", External: true}}, nil
		},
	}
	d.svc.Add(holding.KindApproval, d)
	d.svc.Register(d.mux, func(h http.Handler) http.Handler { return h })
	return d
}

func (d *desk) Open(r *http.Request, id string) (*Request, error) {
	who := access.GetUser(r.Context()).Email
	if id != "apr_1" || who == eve {
		return nil, ErrNotFound
	}
	return &Request{ID: id, Ended: d.ended, MayDecide: slices.Contains(d.decide, who), Asked: d.asked()}, nil
}

func (d *desk) asked() holding.Asked {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := holding.State{Seq: len(d.changes), Reminded: maps.Clone(d.person)}
	if n := len(d.changes); n > 0 {
		c := d.changes[n-1]
		s.Holder, s.Why, s.By, s.At = c.Holder, c.What, c.By, c.At
	}
	return holding.Asked{
		On: d.on, Since: d.since, Group: waitson.Administrators, State: s,
		May: func(email string) bool { return slices.Contains(d.decide, email) }, All: func() []string { return d.decide },
	}
}

func (d *desk) Pending(context.Context) ([]Request, error) {
	if d.ended != "" {
		return nil, nil
	}
	return []Request{{ID: "apr_1", Asked: d.asked()}}, nil
}

func (*desk) Say(context.Context, string) (title, path string, err error) {
	return "Release 7 of store-finder to prod", "/approvals/apr_1", nil
}

func (d *desk) Change(_ context.Context, _, _ string, seq int, c holding.Change) (bool, error) {
	if between := d.between; between != nil {
		d.between = nil
		between()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ended != "" || seq != len(d.changes) {
		return false, nil
	}
	c.At = time.Now()
	d.changes = append(d.changes, c)
	return true, nil
}

func (d *desk) History(context.Context, string, string) ([]holding.Change, error) {
	return slices.Clone(d.changes), nil
}

func (d *desk) Remind(_ context.Context, _, _, person, _ string) (bool, error) {
	if last, ok := d.person[person]; ok && time.Since(last) < holding.Every {
		return false, nil
	}
	d.person[person] = time.Now()
	return true, nil
}

func (d *desk) RemindOnce(_ context.Context, _, id, person string) (bool, error) {
	if person == d.lost {
		return false, errors.New("connection lost")
	}
	if d.once[id+person] {
		return false, nil
	}
	d.once[id+person], d.person[person] = true, time.Now()
	return true, nil
}

func (d *desk) Forget(_ context.Context, _, id, person string, once bool) error {
	delete(d.person, person)
	if once {
		delete(d.once, id+person)
	}
	return nil
}

func (d *desk) Handed(_ context.Context, n Notice) bool {
	d.handed, d.unsent = append(d.handed, n), append(d.unsent, n)
	return !d.muted
}

func (d *desk) Unhanded(_ context.Context, id string) {
	d.unsent = slices.DeleteFunc(d.unsent, func(n Notice) bool { return n.ID == id })
}

func (d *desk) Reminder(_ context.Context, n Notice) bool {
	d.remind = append(d.remind, n)
	return !d.muted
}

func (d *desk) Log(_ context.Context, ev middleware.AuditEvent) error {
	d.audit = append(d.audit, ev)
	return nil
}

type answer struct {
	code int
	text string
	body map[string]any
}

// as asks a route for who, "" for the holder itself.
func (d *desk) as(who, method, below, body string) answer {
	d.t.Helper()
	return d.ask(access.ContextWithUser(context.Background(), &access.User{UserID: "u-" + who, Email: who}), method, "approval/apr_1/holder"+below, body)
}

func (d *desk) ask(ctx context.Context, method, path, body string) answer {
	d.t.Helper()
	req := httptest.NewRequestWithContext(ctx, method, "/api/v1/portal/waiting/"+path, strings.NewReader(body))
	res := httptest.NewRecorder()
	d.mux.ServeHTTP(res, req)
	out := answer{code: res.Code, text: res.Body.String()}
	require.NoError(d.t, json.Unmarshal(res.Body.Bytes(), &out.body), out.text)
	return out
}

func (a answer) waitsOn(t *testing.T) (people []any, why, queue any) {
	t.Helper()
	require.Equal(t, http.StatusOK, a.code, a.text)
	on, ok := a.body["waits_on"].(map[string]any)
	require.True(t, ok, a.text)
	people, _ = on["people"].([]any)
	return people, on["why"], on["queue"]
}

func TestTakeHandAndPutBack(t *testing.T) {
	d := newDesk(t)
	people, why, queue := d.as(bea, http.MethodPost, "", `{}`).waitsOn(t)
	assert.Equal(t, []any{bea}, people)
	assert.Equal(t, "taken", why)
	assert.Nil(t, queue, "it is in no queue of theirs")
	people, _, queue = d.as(ann, http.MethodGet, "", "").waitsOn(t)
	assert.Equal(t, []any{bea}, people)
	assert.Equal(t, "administrators", queue)
	assert.Empty(t, d.handed, "nobody is told of what they took")

	got := d.as(bea, http.MethodPost, "", `{"person": " Ann@example.com", "note": " `+note+` ", "held_by": "bea@example.com"}`)
	people, why, _ = got.waitsOn(t)
	assert.Equal(t, []any{ann}, people)
	assert.Equal(t, "handed", why)
	assert.Equal(t, true, got.body["notified"])
	require.Len(t, d.handed, 1)
	assert.Equal(t, Notice{To: ann, By: bea, ID: "apr_1", Title: "Release 7 of store-finder to prod", Path: "/approvals/apr_1", Note: note}, d.handed[0])

	back := d.as(bea, http.MethodDelete, "", "")
	assert.Equal(t, http.StatusConflict, back.code, "it is not bea's any more")
	assert.Contains(t, back.text, "Ann Reyes has this request")
	people, why, queue = d.as(ann, http.MethodDelete, "", "").waitsOn(t)
	assert.Empty(t, people)
	assert.Equal(t, "queue", why)
	assert.Equal(t, "administrators", queue)
	assert.Equal(t, http.StatusConflict, d.as(ann, http.MethodDelete, "", "").code)

	history, _ := d.as(ann, http.MethodGet, "", "").body["changes"].([]any)
	require.Len(t, history, 3)
	handed, _ := history[1].(map[string]any)
	assert.Equal(t, note, handed["note"])
}

// TestANoticeNotSentYet: whoever was handed the request is not told so once it
// was taken from them, handed on or put back. The notice of the last hand-over
// stays, and one that was not made drops nothing.
func TestANoticeNotSentYet(t *testing.T) {
	d := newDesk(t)
	hand := func(by, to, from string) {
		t.Helper()
		require.Equal(t, http.StatusOK, d.as(by, http.MethodPost, "", `{"person": "`+to+`", "held_by": "`+from+`"}`).code)
		require.Len(t, d.unsent, 1)
		assert.Equal(t, to, d.unsent[0].To)
	}
	hand(ann, bea, "")
	hand(bea, ann, bea)
	assert.Equal(t, http.StatusConflict, d.as(bea, http.MethodDelete, "", "").code)
	assert.Equal(t, http.StatusConflict, d.as(bea, http.MethodPost, "", `{}`).code)
	assert.Len(t, d.unsent, 1, "it is still ann's")
	require.Equal(t, http.StatusOK, d.as(ann, http.MethodDelete, "", "").code)
	assert.Empty(t, d.unsent, "put back")
	hand(ann, bea, "")
	require.Equal(t, http.StatusOK, d.as(ann, http.MethodPost, "", `{"held_by": "bea@example.com"}`).code)
	assert.Empty(t, d.unsent, "taken from her")
}

// TestTwoTakeItAtOnce: the second is told who has it, whether they looked
// before the first took it or both wrote at the same moment.
func TestTwoTakeItAtOnce(t *testing.T) {
	d := newDesk(t)
	d.between = func() { require.Equal(t, http.StatusOK, d.as(ann, http.MethodPost, "", `{}`).code) }
	late := d.as(bea, http.MethodPost, "", `{}`)
	assert.Equal(t, http.StatusConflict, late.code)
	assert.Contains(t, late.text, "Ann Reyes has this request now")
	require.Len(t, d.changes, 1)

	stale := d.as(bea, http.MethodPost, "", `{}`)
	assert.Equal(t, http.StatusConflict, stale.code, "bea's page still says nobody has it")
	assert.Contains(t, stale.text, "Ann Reyes")
	assert.Equal(t, http.StatusOK, d.as(bea, http.MethodPost, "", `{"held_by": "ann@example.com"}`).code, "bea sees that ann has it, and takes it from her")
	assert.Equal(t, http.StatusOK, d.as(bea, http.MethodPost, "", `{}`).code, "it is hers")
	assert.Len(t, d.changes, 2, "taking what is hers changes nothing")
}

func TestWhoMayBeHandedIt(t *testing.T) {
	d := newDesk(t)
	for name, person := range map[string]string{"may not decide it": cho, "unknown": "nobody@example.com", "of an external persona": vic} {
		got := d.as(ann, http.MethodPost, "", `{"person": "`+person+`"}`)
		assert.Equal(t, http.StatusUnprocessableEntity, got.code, name)
	}
	assert.Equal(t, http.StatusBadRequest, d.as(ann, http.MethodPost, "", `{"person": "bea@example.com", "note": "`+strings.Repeat("é", 501)+`"}`).code)
	assert.Equal(t, http.StatusOK, d.as(ann, http.MethodPost, "", `{"person": "bea@example.com", "note": "`+strings.Repeat("é", 500)+`"}`).code)
	assert.Len(t, d.changes, 1)

	got := d.as(ann, http.MethodGet, "/people", "")
	require.Equal(t, http.StatusOK, got.code)
	assert.Equal(t, []any{map[string]any{"email": ann, "name": "Ann Reyes"}, map[string]any{"email": bea, "name": "Bea Ito"}}, got.body["people"])
}

// TestWhoIsRefused: who may not read the request is told what they would be
// told of one that does not exist, on every route. Who reads it and may not
// decide it, and an agent of somebody who may, change nothing.
func TestWhoIsRefused(t *testing.T) {
	d := newDesk(t)
	d.on = waitson.ByName(waitson.Owner, "site", bea)
	routes := []struct{ method, below string }{{http.MethodGet, ""}, {http.MethodGet, "/people"}, {http.MethodPost, ""}, {http.MethodDelete, ""}, {http.MethodPost, "/remind"}}
	for _, r := range routes {
		of := d.ask(access.ContextWithUser(context.Background(), &access.User{Email: ann}), r.method, "approval/apr_none/holder"+r.below, "")
		got := d.as(eve, r.method, r.below, "")
		assert.Equal(t, http.StatusNotFound, got.code, r)
		assert.Equal(t, of.text, got.text, r)
		if r.method == http.MethodGet && r.below == "" {
			continue
		}
		assert.Equal(t, http.StatusForbidden, d.as(cho, r.method, r.below, "").code, r)
	}
	agent := selfcall.MarkTool(access.ContextWithUser(context.Background(), &access.User{Email: ann}))
	for _, r := range routes[2:] {
		got := d.ask(agent, r.method, "approval/apr_1/holder"+r.below, "")
		assert.Equal(t, http.StatusConflict, got.code, r)
		assert.Contains(t, got.text, "APPROVAL_REQUIRED", r)
	}
	assert.Equal(t, http.StatusOK, d.ask(agent, http.MethodGet, "approval/apr_1/holder", "").code, "an agent reads who has it")
	assert.Empty(t, d.changes)
	assert.Empty(t, d.handed)
	assert.Empty(t, d.remind)
}

// TestTheNote: what one person writes to another is for them and for whoever
// may decide the request, and in no audit record.
func TestTheNote(t *testing.T) {
	d := newDesk(t)
	require.Equal(t, http.StatusOK, d.as(ann, http.MethodPost, "", `{"person": "bea@example.com", "note": "`+note+`"}`).code)
	assert.NotContains(t, d.as(cho, http.MethodGet, "", "").text, note)
	require.Len(t, d.audit, 1)
	assert.NotContains(t, fmt.Sprintf("%+v", d.audit), note)
	ev := d.audit[0]
	assert.Equal(t, "waiting.hand", ev.ToolName)
	assert.Equal(t, map[string]any{"kind": "approval", "id": "apr_1", "person": bea}, ev.Parameters)
	assert.Equal(t, ann, ev.UserEmail)
	assert.True(t, ev.Success)

	d.as(ann, http.MethodDelete, "", "")
	require.Len(t, d.audit, 2)
	assert.False(t, d.audit[1].Success, "a refused change is recorded as one")
}

func TestEndedRequests(t *testing.T) {
	d := newDesk(t)
	d.ended = "This request was decided: ann@example.com approved it."
	for _, r := range []struct{ method, below string }{{http.MethodPost, ""}, {http.MethodDelete, ""}, {http.MethodPost, "/remind"}} {
		got := d.as(ann, r.method, r.below, "")
		assert.Equal(t, http.StatusConflict, got.code)
		assert.Contains(t, got.text, "approved it")
	}
	got := d.as(ann, http.MethodGet, "", "")
	assert.NotContains(t, got.body, "waits_on")
	assert.Empty(t, d.as(ann, http.MethodGet, "/people", "").body["people"])

	d = newDesk(t)
	d.between = func() { d.ended = "This request was decided: bea@example.com declined it." }
	got = d.as(ann, http.MethodPost, "", "")
	assert.Equal(t, http.StatusConflict, got.code, "it was decided while ann took it")
	assert.Contains(t, got.text, "declined it")
}

// TestOtherKinds: what is written to one person is nobody else's to answer,
// whether or not it exists.
func TestOtherKinds(t *testing.T) {
	d := newDesk(t)
	me := access.ContextWithUser(context.Background(), &access.User{Email: ann})
	for _, kind := range []string{"feedback", "mention", "validation"} {
		assert.Equal(t, http.StatusUnprocessableEntity, d.ask(me, http.MethodPost, kind+"/any/holder", "").code, kind)
	}
	assert.Equal(t, http.StatusNotFound, d.ask(me, http.MethodPost, "invoice/any/holder", "").code)
	assert.Equal(t, http.StatusUnauthorized, d.ask(context.Background(), http.MethodPost, "approval/apr_1/holder", "").code)
}

func TestRemindByHand(t *testing.T) {
	d := newDesk(t)
	assert.Equal(t, http.StatusConflict, d.as(ann, http.MethodPost, "/remind", "").code, "it waits on nobody by name")
	d.on = waitson.ByName(waitson.Owner, "site", bea)
	assert.Equal(t, http.StatusConflict, d.as(bea, http.MethodPost, "/remind", "").code, "it waits on bea")
	got := d.as(ann, http.MethodPost, "/remind", "")
	require.Equal(t, http.StatusOK, got.code, got.text)
	assert.Equal(t, []any{bea}, got.body["people"])
	require.Len(t, d.remind, 1)
	assert.Equal(t, Notice{To: bea, By: ann, ID: "apr_1", Title: "Release 7 of store-finder to prod", Path: "/approvals/apr_1"}, d.remind[0])
	again := d.as(ann, http.MethodPost, "/remind", "")
	assert.Equal(t, http.StatusTooManyRequests, again.code)
	assert.Contains(t, again.text, "Bea Ito was already reminded")
	assert.Len(t, d.remind, 1)

	d.person[bea] = time.Now().Add(-holding.Every)
	d.muted = true
	assert.Equal(t, http.StatusConflict, d.as(ann, http.MethodPost, "/remind", "").code)
	d.muted = false
	assert.Equal(t, http.StatusOK, d.as(ann, http.MethodPost, "/remind", "").code, "a reminder that reached nobody does not count")
	d.svc.Tell = nil
	d.person = map[string]time.Time{}
	assert.Equal(t, http.StatusConflict, d.as(ann, http.MethodPost, "/remind", "").code)
}

func TestRemindDue(t *testing.T) {
	ctx := context.Background()
	d := newDesk(t)
	due := func() int {
		t.Helper()
		require.NoError(t, d.svc.RemindDue(ctx))
		return len(d.remind)
	}
	d.since = time.Now().Add(-49 * time.Hour)
	assert.Zero(t, due(), "a request of the group is nobody's")
	d.on = waitson.ByName(waitson.Named, "", ann, bea)
	d.days.Remind = 0
	assert.Zero(t, due(), "0 is never")
	d.days.Remind = 3
	assert.Zero(t, due(), "2 days of 3")
	d.days.Remind = 2
	d.muted = true
	require.Equal(t, 2, due())
	d.muted, d.remind = false, nil
	require.Equal(t, 2, due(), "a reminder that reached nobody is sent again")
	assert.Empty(t, d.remind[0].By, "it is the platform's")
	assert.Equal(t, 2, due(), "each is reminded once")

	require.Equal(t, http.StatusOK, d.as(ann, http.MethodPost, "", `{"person": "bea@example.com"}`).code)
	d.once = map[string]bool{}
	assert.Equal(t, 2, due(), "it is bea's since now")
	d.changes[0].At = time.Now().Add(-49 * time.Hour)
	assert.Equal(t, 3, due())
	d.ended, d.once = "decided", map[string]bool{}
	assert.Equal(t, 3, due())
}

// kindOf is a kind with several requests that wait as the desk's does.
type kindOf struct {
	*desk
	ids []string
	// broken is the request that cannot be described, or "all" for a kind
	// that cannot be read.
	broken string
}

func (k kindOf) Pending(context.Context) (out []Request, err error) {
	if k.broken == "all" {
		return nil, errors.New("table missing")
	}
	for _, id := range k.ids {
		out = append(out, Request{ID: id, Asked: k.asked()})
	}
	return out, nil
}

func (k kindOf) Say(_ context.Context, id string) (title, path string, err error) {
	if id == k.broken {
		return "", "", errors.New("no such item")
	}
	return id, "/" + id, nil
}

// TestOneReminderThatFails: a kind that cannot be read, a request that cannot
// be described and a person who cannot be reminded keep nobody else from being
// reminded, and each is in the error.
func TestOneReminderThatFails(t *testing.T) {
	d := newDesk(t)
	d.on, d.since, d.lost = waitson.ByName(waitson.Named, "", ann, bea), time.Now().Add(-72*time.Hour), ann
	d.svc.Add("a-broken", kindOf{desk: d, broken: "all"})
	d.svc.Add(holding.KindApproval, kindOf{desk: d, ids: []string{"apr_1", "apr_2", "apr_3"}, broken: "apr_1"})
	err := d.svc.RemindDue(context.Background())
	for _, what := range []string{"a-broken", "table missing", "apr_1", "no such item", "apr_2", "apr_3", "connection lost"} {
		assert.ErrorContains(t, err, what)
	}
	got := make([]string, 0, len(d.remind))
	for _, n := range d.remind {
		got = append(got, n.ID+" "+n.To)
	}
	assert.Equal(t, []string{"apr_2 " + bea, "apr_3 " + bea}, got)

	d.once, d.remind = map[string]bool{}, nil
	stopped, stop := context.WithCancel(context.Background())
	stop()
	_ = d.svc.RemindDue(stopped)
	assert.Empty(t, d.remind, "a platform that stops reminds nobody")
}

// TestReminders: the timer reminds, and ends when it is stopped.
func TestReminders(t *testing.T) {
	d := newDesk(t)
	told := make(chan string, 1)
	d.svc.Tell = tells(func(n Notice) { told <- n.To })
	d.on, d.since = waitson.ByName(waitson.Owner, "site", bea), time.Now().Add(-72*time.Hour)
	stop := d.svc.StartReminders(context.Background(), time.Millisecond)
	select {
	case who := <-told:
		assert.Equal(t, bea, who)
	case <-time.After(10 * time.Second):
		t.Error("nobody was reminded")
	}
	stop()
	var none *Service // a deployment without a database
	none.StartReminders(context.Background(), 0)()
	none.Add("approval", d)
	none.Register(http.NewServeMux(), nil)
}

type tells func(Notice)

func (tells) Handed(context.Context, Notice) bool { return true }

func (tells) Unhanded(context.Context, string) {}

func (f tells) Reminder(_ context.Context, n Notice) bool {
	f(n)
	return true
}

// TestWhatFailed: a store or a directory that fails changes nothing, and what
// went wrong inside is not in the answer.
func TestWhatFailed(t *testing.T) {
	d := newDesk(t)
	d.svc.People = func(context.Context) (map[string]Person, error) {
		return nil, errors.New("connection refused at 10.0.0.5")
	}
	for _, r := range []struct{ method, below string }{{http.MethodPost, ""}, {http.MethodDelete, ""}, {http.MethodGet, "/people"}} {
		got := d.as(ann, r.method, r.below, "")
		assert.Equal(t, http.StatusInternalServerError, got.code)
		assert.NotContains(t, got.text, "10.0.0.5")
	}
	assert.Equal(t, http.StatusBadRequest, d.as(ann, http.MethodPost, "", "{").code)
}
