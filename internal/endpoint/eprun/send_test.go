package eprun

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
)

// memSent keeps sendings and names as epsent.Store does.
type memSent struct {
	mu     sync.Mutex
	state  map[string]epform.SendState
	began  map[string]time.Time
	titles []string
	err    error
}

func newSent() *memSent {
	return &memSent{state: map[string]epform.SendState{}, began: map[string]time.Time{}}
}

func (m *memSent) Begin(ctx context.Context, _, id string) (epform.Sending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := errors.Join(ctx.Err(), m.err); err != nil {
		return epform.Sending{}, fmt.Errorf("noting it: %w", err)
	}
	was, ok := m.state[id]
	switch {
	case !ok:
		m.began[id] = time.Unix(1_800_000_000, 0)
	case was != epform.SendAccepted:
		return epform.Sending{State: was}, nil
	}
	m.state[id] = epform.SendRunning
	return epform.Sending{State: was, Received: m.began[id], Began: m.began[id]}, nil
}

func (m *memSent) Known(ctx context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	as := m.state[id]
	known := as == epform.SendArrived || as == epform.SendAccepted
	if err := errors.Join(ctx.Err(), m.err); err != nil {
		return known, fmt.Errorf("looking for it: %w", err)
	}
	return known, nil
}

func (m *memSent) End(ctx context.Context, id string, began time.Time, as epform.SendState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := errors.Join(ctx.Err(), m.err); err != nil {
		return fmt.Errorf("noting its end: %w", err)
	}
	if !began.Equal(m.began[id]) {
		return nil
	}
	if m.state[id] = as; as == epform.SendFresh {
		delete(m.state, id)
	}
	return nil
}

func (m *memSent) fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

func (m *memSent) states() map[string]epform.SendState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.state)
}

func (m *memSent) KeepTitle(ctx context.Context, _, title string) error {
	if ctx.Err() != nil {
		return fmt.Errorf("the call ended: %w", ctx.Err())
	}
	m.titles = append(m.titles, title)
	return m.err
}

const aSending = "a-text-the-page-made-up"

// sender is a form somebody was shown: what is remembered of its sendings, what
// reached its source, and post, which sends answers under a sending's name.
type sender struct {
	*fixture
	kept *memSent
	d    *deliveries
	post func(send, email string) (Response, map[string]any)
}

func sendFixture(t *testing.T) sender {
	t.Helper()
	f, now, d := storingFixture(t)
	kept := newSent()
	f.runner.Sent = kept
	_, token := showForm(t, f, map[string][]string{"customer": {"c-7"}})
	*now = now.Add(5 * time.Second)
	return sender{fixture: f, kept: kept, d: d, post: func(send, email string) (Response, map[string]any) {
		resp := f.serve(t, Request{
			Method: "POST", Header: http.Header{"Content-Type": {"application/json"}, epform.SendHeader: {send}},
			Body: []byte(`{"email":"` + email + `","customer":"c-7","form_token":"` + token + `"}`),
		})
		return resp, decode(t, resp.Body)
	}}
}

// #3534: answers sent twice under one name count once, and both times the
// person gets the same number, which begins the stored submission's id.
func TestSend_TwiceCountsOnce(t *testing.T) {
	s := sendFixture(t)
	resp, first := s.post(aSending, "own@example.com")
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	require.Len(t, s.d.events, 1)
	assert.Equal(t, epform.SendNumber(s.d.events[0].EventID), first["number"])
	assert.Equal(t, byCode, first["confirmation"])

	resp, second := s.post(aSending, "own@example.com")
	require.Equal(t, http.StatusOK, resp.Status)
	assert.Equal(t, first["number"], second["number"])
	assert.Equal(t, bySpec, second["confirmation"], "what form_submit said is not kept: it can repeat an answer")
	assert.Len(t, s.d.events, 1)

	_, third := s.post("another-text-of-the-page", "own@example.com")
	assert.NotEqual(t, first["number"], third["number"])
	_, unnamed := s.post("", "own@example.com")
	assert.NotEmpty(t, unnamed["number"], "a submission that names no sending has a number too")
	assert.Len(t, s.d.events, 3)
}

