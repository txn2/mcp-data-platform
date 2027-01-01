//go:build integration

package livewire

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/live"
	"github.com/txn2/mcp-data-platform/internal/notification/desktopalerts"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

const (
	page  = "knowledge_page:k1"
	ours  = "knowledge_page:k2"
	noted = `{"kind":"mention","actor":"sam@example.com","item_title":"Quarterly numbers","message":"see the third table","link":"https://data.example.com/portal/knowledge/k1#th-1"}`
)

// replicas is two servers on one database, as two replicas are.
type replicas struct {
	db   *sql.DB
	mux  [2]*http.ServeMux
	hub  [2]*live.Hub
	urls [2]string
	// refused is the people who are not signed in, and projects the projects of
	// each person.
	mu       sync.Mutex
	refused  map[string]bool
	projects map[string][]string
	sessions *browsersession.Authenticator
	cookies  browsersession.CookieConfig
}

func newReplicas(t *testing.T) *replicas {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	r := &replicas{
		db: db, refused: map[string]bool{}, projects: map[string][]string{"dana@example.com": {"p1"}},
		cookies: browsersession.CookieConfig{Key: []byte(strings.Repeat("k", 32)), TTL: time.Hour},
	}
	r.sessions = browsersession.NewAuthenticator(r.cookies)
	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		u := access.GetUser(ctx)
		if u == nil {
			return knowledgepage.ProjectAccess{All: true}
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		return knowledgepage.ProjectAccess{Projects: slices.Clone(r.projects[u.Email])}
	})
	t.Cleanup(func() {
		knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess { return knowledgepage.ProjectAccess{All: true} })
	})
	r.exec(t, `INSERT INTO users (email, first_name, last_name) VALUES ('sam@example.com', 'Samuel', 'Ortiz'), ('dana@example.com', 'Dana', 'Park')`)
	r.exec(t, `INSERT INTO projects (id, name, status, created_by) VALUES ('p1', 'Rollout', 'active', 'dana@example.com')`)
	r.exec(t, `INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id) VALUES ('k1', 'k1', 'Quarterly numbers', 'x', NULL), ('k2', 'k2', 'Plan of the rollout', 'x', 'p1')`)
	r.exec(t, `INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email) VALUES
		('th-1', 'comment', 'knowledge_page', 'k1', 'sam', 'sam@example.com'), ('th-2', 'comment', 'knowledge_page', 'k2', 'sam', 'sam@example.com')`)
	for i := range r.hub {
		notify, err := notifydelivery.New(notifydelivery.Config{DB: db})
		require.NoError(t, err)
		reach := threadreach.New(threadreach.Config{
			Access:         access.New(access.Config{PortalPermissions: rights}),
			KnowledgePages: knowledgepage.NewPostgresStore(db), Directory: user.NewPostgresStore(db),
		})
		notify.TellOnly(notifydelivery.StillOpens(reach))
		r.hub[i], r.mux[i] = live.New(db, dsn), http.NewServeMux()
		serve(r.mux[i], source{db: db, sessions: r.sessions, portal: "https://data.example.com"}, r.hub[i], Deps{
			Wrap: r.wrap, Notify: notify, Reach: reach,
			Device: func(q *http.Request) string { return q.Header.Get("X-Computer") },
		})
		stop := r.hub[i].Start(context.Background())
		srv := httptest.NewServer(r.mux[i])
		r.urls[i] = srv.URL
		t.Cleanup(func() { stop(); srv.Close() })
	}
	return r
}

func rights(roles []string) persona.PortalAccess {
	if slices.Contains(roles, "guest") {
		return persona.PortalAccess{External: true}
	}
	return persona.FullPortalAccess()
}

// wrap admits who X-Who names.
func (r *replicas) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		who := q.Header.Get("X-Who")
		r.mu.Lock()
		refused := who == "" || r.refused[who]
		r.mu.Unlock()
		if refused {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		roles := []string{"analyst"}
		if strings.HasPrefix(who, "guest@") {
			roles = []string{"guest"}
		}
		ctx := access.ContextWithUser(q.Context(), &access.User{UserID: who, Email: who, Roles: roles})
		ctx = portalperm.WithAccess(ctx, rights(roles))
		next.ServeHTTP(w, q.WithContext(ctx))
	})
}

