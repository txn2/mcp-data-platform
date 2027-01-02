//go:build integration

package chat

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/chat/asker"
	"github.com/txn2/mcp-data-platform/internal/chat/chatsweep"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const (
	dana  = "dana@example.com"
	kim   = "kim@example.com"
	sam   = "sam@example.com"
	root  = "root@example.com"
	guest = "guest@example.org"
)

// world is the chats of a deployment with a project p1, which dana leads and kim is
// a member of, and p2, which is nobody's.
type world struct {
	t       *testing.T
	db      *sql.DB
	svc     *Service
	objects *store
	library *shelf
	// teams is who opens which project, and out who may open nothing.
	mu    sync.Mutex
	teams map[string][]string
	out   map[string]bool
}

type store struct {
	mu   sync.Mutex
	held map[string][]byte
	fail error
}

func (s *store) PutObjectStream(_ context.Context, _, key string, body io.Reader, _ string) (int64, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return 0, s.fail
	}
	s.held[key] = b
	return int64(len(b)), nil
}

func (s *store) GetObject(_ context.Context, _, key string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.held[key]
	if !ok {
		return nil, "", errors.New("no such object")
	}
	return b, "", s.fail
}

func (s *store) DeleteObject(_ context.Context, _, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	delete(s.held, key)
	return nil
}

// shelf is the library of the project p1.
type shelf struct{ erased []string }

func (*shelf) Attach(_ *http.Request, _ string, files []string) ([]File, error) {
	out := make([]File, 0, len(files))
	for _, id := range files {
		if strings.HasPrefix(id, "no") {
			return nil, refused(http.StatusBadRequest, "there is no file you can open")
		}
		out = append(out, File{Resource: id, Name: id + ".txt", Type: "text/plain", Size: 3})
	}
	return out, nil
}

func (*shelf) Upload(*http.Request, string) (*File, error) { return &File{ID: "res_up"}, nil }
func (*shelf) Discard(*http.Request, string, string) error { return nil }
func (*shelf) Read(*http.Request, string) (string, io.Reader, error) {
	return "plan.txt", strings.NewReader("the plan"), nil
}

func (s *shelf) Erase(_ context.Context, id string) error {
	s.erased = append(s.erased, id)
	return nil
}

// sweep erases as the server does, with what this world keeps files in.
func (w *world) sweep(deleted, written time.Time) (int64, error) {
	w.t.Helper()
	of := chatsweep.Sweeper{DB: w.db, Resource: w.library.Erase, Object: func(ctx context.Context, key string) error { return w.objects.DeleteObject(ctx, "", key) }}
	return of.Run(w.t.Context(), deleted, written)
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, db: testdb.New(t), objects: &store{held: map[string][]byte{}}, library: &shelf{},
		teams: map[string][]string{"p1": {dana, kim}}, out: map[string]bool{guest: true},
	}
	for email, name := range map[string]string{dana: "Dana", kim: "Kim", sam: "Sam", root: "Root", guest: "Guest"} {
		w.run(`INSERT INTO users (email, first_name) VALUES ($1, $2)`, email, name)
	}
	w.run(`INSERT INTO projects (id, name, created_by, work_key) VALUES ('p1', 'Website', 'x', 'WEB'), ('p2', 'Payroll', 'x', 'PAY')`)
	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		u := access.GetUser(ctx)
		if u != nil && u.Email == root {
			return knowledgepage.ProjectAccess{All: true, Chats: portalperm.ShowsChats(ctx)}
		}
		in := knowledgepage.ProjectAccess{Projects: []string{}, Chats: portalperm.ShowsChats(ctx)}
		if u != nil {
			in.Projects, _ = w.On(ctx, strings.ToLower(u.Email))
			if strings.EqualFold(u.Email, dana) {
				in.Leads = in.Projects
			}
		}
		return in
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	key, err := fieldcrypt.NewFieldEncryptor(bytes.Repeat([]byte("k"), 32))
	require.NoError(t, err)
	enqueuer := notification.NewEnqueuer(notifyprefs.NewPostgresStore(w.db), notifyqueue.NewPostgresStore(w.db), notification.DailyAt{Hour: 7})
	w.svc = New(Config{
		DB: w.db, Seal: fieldcrypt.NewRestFieldEncryptor(key), Store: Store{Objects: w.objects, Bucket: "b", Prefix: "portal"}, Library: w.library,
		People: w.people, Projects: w, Notify: enqueuer, PortalBase: "https://p.example.com",
	})
	t.Cleanup(w.svc.Close)
	return w
}