// #3534: a sending that was refused can be sent again, and one still being
// answered says so.
func TestSend_OnlyWhatArrivedIsKept(t *testing.T) {
	s := sendFixture(t)
	resp, _ := s.post(aSending, "taken@example.com")
	require.Equal(t, http.StatusUnprocessableEntity, resp.Status)
	assert.Empty(t, s.kept.states())

	resp, _ = s.post(aSending, "ann@example.com")
	require.Equal(t, http.StatusOK, resp.Status)
	for id := range s.kept.state {
		s.kept.state[id] = epform.SendRunning
	}
	resp, out := s.post(aSending, "ann@example.com")
	assert.Equal(t, http.StatusConflict, resp.Status)
	assert.Equal(t, "arriving", out["reason"])
	assert.Len(t, s.d.events, 1)

	s.kept.fail(errors.New("no database"))
	resp, _ = s.post("another-text-of-the-page", "ann@example.com")
	assert.Equal(t, http.StatusServiceUnavailable, resp.Status)
	assert.NotEmpty(t, s.bindings.failures)
}

// #3534: answers that were changed before they were sent again are other
// answers, though the page names them as before.
func TestSend_ChangedAnswersAreOtherAnswers(t *testing.T) {
	s := sendFixture(t)
	_, first := s.post(aSending, "ann@example.com")
	_, second := s.post(aSending, "bea@example.com")
	assert.NotEqual(t, first["number"], second["number"])
	require.Len(t, s.d.events, 2)
	assert.Contains(t, string(s.d.events[1].Payload), "bea@example.com")
}

const (
	bySpec = "Thanks, we will write back."
	byCode = "Welcome c-7"
)

// #3534: answers form_submit accepted and that could not be stored are stored
// when they are sent again. form_submit does not run for them a second time, and
// they carry the time they were first sent.
func TestSend_WhatWasNotStoredIsStoredLater(t *testing.T) {
	s := sendFixture(t)
	s.d.err = errors.New("the receiver is down")
	for range 2 {
		resp, _ := s.post(aSending, "ann@example.com")
		require.Equal(t, http.StatusServiceUnavailable, resp.Status)
		states := s.kept.states()
		assert.Len(t, states, 1, "the sending is remembered")
		for _, state := range states {
			assert.Equal(t, epform.SendAccepted, state)
		}
	}
	assert.Len(t, s.bindings.failures, 2, "whoever runs the form sees both")
	s.d.err = nil

	resp, out := s.post(aSending, "ann@example.com")
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	assert.Equal(t, bySpec, out["confirmation"], "form_submit did not run again")
	require.Len(t, s.d.events, 1)
	assert.Equal(t, epform.SendNumber(s.d.events[0].EventID), out["number"])
	assert.Equal(t, time.Unix(1_800_000_000, 0).UTC(), s.d.events[0].ReceivedAt)

	resp, _ = s.post(aSending, "ann@example.com")
	assert.Equal(t, http.StatusOK, resp.Status)
	assert.Len(t, s.d.events, 1)
}

// #3534: while the database is away nobody can note how a sending ended. It is
// noted once the database is back, and until then the answers count as being
// received: form_submit does not run for them twice.
func TestSend_TheDatabaseGoesAwayWhileItRuns(t *testing.T) {
	for name, deliver := range map[string]error{"stored": nil, "not stored": errors.New("the receiver is down")} {
		t.Run(name, func(t *testing.T) {
			s := sendFixture(t)
			s.runner.noteEvery = time.Millisecond
			s.d.err = deliver
			s.d.during = func() { s.kept.fail(errors.New("no database")) }
			resp, _ := s.post(aSending, "ann@example.com")
			want := http.StatusOK
			if deliver != nil {
				want = http.StatusServiceUnavailable
			}
			require.Equal(t, want, resp.Status)
			resp, _ = s.post(aSending, "ann@example.com")
			assert.Equal(t, http.StatusServiceUnavailable, resp.Status, "the answers stay on the page")

			s.d.err, s.d.during = nil, nil
			s.kept.fail(nil)
			var out map[string]any
			require.Eventually(t, func() bool {
				resp, out = s.post(aSending, "ann@example.com")
				return resp.Status == http.StatusOK
			}, 10*time.Second, 2*time.Millisecond)
			assert.Equal(t, bySpec, out["confirmation"], "form_submit ran once")
			assert.Len(t, s.d.events, 1)
		})
	}
}