func (r *replicas) leave(who string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.projects, who)
}

func (r *replicas) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := r.db.Exec(q, args...)
	require.NoError(t, err, q)
}

func (r *replicas) say(t *testing.T, thread, text string) {
	t.Helper()
	r.exec(t, `INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body) VALUES ($1, $2, 'comment', 'sam', 'sam@example.com', $3)`,
		fmt.Sprintf("ev-%d", time.Now().UnixNano()), thread, text)
}

// tell writes a notification that the Inbox shows in a while.
func (r *replicas) tell(t *testing.T, to, category, payload string, in time.Duration) int64 {
	t.Helper()
	var id int64
	require.NoError(t, r.db.QueryRow(`INSERT INTO notifications (recipient, category, payload, status, visible_at)
		VALUES ($1, $2, $3::jsonb, 'inbox', clock_timestamp() + make_interval(secs => $4)) RETURNING id`, to, category, payload, in.Seconds()).Scan(&id))
	return id
}

// stream is an open page.
type stream struct {
	t      *testing.T
	events chan live.Event
	closed chan struct{}
	mu     sync.Mutex
	raw    strings.Builder
}

func (r *replicas) request(t *testing.T, replica int, who, method, path, body string, headers ...string) *http.Request {
	t.Helper()
	q, err := http.NewRequestWithContext(t.Context(), method, r.urls[replica]+path, strings.NewReader(body))
	require.NoError(t, err)
	q.Header.Set("X-Who", who)
	for i := 0; i+1 < len(headers); i += 2 {
		q.Header.Set(headers[i], headers[i+1])
	}
	return q
}

func (r *replicas) open(t *testing.T, replica int, who, query string, headers ...string) *stream {
	t.Helper()
	res, err := http.DefaultClient.Do(r.request(t, replica, who, http.MethodGet, live.Path+"?"+query, "", headers...))
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	require.Equal(t, http.StatusOK, res.StatusCode)
	s := &stream{t: t, events: make(chan live.Event, 256), closed: make(chan struct{})}
	go func() {
		defer close(s.closed)
		lines := bufio.NewScanner(res.Body)
		for lines.Scan() {
			s.mu.Lock()
			s.raw.WriteString(lines.Text() + "\n")
			s.mu.Unlock()
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				var e live.Event
				if json.Unmarshal([]byte(data), &e) == nil {
					s.events <- e
				}
			}
		}
	}()
	s.want(live.KindReady, "")
	return s
}

// want waits for an event. One that says to read again comes when a replica began
// to listen, and says nothing else.
func (s *stream) want(kind, id string) {
	s.t.Helper()
	after := time.After(10 * time.Second)
	for {
		select {
		case got := <-s.events:
			if got.Kind == live.KindAgain && kind != live.KindAgain {
				continue
			}
			require.Equal(s.t, live.Event{Kind: kind, ID: id}, got)
			return
		case <-after:
			s.t.Fatalf("no %s %s came", kind, id)
		}
	}
}

func (s *stream) quiet(during time.Duration) {
	s.t.Helper()
	select {
	case got := <-s.events:
		if got.Kind != live.KindAgain {
			s.t.Fatalf("an event that should not have come: %+v", got)
		}
	case <-time.After(during):
	}
}

func (r *replicas) ask(t *testing.T, replica int, who, method, path, body string, into any, headers ...string) int {
	t.Helper()
	res, err := http.DefaultClient.Do(r.request(t, replica, who, method, path, body, headers...))
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	if into != nil && res.StatusCode == http.StatusOK {
		require.NoError(t, json.Unmarshal(b, into), string(b))
	}
	return res.StatusCode
}

const alertsPath = "/api/v1/portal/desktop/alerts"

