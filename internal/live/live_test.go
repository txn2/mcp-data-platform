package live

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/instanceheader"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
)

// page is a stream as a test reads it.
type page struct {
	t      *testing.T
	events chan Event
	// raw is everything that was sent, for what must not be in it.
	mu     sync.Mutex
	raw    strings.Builder
	closed chan struct{}
	close  func()
}

// world is a hub with a judge that a test decides.
type world struct {
	hub    *Hub
	srv    *httptest.Server
	client *http.Client
	// refused is the sessions the gate does not admit, and closed the items and the
	// notifications a person may not know of.
	mu             sync.Mutex
	refused, shut  map[string]bool
	judged, broken atomic.Int32
	since          []int64
	ends           time.Duration
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	t.Cleanup(func() { _ = db.Close() })
	w := &world{hub: New(db, ""), client: http.DefaultClient, refused: map[string]bool{}, shut: map[string]bool{}}
	is := func(m map[string]bool, key string) bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return m[key]
	}
	w.hub.Judged(Judge{
		Discussion: func(ctx context.Context, item string, _ []string) (bool, error) {
			w.judged.Add(1)
			if w.broken.Load() > 0 {
				return false, errors.New("the database is away")
			}
			who, _ := ctx.Value(whoKey{}).(string)
			return !is(w.shut, who+" "+item), nil
		},
		Chat: func(ctx context.Context, chat string) (bool, error) {
			w.judged.Add(1)
			who, _ := ctx.Value(whoKey{}).(string)
			return !is(w.shut, who+" "+chat), nil
		},
		Note: func(_ context.Context, _ string, id int64, alert bool) (inbox, alerts bool, err error) {
			w.judged.Add(1)
			return id < 900, alert && id < 500, nil
		},
		// As the Inbox, which shows nothing to a request that nobody signed.
		Since: func(ctx context.Context, person string, _ time.Duration, _ int) ([]int64, error) {
			if ctx.Value(whoKey{}) != person {
				return nil, nil
			}
			return w.since, nil
		},
	})
	api := &API{
		Hub: w.hub,
		Wrap: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				who := r.Header.Get("X-Who")
				if who == "" || is(w.refused, who) {
					rw.Header().Set("Content-Type", "text/html")
					http.Error(rw, "<b>"+r.URL.RawQuery+"</b>", http.StatusUnauthorized)
					return
				}
				rw.Header().Set(instanceheader.BuildHeader, "v1.2.3")
				rw.Header().Set("Content-Type", "text/html")
				next.ServeHTTP(rw, r.WithContext(context.WithValue(r.Context(), whoKey{}, who)))
			})
		},
		Who: func(r *http.Request) Caller {
			c := Caller{Person: r.Header.Get("X-Who"), Session: r.Header.Get("X-Session"), Computer: "a Mac"}
			if w.ends > 0 {
				c.Ends = time.Now().Add(w.ends)
			}
			return c
		},
	}
	mux := http.NewServeMux()
	api.Mount(mux)
	w.srv = httptest.NewServer(mux)
	t.Cleanup(func() { w.hub.Close(); w.srv.Close() })
	return w
}

type whoKey struct{}

func (w *world) set(m map[string]bool, key string, to bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	m[key] = to
}

func (w *world) request(t *testing.T, who, session, query string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.srv.URL+Path+"?"+query, http.NoBody)
	require.NoError(t, err)
	req.Header.Set("X-Who", who)
	req.Header.Set("X-Session", session)
	return req
}

// refusal asks for a stream that is not opened.
func (w *world) refusal(t *testing.T, who, session, query string) (status int, kind, body string) {
	t.Helper()
	res, err := w.client.Do(w.request(t, who, session, query))
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	said, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, res.Header.Get("Content-Type"), string(said)
}

// refusedWith is the status alone.
func (w *world) refusedWith(t *testing.T, who, session, query string) int {
	t.Helper()
	status, _, _ := w.refusal(t, who, session, query)
	return status
}