// #3534: a browser that goes away while its answers are being received does not
// stop them: it sends them again, and they count once.
func TestSend_GoesOnWithoutTheBrowser(t *testing.T) {
	s := sendFixture(t)
	target, err := s.runner.Resolve(t.Context(), "orders")
	require.NoError(t, err)
	gone, cancel := context.WithCancel(t.Context())
	s.kept.began = map[string]time.Time{}
	s.runner.Sent = leaving{s.kept, cancel}

	_, token := showForm(t, s.fixture, map[string][]string{"customer": {"c-7"}})
	s.runner.Now = func() time.Time { return time.Unix(1_800_000_100, 0) }
	resp := s.runner.Serve(gone, target, Request{
		Method: "POST", Header: http.Header{"Content-Type": {"application/json"}, epform.SendHeader: {aSending}},
		Body: []byte(`{"email":"ann@example.com","customer":"c-7","form_token":"` + token + `"}`),
	})
	require.Error(t, gone.Err())
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	require.Len(t, s.d.events, 1)
	resp, out := s.post(aSending, "ann@example.com")
	require.Equal(t, http.StatusOK, resp.Status)
	assert.Equal(t, bySpec, out["confirmation"])
	assert.Len(t, s.d.events, 1)
}

// leaving is a browser that goes away once its answers began to be received.
type leaving struct {
	*memSent
	leave func()
}

func (l leaving) Begin(ctx context.Context, endpoint, id string) (epform.Sending, error) {
	defer l.leave()
	return l.memSent.Begin(ctx, endpoint, id)
}

// Answers whose sending has no name are stored too, once form_submit accepted
// them, though whoever sent them has gone.
func TestSubmit_IsStoredWithoutTheBrowser(t *testing.T) {
	f, _, d := storingFixture(t)
	target, err := f.runner.Resolve(t.Context(), "orders")
	require.NoError(t, err)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	resp, err := f.runner.submitResponse(gone, submission{target: target, values: map[string]any{"email": "ann@example.com"}})(starlark.None)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.Status)
	assert.Len(t, d.events, 1)
}

// #3534: the page is told why a submission was refused, and how long to wait.
func TestSend_ARefusalSaysWhy(t *testing.T) {
	f, _ := formFixture(t)
	_, token := showForm(t, f, nil)
	_, out := submitForm(t, f, "application/json", `{"email":"ann@example.com","form_token":"`+token+`"}`)
	assert.Equal(t, epform.ReasonEarly, out["reason"])
	assert.InDelta(t, epform.DefaultMinFillSeconds, out["wait_seconds"], 0)
	_, out = submitForm(t, f, "application/json", `{"form_token":"x"}`)
	assert.Equal(t, epform.ReasonToken, out["reason"])
}

const namedForm = `
def form_spec(req):
    """A form with a name."""
    return {"title": "Report a damaged delivery", "introduction": "Tell us at once.", "fields": [{"name": "a", "type": "text"}]}

def form_submit(req, values):
    """Accepts."""
    return None
`

// #3534: the name a form gives itself is kept once, and only from what
// everybody is shown.
func TestNamed(t *testing.T) {
	f := newFixture(t, namedForm)
	kept := newSent()
	f.runner.FormKey, f.runner.Sent = formKey, kept
	target, err := f.runner.Resolve(t.Context(), "orders")
	require.NoError(t, err)
	show := func(target *Target, req Request) {
		t.Helper()
		req.Method = "GET"
		require.Equal(t, http.StatusOK, f.runner.Serve(t.Context(), target, req).Status)
	}
	show(target, Request{})
	assert.Empty(t, kept.titles, "a form for signed-in people names nothing to others")

	target.Binding.AuthMode = "public"
	target.public = target
	show(target, Request{})
	assert.Empty(t, kept.titles, "nor does a version nobody approved")
	target.stamp.ApprovedVersion = target.Version.Version
	for what, req := range map[string]Request{
		"a person": {Caller: &Caller{UserID: "u-ann", Email: "ann@example.com"}},
		"a query":  {Query: map[string][]string{"who": {"ann"}}},
		"a cookie": {Cookies: map[string]string{"who": "ann"}},
	} {
		show(target, req)
		assert.Empty(t, kept.titles, "the name may be meant for one person: "+what)
	}
	show(target.in(&appenv.Script{Environment: "test", Last: false}), Request{})
	assert.Empty(t, kept.titles, "an environment before the last names nothing")
	show(target, Request{})
	show(target, Request{})
	assert.Equal(t, []string{"Report a damaged delivery"}, kept.titles)
}