// listening waits until both replicas hear the database: what is written before
// that is told to nobody.
func (r *replicas) listening(t *testing.T) {
	t.Helper()
	for i := range r.hub {
		require.Eventually(t, func() bool {
			_, err := r.hub[i].TestAlert(t.Context(), "nobody@example.com")
			return err == nil
		}, 20*time.Second, 10*time.Millisecond)
	}
}

// TestRealDB_AChangeOnOneReplicaIsOnAPageOfTheOther (#3601): of a hundred changes
// written through one database handle, 95 are on a page held by either replica
// within a second.
func TestRealDB_AChangeOnOneReplicaIsOnAPageOfTheOther(t *testing.T) {
	r := newReplicas(t)
	r.listening(t)
	pages := [2]*stream{r.open(t, 0, "dana@example.com", "watch="+page), r.open(t, 1, "dana@example.com", "watch="+page)}
	late := 0
	for i := range 100 {
		at := time.Now()
		r.say(t, "th-1", "message "+strconv.Itoa(i))
		for _, p := range pages {
			p.want(live.KindDiscussion, page)
		}
		if time.Since(at) > time.Second {
			late++
		}
	}
	assert.LessOrEqual(t, late, 5, "of 100 changes")
	for _, p := range pages {
		p.mu.Lock()
		for _, never := range []string{"message", "Quarterly", "numbers", "sam", "Samuel", "th-1"} {
			assert.NotContains(t, p.raw.String(), never)
		}
		p.mu.Unlock()
	}
}