func (w *world) open(t *testing.T, who, session, query string) *page {
	t.Helper()
	res, err := w.client.Do(w.request(t, who, session, query))
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
	require.Contains(t, res.Header.Get("Cache-Control"), "no-transform")
	require.Equal(t, "v1.2.3", res.Header.Get(instanceheader.BuildHeader), "an open page learns of a new build")
	p := &page{t: t, events: make(chan Event, 64), closed: make(chan struct{}), close: func() { _ = res.Body.Close() }}
	go func() {
		defer close(p.closed)
		lines := bufio.NewScanner(res.Body)
		for lines.Scan() {
			p.mu.Lock()
			_, _ = p.raw.WriteString(lines.Text() + "\n")
			p.mu.Unlock()
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				var e Event
				if json.Unmarshal([]byte(data), &e) == nil {
					p.events <- e
				}
			}
		}
	}()
	p.want(Event{Kind: KindReady})
	return p
}

func (p *page) want(events ...Event) {
	p.t.Helper()
	for _, want := range events {
		select {
		case got := <-p.events:
			require.Equal(p.t, want, got)
		case <-time.After(5 * time.Second):
			p.t.Fatalf("nothing came; want %+v", want)
		}
	}
}

// quiet waits long enough for what a change would have sent.
func (p *page) quiet() {
	p.t.Helper()
	select {
	case got := <-p.events:
		p.t.Fatalf("an event that should not have come: %+v", got)
	case <-time.After(3 * settle):
	}
}

func (p *page) gone() {
	p.t.Helper()
	select {
	case <-p.closed:
	case <-time.After(5 * time.Second):
		p.t.Fatal("the stream is still open")
	}
}

func (h *Hub) told(c change) {
	b, _ := json.Marshal(c)
	h.Receive(string(b))
}

const item = "knowledge_page:k1"

var said = Event{Kind: KindDiscussion, ID: item}

func TestWhoIsToldWhat(t *testing.T) {
	w := newWorld(t)
	dana := w.open(t, "dana@example.com", "s1", "watch="+item)
	app := w.open(t, "dana@example.com", "s2", "app=1")
	sam := w.open(t, "sam@example.com", "s3", "watch="+item+"&watch="+item+"&watch=asset:a1")

	w.hub.told(change{On: item, Thread: "t1"})
	w.hub.told(change{On: item, Thread: "t2"})
	dana.want(said)
	sam.want(said)
	for _, p := range []*page{dana, app, sam} {
		p.quiet() // two messages at once are one event, and only for who watches
	}

	w.hub.told(change{To: "dana@example.com", Note: 7})
	dana.want(Event{Kind: KindInbox})
	app.want(Event{Kind: KindInbox}, Event{Kind: KindAlert, ID: "7"})
	w.hub.told(change{To: "dana@example.com", Note: 600}) // in the Inbox, and no alert
	app.want(Event{Kind: KindInbox})
	dana.want(Event{Kind: KindInbox})
	w.hub.told(change{To: "dana@example.com", Note: 950}) // not in the Inbox
	w.hub.told(change{To: "dana@example.com"})            // read somewhere
	dana.want(Event{Kind: KindInbox})
	app.want(Event{Kind: KindInbox})
	dana.quiet()
	app.quiet()
	sam.quiet()

	w.hub.Receive("not json")
	w.hub.Receive(`{"from":"a later release"}`)
	w.hub.Missed()
	for _, p := range []*page{dana, app, sam} {
		p.want(Event{Kind: KindAgain})
	}
}

// TestNothingShowsAGap: what a person may not know of leaves no trace, and what is
// sent is a kind and an id.
func TestNothingShowsAGap(t *testing.T) {
	w := newWorld(t)
	w.set(w.shut, "sam@example.com "+item, true)
	sam := w.open(t, "sam@example.com", "s", "app=1&watch="+item+"&watch=asset:a1")
	w.hub.told(change{On: item, Thread: "secret-thread"})
	sam.quiet()
	w.hub.told(change{On: "asset:a1", Thread: "secret-thread"})
	w.hub.told(change{To: "sam@example.com", Note: 3})
	sam.want(Event{Kind: KindInbox}, Event{Kind: KindDiscussion, ID: "asset:a1"}, Event{Kind: KindAlert, ID: "3"})
	sam.mu.Lock()
	defer sam.mu.Unlock()
	for line := range strings.Lines(sam.raw.String()) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ":") {
			assert.Contains(t, []string{"", ":"}, line, "a comment says nothing")
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		require.True(t, ok, "only data lines: %q", line)
		var holds map[string]string
		require.NoError(t, json.Unmarshal([]byte(data), &holds))
		for k := range holds {
			assert.Contains(t, []string{"kind", "id"}, k)
		}
	}
	assert.NotContains(t, sam.raw.String(), "secret-thread")
	assert.NotContains(t, sam.raw.String(), "sam@example.com")
}