// Answers that arrived are answered as arrived also when the form was shown more
// than a day ago (#3584): "load it again" would make them count twice. Others are
// refused as before.
func TestSend_ArrivedIsSaidAfterTheFormGrewOld(t *testing.T) {
	f, now, d := storingFixture(t)
	kept := newSent()
	f.runner.Sent = kept
	_, token := showForm(t, f, map[string][]string{"customer": {"c-7"}})
	*now = now.Add(5 * time.Second)
	post := func(send, email string) (Response, map[string]any) {
		resp := f.serve(t, Request{
			Method: "POST", Header: http.Header{"Content-Type": {"application/json"}, epform.SendHeader: {send}},
			Body: []byte(`{"email":"` + email + `","customer":"c-7","form_token":"` + token + `"}`),
		})
		return resp, decode(t, resp.Body)
	}
	resp, first := post(aSending, "ann@example.com")
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))

	*now = now.Add(epform.TokenTTL + time.Hour)
	resp, late := post(aSending, "ann@example.com")
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	assert.Equal(t, first["number"], late["number"])
	assert.Len(t, d.events, 1)
	for name, tc := range map[string][2]string{
		"other answers":   {aSending, "bob@example.com"},
		"another sending": {"another-text-of-the-page", "ann@example.com"},
		"no sending":      {"", "ann@example.com"},
		"a wrong answer":  {aSending, "no address"},
	} {
		resp, out := post(tc[0], tc[1])
		assert.Equal(t, http.StatusBadRequest, resp.Status, name)
		assert.Equal(t, epform.ReasonOld, out["reason"], name)
	}
	kept.fail(errors.New("down"))
	resp, out := post(aSending, "ann@example.com")
	assert.Equal(t, http.StatusBadRequest, resp.Status)
	assert.Equal(t, epform.ReasonOld, out["reason"], "what cannot be looked up is not said to have arrived")
	assert.Len(t, d.events, 1)
}

// leavingDuring is a browser that goes away while its sending is being noted.
type leavingDuring struct {
	*memSent
	leave func()
}

func (l leavingDuring) Begin(ctx context.Context, endpoint, id string) (epform.Sending, error) {
	l.leave()
	s, err := l.memSent.Begin(context.WithoutCancel(ctx), endpoint, id)
	if err := errors.Join(err, ctx.Err()); err != nil {
		return s, fmt.Errorf("the browser left: %w", err)
	}
	return s, nil
}

// A sending written down as its browser leaves is answered to its end (#3584):
// left there it would refuse the person's next tries for ten minutes.
func TestSend_TheBrowserLeavesWhileItIsNoted(t *testing.T) {
	s := sendFixture(t)
	gone, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.runner.Sent = leavingDuring{s.kept, cancel}
	target, err := s.runner.Resolve(t.Context(), "orders")
	require.NoError(t, err)
	_, token := showForm(t, s.fixture, map[string][]string{"customer": {"c-7"}})
	s.runner.Now = laterThan(s.runner.Now)
	resp := s.runner.Serve(gone, target, Request{
		Method: "POST", Header: http.Header{"Content-Type": {"application/json"}, epform.SendHeader: {aSending}},
		Body: []byte(`{"email":"ann@example.com","customer":"c-7","form_token":"` + token + `"}`),
	})
	require.Error(t, gone.Err())
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	assert.Len(t, s.d.events, 1)
	for _, as := range s.kept.states() {
		assert.Equal(t, epform.SendArrived, as)
	}
}

func laterThan(now func() time.Time) func() time.Time {
	return func() time.Time { return now().Add(5 * time.Second) }
}