func (w *world) run(query string, args ...any) {
	w.t.Helper()
	_, err := w.db.ExecContext(w.t.Context(), query, args...)
	require.NoError(w.t, err)
}

func (w *world) count(query string, args ...any) int {
	w.t.Helper()
	var n int
	require.NoError(w.t, w.db.QueryRowContext(w.t.Context(), query, args...).Scan(&n))
	return n
}

func (w *world) people(ctx context.Context) ([]roster.Person, error) {
	rows, err := w.db.QueryContext(ctx, `SELECT email, first_name FROM users`)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var all []roster.Person
	err = each(rows, func() error {
		var p roster.Person
		err := rows.Scan(&p.Email, &p.Name)
		p.Out = w.out[p.Email]
		all = append(all, p)
		return err
	})
	return all, err
}

func (w *world) Opens(ctx context.Context, email, projectID string) (bool, error) {
	if projectID == GeneralID {
		return !w.out[email], nil
	}
	on, _ := w.On(ctx, email)
	return email == root || slices.Contains(on, projectID), nil
}

func (w *world) On(_ context.Context, email string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []string{}
	for _, id := range slices.Sorted(maps.Keys(w.teams)) {
		if slices.Contains(w.teams[id], email) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (w *world) Team(_ context.Context, projectID string) ([]project.Member, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []project.Member
	for _, email := range w.teams[projectID] {
		out = append(out, project.Member{Email: email})
	}
	return out, nil
}

func (w *world) team(id string, people ...string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.teams[id] = people
}

// as is a request of somebody in a browser.
func (w *world) as(email string) *http.Request {
	return w.signedIn(&access.User{UserID: "id-" + email, Email: email, FromCookie: true, AuthType: "browser_session"})
}

func (w *world) signedIn(u *access.User) *http.Request {
	return httptest.NewRequestWithContext(access.ContextWithUser(w.t.Context(), u), http.MethodPost, "/", nil)
}

// assistant is a request that manage_chat makes for somebody.
func (w *world) assistant(email string, v asker.Via) *http.Request {
	if v.AuthType == "" {
		v.AuthType = middleware.AuthTypeOAuth
	}
	r := w.signedIn(&access.User{UserID: "id-" + email, Email: email, AuthType: v.AuthType})
	return r.WithContext(asker.WithVia(selfcall.With(r.Context(), mcpcontext.Caller{UserID: "id-" + email, Email: email, AuthType: v.AuthType}), v))
}

func (w *world) caller(r *http.Request) Caller {
	w.t.Helper()
	c, err := w.svc.CallerOf(r.Context())
	require.NoError(w.t, err)
	return c
}

func (w *world) start(from string, with ...string) string {
	w.t.Helper()
	ch, _, err := w.svc.Start(w.t.Context(), w.caller(w.as(from)), with)
	require.NoError(w.t, err)
	return ch.ID
}

var keys int

func (w *world) send(r *http.Request, chat string, d Draft) *Message {
	w.t.Helper()
	keys++
	if d.Key == "" {
		d.Key = fmt.Sprint("k", keys)
	}
	m, created, err := w.svc.Send(r, w.caller(r), chat, d)
	require.NoError(w.t, err)
	require.True(w.t, created)
	return m
}

func (w *world) say(from, chat, text string) *Message {
	w.t.Helper()
	return w.send(w.as(from), chat, Draft{Text: text})
}

func (w *world) page(who, chat string, at Place) *Page {
	w.t.Helper()
	p, err := w.svc.Messages(w.t.Context(), w.caller(w.as(who)), chat, at)
	require.NoError(w.t, err)
	return p
}

// list is the chats of somebody but General, which everyone has.
func (w *world) list(who string) []Chat {
	w.t.Helper()
	return slices.DeleteFunc(w.all(who), func(c Chat) bool { return c.ID == GeneralID })
}

func (w *world) all(who string) []Chat {
	w.t.Helper()
	l, err := w.svc.List(w.t.Context(), w.caller(w.as(who)))
	require.NoError(w.t, err)
	return l
}

func ids(of []Chat) []string {
	out := []string{}
	for _, c := range of {
		out = append(out, c.ID)
	}
	return out
}

func texts(of []Message) []string {
	out := []string{}
	for _, m := range of {
		out = append(out, m.Text)
	}
	return out
}

func statusOf(t *testing.T, err error) int {
	t.Helper()
	var no *RefusedError
	require.ErrorAs(t, err, &no)
	return no.Status
}

func upload(r *http.Request, name string, content []byte) *http.Request {
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	part, _ := form.CreateFormFile("file", name)
	_, _ = part.Write(content)
	_ = form.Close()
	out := httptest.NewRequestWithContext(r.Context(), http.MethodPost, "/", &b)
	out.Header.Set("Content-Type", form.FormDataContentType())
	return out
}

// Who opens the project opens its chat, an administrator too. Everybody else is
// answered as if there were none, in every call.
func TestAProjectsChatIsOfWhoOpensTheProject_RealDB(t *testing.T) {
	w := newWorld(t)
	assert.Equal(t, []string{"p1"}, ids(w.list(kim)), "also before anybody wrote")
	one, err := w.svc.One(t.Context(), w.caller(w.as(kim)), "p1")
	require.NoError(t, err)
	assert.Equal(t, []any{"Website", KindProject, 2, LevelMe, Can{Write: true}}, []any{one.Name, one.Kind, one.PeopleCount, one.Level, one.Can})

	first := w.say(dana, "p1", "Hello **team**")
	w.say(kim, "p1", "Hi")
	got := w.list(kim)
	require.Len(t, got, 1)
	assert.Equal(t, []any{"p1", "Hi", true, 1, int64(2)}, []any{got[0].ID, got[0].Last.Text, got[0].Last.Mine, got[0].Unread, got[0].Change})
	assert.Equal(t, []string{"Hello **team**", "Hi"}, texts(w.page(kim, "p1", Place{}).Messages))
	assert.Empty(t, w.list(root), "an administrator's list is of their own projects")
	assert.Len(t, w.page(root, "p1", Place{}).Messages, 2)
	assert.Equal(t, 0, w.list(dana)[0].Unread-1)
	assert.True(t, w.list(dana)[0].Can.Moderate)

	no := w.caller(w.as(sam))
	for name, err := range w.everything(no, "p1", first.ID) {
		assert.Equal(t, ErrNotFound, err, name)
	}
	w.team("p1", dana)
	for name, err := range w.everything(w.caller(w.as(kim)), "p1", first.ID) {
		assert.Equal(t, ErrNotFound, err, "taken off the team: %s", name)
	}
	assert.Empty(t, w.list(kim))

	w.run(`UPDATE projects SET status = 'archived' WHERE id = 'p1'`)
	_, _, err = w.svc.Send(w.as(dana), w.caller(w.as(dana)), "p1", Draft{Text: "x", Key: "a"})
	assert.Equal(t, http.StatusConflict, statusOf(t, err))
	assert.Empty(t, w.list(dana), "an archived project has no channel")
	one, err = w.svc.One(t.Context(), w.caller(w.as(dana)), "p1")
	require.NoError(t, err)
	assert.Equal(t, "archived", one.WhyNot)
	assert.Len(t, w.page(dana, "p1", Place{}).Messages, 2, "what was said is read in the project")
}

// everything is the error of each call on a chat.
func (w *world) everything(c Caller, chat, message string) map[string]error {
	ctx, r := w.t.Context(), w.as(c.Email)
	out := map[string]error{}
	_, out["one"] = w.svc.One(ctx, c, chat)
	_, out["messages"] = w.svc.Messages(ctx, c, chat, Place{})
	_, out["around"] = w.svc.Messages(ctx, c, chat, Place{Around: message})
	_, out["thread"] = w.svc.Thread(ctx, c, chat, message)
	_, out["since"] = w.svc.Since(ctx, c, chat, 0)
	_, _, out["send"] = w.svc.Send(r, c, chat, Draft{Text: "x", Key: "intruder"})
	_, out["edit"] = w.svc.Edit(ctx, c, chat, message, "x")
	out["delete"] = w.svc.Delete(ctx, c, chat, message)
	_, out["react"] = w.svc.React(ctx, c, chat, message, Give{"heart", true})
	out["read"] = w.svc.Read(ctx, c, chat, 1)
	out["level"] = w.svc.SetLevel(ctx, c, chat, LevelAll)
	_, out["upload"] = w.svc.Upload(upload(r, "a.txt", []byte("a")), c, chat)
	out["discard"] = w.svc.Discard(r, c, chat, "f")
	out["content"] = w.svc.Content(ctx, c, chat, "f", nil)
	_, out["about"] = w.svc.About(ctx, c, chat)
	out["writing"] = w.svc.SayWriting(ctx, c, chat)
	_, out["who writes"] = w.svc.WhoWrites(ctx, c, chat)
	_, _, out["search"] = w.svc.Search(ctx, c, "hello", chat)
	return out
}

// A chat between people opens for them alone: for no administrator, no automation,
// no key that somebody else made, and for nobody who was given the address later.
func TestAChatBetweenPeopleIsTheirs_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(dana, kim, "  KIM@example.com")
	assert.Equal(t, id, w.start(kim, dana), "the same people have one chat")
	assert.NotEqual(t, id, w.start(dana, kim, sam))
	assert.Equal(t, []string{"p1"}, ids(w.list(kim)), "nobody is told of a chat in which nobody wrote")
	m := w.say(dana, id, "the secret plan")

	got := w.list(kim)
	require.Equal(t, []string{id, "p1"}, ids(got))
	assert.Equal(t, []any{"Dana", KindDirect, 2, LevelAll, "the secret plan"}, []any{got[0].Name, got[0].Kind, got[0].PeopleCount, got[0].Level, got[0].Last.Text})
	assert.Equal(t, []Person{{Email: dana, Name: "Dana"}}, got[0].People)

	bearer := func(authType, keyID string) *http.Request {
		return w.signedIn(&access.User{UserID: "x", Email: kim, AuthType: authType, APIKeyID: keyID})
	}
	w.run(`INSERT INTO api_keys (name, key_hash, roles, user_email, created_by) VALUES
		('own', 'h1', '[]', 'Kim@example.com', $1), ('given', 'h2', '[]', $1, $2), ('older', 'h3', '[]', $1, $1)`, kim, root)
	w.run(`UPDATE api_keys SET created_at = (SELECT created_at FROM users WHERE email = $1) - INTERVAL '1 second' WHERE name = 'older'`, kim)
	keyID := func(name string) string {
		var id string
		require.NoError(t, w.db.QueryRowContext(t.Context(), `SELECT id::TEXT FROM api_keys WHERE name = $1`, name).Scan(&id))
		return id
	}
	for name, r := range map[string]*http.Request{
		"another person":                                   w.as(sam),
		"an administrator":                                 w.as(root),
		"a key somebody made for them":                     bearer(middleware.AuthTypeAPIKey, keyID("given")),
		"a key of who had their address before":            bearer(middleware.AuthTypeAPIKey, keyID("older")),
		"a key of the configuration":                       bearer(middleware.AuthTypeAPIKey, ""),
		"a way in nobody thought of":                       bearer("new", ""),
		"their assistant, by a key somebody made for them": w.assistant(kim, asker.Via{AuthType: middleware.AuthTypeAPIKey, KeyID: keyID("given")}),
	} {
		c := w.caller(r)
		for call, err := range w.everything(c, id, m.ID) {
			assert.Equal(t, ErrNotFound, err, "%s: %s", name, call)
		}
		l, err := w.svc.List(t.Context(), c)
		require.NoError(t, err)
		assert.NotContains(t, ids(l), id, name)
		found, _, err := w.svc.Search(t.Context(), c, "secret", "")
		require.NoError(t, err)
		assert.Empty(t, found, name)
		n, err := w.svc.Unread(t.Context(), c)
		require.NoError(t, err)
		assert.Zero(t, n, name)
	}
	for name, r := range map[string]*http.Request{
		"by OAuth":                 bearer(middleware.AuthTypeOAuth, ""),
		"by a key they made":       bearer(middleware.AuthTypeAPIKey, keyID("own")),
		"their assistant":          w.assistant(kim, asker.Via{}),
		"their assistant, by that": w.assistant(kim, asker.Via{AuthType: middleware.AuthTypeAPIKey, KeyID: keyID("own")}),
	} {
		_, err := w.svc.Messages(t.Context(), w.caller(r), id, Place{})
		require.NoError(t, err, name)
	}
	byTool := w.as(kim)
	byTool = byTool.WithContext(selfcall.MarkTool(byTool.Context()))
	_, err := w.svc.CallerOf(byTool.Context())
	assert.Equal(t, http.StatusForbidden, statusOf(t, err), "no other tool reads a chat")
	run := w.assistant(kim, asker.Via{AuthType: mcpcontext.AuthTypeScript})
	_, err = w.svc.CallerOf(run.Context())
	assert.Equal(t, http.StatusForbidden, statusOf(t, err), "nor an automation")
	_, err = w.svc.CallerOf(t.Context())
	assert.Equal(t, http.StatusForbidden, statusOf(t, err), "nor nobody")

	w.run(`DELETE FROM users WHERE email = $1`, kim)
	w.run(`INSERT INTO users (email, first_name) VALUES ($1, 'Another Kim')`, kim)
	for call, err := range w.everything(w.caller(w.as(kim)), id, m.ID) {
		assert.Equal(t, ErrNotFound, err, "somebody else at the address: %s", call)
	}
	w.svc.readAt = time.Time{}
	got = w.list(dana)
	require.Equal(t, []string{id, "p1"}, ids(got))
	assert.Equal(t, []any{"left", true, false}, []any{got[0].WhyNot, got[0].People[0].Left, got[0].Can.Write})
	_, _, err = w.svc.Send(w.as(dana), w.caller(w.as(dana)), id, Draft{Text: "still there?", Key: "x"})
	assert.Equal(t, http.StatusConflict, statusOf(t, err))
}

// Who signed in since the people were last read is not somebody who left: one replica
// starts the chat, and the other is the next to be asked.
func TestSomebodyNewIsInTheChat_RealDB(t *testing.T) {
	w := newWorld(t)
	w.start(dana, kim)
	w.run(`INSERT INTO users (email, first_name) VALUES ('new@example.com', 'Nora')`)
	before := w.svc.people
	id := w.start(dana, "new@example.com")
	w.svc.people, w.svc.readAt = before, time.Now()
	w.say(dana, id, "welcome")
	got := w.list(dana)
	require.Equal(t, []string{id, "p1"}, ids(got))
	assert.Equal(t, []any{"Nora", "", true}, []any{got[0].Name, got[0].WhyNot, got[0].Can.Write})
}

// heard keeps who writes, as the live updates do. down is when nobody can be told.
type heard struct {
	in   map[string][]string
	down bool
}

func (h *heard) Say(_ context.Context, chat, email string) error {
	h.in[chat] = append(h.in[chat], email)
	return nil
}

func (h *heard) Stop(_ context.Context, chat, email string) error {
	if h.down {
		return errors.New("down")
	}
	h.in[chat] = slices.DeleteFunc(h.in[chat], func(e string) bool { return e == email })
	return nil
}

func (h *heard) In(chat string) []string { return h.in[chat] }

func TestWhoSentTheMessageNoLongerWrites_RealDB(t *testing.T) {
	w := newWorld(t)
	h := &heard{in: map[string][]string{}}
	w.svc.cfg.Writing = h
	id := w.start(dana, kim)
	for _, email := range []string{dana, kim} {
		require.NoError(t, w.svc.SayWriting(t.Context(), w.caller(w.as(email)), id))
	}
	w.say(dana, id, "here it is")
	assert.Equal(t, []string{kim}, h.in[id])
	h.down = true
	assert.NotNil(t, w.say(kim, id, "sent all the same"))
}

func TestWhoAChatIsStartedWith_RealDB(t *testing.T) {
	w := newWorld(t)
	c := w.caller(w.as(dana))
	many := make([]string, 0, MaxPeople)
	for i := range MaxPeople {
		many = append(many, fmt.Sprintf("p%d@example.com", i))
	}
	for name, people := range map[string][]string{
		"nobody": nil, "themselves": {dana}, "no address": {"Kim"}, "somebody unknown": {"who@example.com"}, "somebody outside": {guest}, "too many": many,
	} {
		_, _, err := w.svc.Start(t.Context(), c, people)
		assert.Equal(t, http.StatusBadRequest, statusOf(t, err), name)
	}
	w.svc.cfg.Seal = fieldcrypt.NewRestFieldEncryptor(nil)
	_, _, err := w.svc.Start(t.Context(), c, []string{kim})
	assert.Equal(t, http.StatusForbidden, statusOf(t, err), "without a key nothing could be encrypted")
	assert.Contains(t, w.svc.CanDirect(c).Why, "ENCRYPTION_KEY")
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chats WHERE id <> $1`, GeneralID))
}