// TestAccessIsJudgedWhenItIsSent: losing the item ends what is told of it and
// leaves the stream, and losing the session ends the stream before anything is
// sent.
func TestAccessIsJudgedWhenItIsSent(t *testing.T) {
	w := newWorld(t)
	sam := w.open(t, "sam@example.com", "s", "watch="+item)
	w.hub.told(change{On: item, Thread: "t"})
	sam.want(said)
	w.set(w.shut, "sam@example.com "+item, true)
	w.hub.told(change{On: item, Thread: "t"})
	sam.quiet()
	w.hub.told(change{To: "sam@example.com", Note: 1})
	sam.want(Event{Kind: KindInbox})

	w.set(w.refused, "sam@example.com", true)
	before := w.judged.Load()
	w.hub.told(change{To: "sam@example.com", Note: 2})
	sam.gone()
	assert.Empty(t, sam.events)
	assert.Equal(t, before, w.judged.Load(), "nothing is asked for a session that ended")
	status, kind, body := w.refusal(t, "sam@example.com", "s", "note=1")
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Equal(t, "application/problem+json", kind)
	assert.Contains(t, body, "live updates were refused: Unauthorized")
	assert.NotContains(t, body, "note=1", "what the gate wrote is not passed on")
}

// TestAQuietStreamStaysOpenOverHTTP2: a platform that serves TLS itself speaks HTTP/2,
// where a write deadline that was left behind ends the stream when it passes.
func TestAQuietStreamStaysOpenOverHTTP2(t *testing.T) {
	was := writeWithin
	writeWithin = 100 * time.Millisecond
	t.Cleanup(func() { writeWithin = was })
	w := newWorld(t)
	plain := w.srv
	var second atomic.Bool
	w.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		second.Store(r.ProtoMajor == 2)
		plain.Config.Handler.ServeHTTP(rw, r)
	}))
	plain.Close()
	w.srv.EnableHTTP2 = true
	w.srv.StartTLS()
	w.client = w.srv.Client()

	sam := w.open(t, "sam@example.com", "s", "watch="+item)
	require.True(t, second.Load(), "the test speaks HTTP/2")
	select {
	case <-sam.closed:
		t.Fatal("a stream that says nothing was ended")
	case <-time.After(5 * writeWithin):
	}
	w.hub.told(change{On: item, Thread: "t"})
	sam.want(said)
}

func TestWhatCannotBeJudgedEndsTheStream(t *testing.T) {
	w := newWorld(t)
	sam := w.open(t, "sam@example.com", "s", "watch="+item)
	w.broken.Store(1)
	w.hub.told(change{On: item, Thread: "t"})
	sam.gone()
	assert.Empty(t, sam.events)
}

func TestAStreamEndsWithItsSession(t *testing.T) {
	w := newWorld(t)
	one, two := w.open(t, "dana@example.com", "s1", ""), w.open(t, "dana@example.com", "s2", "")
	w.hub.told(change{Ended: "s1"}) // signed out on another replica
	one.gone()
	two.quiet()

	w.ends = 200 * time.Millisecond
	three := w.open(t, "dana@example.com", "s3", "")
	three.gone() // at the end its cookie has
	two.quiet()

	w.hub.Close()
	two.gone()
	assert.Equal(t, http.StatusServiceUnavailable, w.refusedWith(t, "dana@example.com", "s2", ""), "a replica that stops opens no more")
}

func TestSignOutEndsTheStreamsOfItsSession(t *testing.T) {
	w := newWorld(t)
	p := w.open(t, "dana@example.com", "s1", "")
	signOut := w.hub.OnSignOut(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusFound) },
		func(*http.Request) (string, time.Time) { return "s1", time.Time{} })
	rec := httptest.NewRecorder()
	signOut(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/portal/auth/logout", http.NoBody))
	assert.Equal(t, http.StatusFound, rec.Code, "also when the other replicas could not be told")
	p.gone()

	var none *Hub
	rec = httptest.NewRecorder()
	none.OnSignOut(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusFound) },
		func(*http.Request) (string, time.Time) { return "", time.Time{} })(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
	assert.Equal(t, http.StatusFound, rec.Code)
	none.Start(t.Context())()
	none.Close()
}