// TestRealDB_EveryChangeOfADiscussionIsTold: a message that is written, changed,
// deleted and taken back, and a discussion that is resolved or deleted. Nothing is
// told of a write that was undone, or that changed nothing.
func TestRealDB_EveryChangeOfADiscussionIsTold(t *testing.T) {
	r := newReplicas(t)
	r.listening(t)
	p := r.open(t, 0, "dana@example.com", "watch="+page)
	r.exec(t, `INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body) VALUES ('e1', 'th-1', 'comment', 'sam', 'sam@example.com', 'x')`)
	p.want(live.KindDiscussion, page)
	for _, q := range []string{
		`UPDATE portal_thread_events SET body = 'y', edited_at = NOW() WHERE id = 'e1'`,
		`UPDATE portal_thread_events SET deleted_at = NOW() WHERE id = 'e1'`,
		`DELETE FROM portal_thread_events WHERE id = 'e1'`,
		`UPDATE portal_threads SET status = 'resolved' WHERE id = 'th-1'`,
		`UPDATE portal_threads SET deleted_at = NOW() WHERE id = 'th-1'`,
	} {
		r.exec(t, q)
		p.want(live.KindDiscussion, page)
	}
	r.exec(t, `UPDATE portal_threads SET updated_at = NOW() WHERE id = 'th-1'`)
	tx, err := r.db.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE portal_threads SET deleted_at = NULL WHERE id = 'th-1'`)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	p.quiet(time.Second)
	r.exec(t, `DELETE FROM portal_threads WHERE id = 'th-1'`) // takes its messages with it, and fails for no missing thread
}

// TestRealDB_WhoLeftAProjectIsToldNothingOfIt (#3601): neither of its discussions
// nor of a notification about them, on a stream that stays open.
func TestRealDB_WhoLeftAProjectIsToldNothingOfIt(t *testing.T) {
	r := newReplicas(t)
	r.listening(t)
	dana := r.open(t, 0, "dana@example.com", "app=1&watch="+page+"&watch="+ours)
	sam := r.open(t, 1, "sam@example.com", "watch="+ours) // never was in it
	about := `{"kind":"comment","item_id":"th-2","actor":"sam@example.com","item_title":"Plan of the rollout","message":"tomorrow","about":{"kind":"knowledge_page","id":"k2"}}`
	r.say(t, "th-2", "a")
	dana.want(live.KindDiscussion, ours)
	first := r.tell(t, "dana@example.com", "comment", about, 0)
	dana.want(live.KindInbox, "")
	dana.want(live.KindAlert, strconv.FormatInt(first, 10))
	require.Equal(t, http.StatusOK, r.ask(t, 1, "dana@example.com", http.MethodGet, fmt.Sprintf("%s/%d", alertsPath, first), "", nil))

	r.leave("dana@example.com")
	r.say(t, "th-2", "b")
	r.tell(t, "dana@example.com", "comment", about, 0)
	dana.quiet(time.Second)
	assert.Equal(t, http.StatusNotFound, r.ask(t, 1, "dana@example.com", http.MethodGet, fmt.Sprintf("%s/%d", alertsPath, first), "", nil), "nor of what alerted before")
	r.say(t, "th-1", "c")
	dana.want(live.KindDiscussion, page)
	sam.quiet(0)
}

// TestRealDB_AnExternalPersonIsToldOfWhatIsShared: as the discussion's own route.
func TestRealDB_AnExternalPersonIsToldOfWhatIsShared(t *testing.T) {
	r := newReplicas(t)
	r.listening(t)
	guest := r.open(t, 0, "guest@example.com", "watch="+page)
	r.say(t, "th-1", "among ourselves")
	guest.quiet(time.Second)
	r.exec(t, `UPDATE portal_threads SET visibility = 'shared' WHERE id = 'th-1'`)
	guest.want(live.KindDiscussion, page)
}

// TestRealDB_TheInboxAndItsAlerts (#3601, #3752): a notification is told when the
// Inbox shows it, reading it says so to the other pages, and each choice decides
// whether it alerts.
func TestRealDB_TheInboxAndItsAlerts(t *testing.T) {
	r := newReplicas(t)
	r.listening(t)
	const dana = "dana@example.com"
	app, browser := r.open(t, 0, dana, "app=1", "X-Computer", "Dana-Laptop"), r.open(t, 1, dana, "")
	at := time.Now()
	id := r.tell(t, dana, "mention", noted, 1500*time.Millisecond)
	app.want(live.KindInbox, "")
	assert.Greater(t, time.Since(at), 1400*time.Millisecond, "not before the Inbox shows it")
	app.want(live.KindAlert, strconv.FormatInt(id, 10))
	browser.want(live.KindInbox, "")

	one := fmt.Sprintf("%s/%d", alertsPath, id)
	var alert desktopalerts.Alert
	require.Equal(t, http.StatusOK, r.ask(t, 1, dana, http.MethodGet, one, "", &alert))
	assert.Equal(t, desktopalerts.Alert{ID: strconv.FormatInt(id, 10), Title: "Samuel Ortiz mentioned you on “Quarterly numbers”", Body: "see the third table", Path: "/portal/knowledge/k1#th-1"}, alert)
	assert.Equal(t, http.StatusNotFound, r.ask(t, 1, "sam@example.com", http.MethodGet, one, "", nil), "somebody else's")

	choose := func(body string) {
		t.Helper()
		require.Equal(t, http.StatusOK, r.ask(t, 1, dana, http.MethodPut, alertsPath, body, nil), body)
	}
	// The message hidden: neither its text nor the item's name.
	choose(`{"show_message":false}`)
	alert = desktopalerts.Alert{}
	require.Equal(t, http.StatusOK, r.ask(t, 0, dana, http.MethodGet, one, "", &alert))
	assert.Equal(t, "Samuel Ortiz", alert.Title)
	assert.Empty(t, alert.Body)

	// The type off, and a quiet hour: in the Inbox, and no alert.
	now := time.Now().UTC()
	for _, c := range []string{
		`{"kinds":["comment"]}`,
		fmt.Sprintf(`{"kinds":["mention"],"quiet":{"on":true,"from":%q,"to":%q,"zone":"UTC"}}`, now.Add(-time.Hour).Format("15:04"), now.Add(time.Hour).Format("15:04")),
	} {
		choose(c)
		n := r.tell(t, dana, "mention", noted, 0)
		app.want(live.KindInbox, "")
		browser.want(live.KindInbox, "")
		app.quiet(500 * time.Millisecond)
		assert.Equal(t, http.StatusNotFound, r.ask(t, 0, dana, http.MethodGet, fmt.Sprintf("%s/%d", alertsPath, n), "", nil), c)
	}
	choose(`{"quiet":{"on":false,"from":"19:00","to":"07:30","zone":"UTC"}}`)

	// Read on one page, the others hear it once, and it alerts no more.
	r.exec(t, `UPDATE notifications SET read_at = NOW() WHERE recipient = $1`, dana)
	app.want(live.KindInbox, "")
	app.quiet(500 * time.Millisecond)
	assert.Equal(t, http.StatusNotFound, r.ask(t, 0, dana, http.MethodGet, one, "", nil))

	// What came while the app had no stream.
	missed := r.tell(t, dana, "mention", noted, 0)
	app.want(live.KindInbox, "")
	app.want(live.KindAlert, strconv.FormatInt(missed, 10))
	back := r.open(t, 1, dana, "app=1&away=30")
	back.want(live.KindInbox, "")
	back.want(live.KindAlert, strconv.FormatInt(missed, 10))
}

// TestRealDB_ATestReachesEveryComputer (#3752): whichever replica it is on.
func TestRealDB_ATestReachesEveryComputer(t *testing.T) {
	r := newReplicas(t)
	r.listening(t)
	const dana = "dana@example.com"
	var sent desktopalerts.Sent
	require.Equal(t, http.StatusOK, r.ask(t, 0, dana, http.MethodPost, alertsPath+"/test", "", &sent))
	assert.Empty(t, sent.SentTo)
	assert.NotNil(t, sent.SentTo, "a list, also when it is empty")

	one, two := r.open(t, 0, dana, "app=1", "X-Computer", "Dana-Laptop"), r.open(t, 1, dana, "app=1", "User-Agent", "Mozilla/5.0 (Windows NT 10.0)")
	again := r.open(t, 1, dana, "app=1", "X-Computer", "Dana-Laptop")
	browser, sam := r.open(t, 1, dana, ""), r.open(t, 0, "sam@example.com", "app=1")
	require.Equal(t, http.StatusOK, r.ask(t, 1, dana, http.MethodPost, alertsPath+"/test", "", &sent))
	assert.Equal(t, []string{"Dana-Laptop", "a Windows computer"}, sent.SentTo)
	var ids [3]string
	for i, s := range []*stream{one, two, again} {
		for e := range s.events {
			if e.Kind == live.KindTest {
				ids[i] = e.ID
				break
			}
		}
	}
	assert.Equal(t, ids[0], ids[1])
	assert.Equal(t, ids[0], ids[2])
	browser.quiet(0)
	sam.quiet(0)
}

// TestRealDB_ASignOutEndsTheStreamsEverywhere (#3601): on both replicas, those of
// that session and no others; and a session the portal refuses ends its own.
func TestRealDB_ASignOutEndsTheStreamsEverywhere(t *testing.T) {
	r := newReplicas(t)
	r.listening(t)
	const dana = "dana@example.com"
	cookie := func(id string) string {
		token, err := browsersession.SignSession(browsersession.SessionClaims{UserID: id, Email: dana}, &r.cookies)
		require.NoError(t, err)
		return "mcp_session=" + token
	}
	here, there := r.open(t, 0, dana, "", "Cookie", cookie("a")), r.open(t, 1, dana, "", "Cookie", cookie("a"))
	other := r.open(t, 1, dana, "", "Cookie", cookie("b"))
	out := r.request(t, 0, dana, http.MethodGet, "/portal/auth/logout", "", "Cookie", cookie("a"))
	r.hub[0].OnSignOut(func(http.ResponseWriter, *http.Request) {}, r.sessions.OpenSession)(httptest.NewRecorder(), out)
	for _, s := range []*stream{here, there} {
		select {
		case <-s.closed:
		case <-time.After(5 * time.Second):
			t.Fatal("a stream of the session is still open")
		}
	}
	r.tell(t, dana, "mention", noted, 0)
	other.want(live.KindInbox, "")
	r.mu.Lock()
	r.refused[dana] = true
	r.mu.Unlock()
	r.tell(t, dana, "mention", noted, 0)
	select {
	case <-other.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("a stream of somebody who was signed out by the portal is still open")
	}
}