func TestHowManyAPersonHolds(t *testing.T) {
	w := newWorld(t)
	pages := make([]*page, maxOpen)
	for i := range pages {
		pages[i] = w.open(t, "dana@example.com", "s", "")
	}
	assert.Equal(t, http.StatusTooManyRequests, w.refusedWith(t, "dana@example.com", "s", ""))
	w.open(t, "sam@example.com", "s", "")
	pages[0].close()
	assert.Eventually(t, func() bool {
		w.hub.mu.Lock()
		defer w.hub.mu.Unlock()
		return len(w.hub.streams["dana@example.com"]) == maxOpen-1
	}, 5*time.Second, 5*time.Millisecond)
	w.open(t, "dana@example.com", "s", "")
}

func TestWhatAStreamIsRefusedFor(t *testing.T) {
	w := newWorld(t)
	for _, q := range []string{"watch=nothing", "watch=:k1", "watch=asset:", "watch=asset:" + strings.Repeat("a", maxWatchedID), strings.Repeat("watch=asset:a&", maxWatched+1)} {
		assert.Equal(t, http.StatusBadRequest, w.refusedWith(t, "dana@example.com", "s", q), q)
	}
	// A script or a tool that calls the portal's API would wait for an end that
	// does not come.
	inside := httptest.NewRequestWithContext(t.Context(), http.MethodGet, Path, http.NoBody)
	inside.Header.Set("X-Who", "dana@example.com")
	inside = inside.WithContext(selfcall.MarkTool(inside.Context()))
	rec := httptest.NewRecorder()
	w.srv.Config.Handler.ServeHTTP(rec, inside)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// TestTooMuchIsReadAgain: a stream holds so much and no more, and says so by one
// event.
func TestTooMuchIsReadAgain(t *testing.T) {
	s := newStream()
	for i := range int64(maxNotes + 5) {
		s.noted(i)
	}
	p := s.take()
	assert.Len(t, p.notes, maxNotes)
	assert.True(t, p.again)
	for i := range maxThreads + 5 {
		s.said(item, strings.Repeat("t", i+1))
	}
	p = s.take()
	assert.Len(t, p.items[item], maxThreads)
	assert.True(t, p.again)
	p = s.take()
	assert.False(t, p.again)
	assert.Empty(t, p.notes)
}

// TestANotificationWaitsForTheInbox: one that is written with a wait is told when
// the wait is over, one whose wait begins again once, and one shown early at once.
func TestANotificationWaitsForTheInbox(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New(nil, "")
		s := newStream()
		s.person = "dana@example.com"
		require.NoError(t, h.add(s))
		noted := func() []int64 {
			synctest.Wait()
			return slices.Sorted(maps.Keys(s.take().notes))
		}
		h.told(change{To: s.person, Note: 1, WaitMS: 60_000})
		h.told(change{To: s.person, Note: 2, WaitMS: 60_000})
		time.Sleep(30 * time.Second)
		assert.Empty(t, noted())
		h.told(change{To: s.person, Note: 1, WaitMS: 60_000})
		h.told(change{To: s.person, Note: 2})
		assert.Equal(t, []int64{2}, noted())
		time.Sleep(40 * time.Second)
		assert.Empty(t, noted())
		time.Sleep(21 * time.Second)
		assert.Equal(t, []int64{1}, noted())
		assert.Empty(t, h.due)

		h.told(change{To: s.person, Note: 3, WaitMS: 60_000})
		h.Close()
		h.told(change{To: s.person, Note: 4, WaitMS: 60_000})
		assert.Empty(t, h.due)
		time.Sleep(2 * time.Minute)
		assert.Empty(t, noted())
	})
}

func TestTheAppIsToldOfWhatItMissed(t *testing.T) {
	w := newWorld(t)
	w.since = []int64{8, 5}
	p := w.open(t, "dana@example.com", "s", "app=1&away=40")
	p.want(Event{Kind: KindInbox}, Event{Kind: KindAlert, ID: "5"}, Event{Kind: KindAlert, ID: "8"})
	w.open(t, "dana@example.com", "s", "app=1").quiet()
	w.open(t, "dana@example.com", "s", "away=40").quiet()
	for q, want := range map[string]time.Duration{"": 0, "x": 0, "-4": 0, "40": 40 * time.Second, "999999999999": maxAway} {
		assert.Equal(t, want, away(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?away="+q, http.NoBody)), q)
	}
}
