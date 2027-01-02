//go:build integration

package chattool

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/chat/chathttp"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/notices"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

const (
	ruiz  = "dana@example.com"
	cole  = "dcole@example.com"
	kim   = "kim.lee@example.com"
	guest = "pat@example.org"
	site  = "prj_site"

	notInRuns = "a run has no chats"
	drafted   = "a draft that one of them runs"
)

// world is a deployment with the chats' routes, the two routes that names are looked up
// with, and manage_chat, each person with an assistant of their own.
type world struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	tool  *Tool
	mu    sync.Mutex
	held  map[string][]byte
	opens []string
}

func (w *world) PutObjectStream(_ context.Context, _, key string, body io.Reader, _ string) (int64, error) {
	b, err := io.ReadAll(body)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.held[key] = b
	return int64(len(b)), err
}

func (w *world) GetObject(_ context.Context, _, key string) ([]byte, string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.held[key]
	if !ok {
		return nil, "", errors.New("no such object")
	}
	return b, "", nil
}

func (w *world) DeleteObject(_ context.Context, _, key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.held, key)
	return nil
}

func (w *world) Opens(_ context.Context, email, id string) (bool, error) {
	return id == site && slices.Contains(w.opens, email), nil
}

func (w *world) On(_ context.Context, email string) ([]string, error) {
	if slices.Contains(w.opens, email) {
		return []string{site}, nil
	}
	return []string{}, nil
}

func (w *world) Team(context.Context, string) ([]project.Member, error) {
	var out []project.Member
	for _, e := range w.opens {
		out = append(out, project.Member{Email: e})
	}
	return out, nil
}

func (w *world) people(ctx context.Context) ([]roster.Person, error) {
	all, _, err := user.NewPostgresStore(w.db).List(ctx, user.Filter{})
	var out []roster.Person
	for _, u := range all {
		out = append(out, roster.Person{Email: u.Email, Name: strings.TrimSpace(u.FirstName + " " + u.LastName), Out: u.Email == guest})
	}
	return out, err
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), held: map[string][]byte{}, opens: []string{ruiz, kim}}
	for _, p := range [][]any{{ruiz, "Dana", "Ruiz"}, {cole, "Dana", "Cole"}, {kim, "Kim", "Lee"}, {guest, "Pat", "Outside"}, {"kimberly@example.com", "Kimberly", "Stone"}} {
		w.run(`INSERT INTO users (email, first_name, last_name, confirmed) VALUES ($1, $2, $3, TRUE)`, p...)
	}
	w.run(`INSERT INTO projects (id, name, created_by, work_key) VALUES ($1, 'Website', 'x', 'WEB'), ('prj_pay', 'Payroll', 'x', 'PAY'), ('prj_old', 'Website 2024', 'x', 'OLD')`, site)
	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		in := knowledgepage.ProjectAccess{Projects: []string{}, Chats: portalperm.ShowsChats(ctx)}
		if u := access.GetUser(ctx); u != nil {
			in.Projects, _ = w.On(ctx, u.Email)
		}
		return in
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	key, err := fieldcrypt.NewFieldEncryptor(bytes.Repeat([]byte("k"), 32))
	require.NoError(t, err)
	svc := chat.New(chat.Config{
		DB: w.db, Seal: fieldcrypt.NewRestFieldEncryptor(key), Store: chat.Store{Objects: w, Bucket: "b"}, People: w.people, Projects: w,
	})
	t.Cleanup(svc.Close)
	(&chathttp.API{Chats: svc}).Mount(w.mux, signedIn)
	w.mux.Handle("GET /api/v1/portal/users", signedIn(http.HandlerFunc(w.users)))
	w.mux.Handle("GET /api/v1/portal/projects", signedIn(http.HandlerFunc(w.projects)))
	w.tool = &Tool{Portal: portalcall.Client{Handler: w.mux}, PortalBase: "https://p.example.com", NotInRuns: notInRuns}
	return w
}

// signedIn is the portal's sign-in: the person a browser says it is, or the caller of
// a tool.
func signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		u := &access.User{Email: r.Header.Get("X-Person"), FromCookie: true, AuthType: "browser_session"}
		if c, ok := selfcall.From(r.Context()); ok {
			u = &access.User{UserID: c.UserID, Email: c.Email, AuthType: c.AuthType}
		}
		next.ServeHTTP(rw, r.WithContext(access.ContextWithUser(r.Context(), u)))
	})
}

// users is the people's route over the store that it reads.
func (w *world) users(rw http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	all, total, err := user.NewPostgresStore(w.db).List(r.Context(), user.Filter{Query: q.Get("q"), ConfirmedOnly: q.Get("confirmed") == "true", Limit: 100})
	assert.NoError(w.t, err)
	out := []map[string]any{}
	for _, u := range all {
		out = append(out, map[string]any{"email": u.Email, "first_name": u.FirstName, "last_name": u.LastName, "external": u.Email == guest})
	}
	httpjson.WriteJSON(rw, http.StatusOK, map[string]any{"users": out, "total": total})
}

func (w *world) projects(rw http.ResponseWriter, r *http.Request) {
	out := []map[string]string{}
	for id, name := range map[string]string{site: "Website", "prj_old": "Website 2024"} {
		if strings.Contains(strings.ToLower(name), strings.ToLower(r.URL.Query().Get("q"))) {
			out = append(out, map[string]string{"id": id, "name": name})
		}
	}
	httpjson.WriteJSON(rw, http.StatusOK, map[string]any{"projects": out})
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

// assistant is an MCP client of somebody, signed in by OAuth unless it is said how.
type assistant struct {
	t  *testing.T
	to *mcp.ClientSession
}

func (w *world) assistant(email string, as *mcp.Implementation, pc middleware.PlatformContext) *assistant {
	w.t.Helper()
	if pc.AuthType == "" {
		pc.AuthType = middleware.AuthTypeOAuth
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "p"}, nil)
	w.tool.Register(server)
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			ctx = middleware.WithPlatformContext(ctx, &pc)
			return next(mcpcontext.WithCaller(ctx, mcpcontext.Caller{UserID: "id-" + email, Email: email, AuthType: pc.AuthType}), method, req)
		}
	})
	st, ct := mcp.NewInMemoryTransports()
	_, err := server.Connect(w.t.Context(), st, nil)
	require.NoError(w.t, err)
	to, err := mcp.NewClient(as, nil).Connect(w.t.Context(), ct, nil)
	require.NoError(w.t, err)
	w.t.Cleanup(func() { _ = to.Close() })
	return &assistant{w.t, to}
}

func (a *assistant) call(args map[string]any) *mcp.CallToolResult {
	a.t.Helper()
	res, err := a.to.CallTool(a.t.Context(), &mcp.CallToolParams{Name: "manage_chat", Arguments: args})
	require.NoError(a.t, err)
	return res
}

func said(res *mcp.CallToolResult) string { return res.Content[0].(*mcp.TextContent).Text }

// ok is what a call answers, and refused why it does not.
func ok[T any](a *assistant, args map[string]any) T {
	a.t.Helper()
	res := a.call(args)
	require.False(a.t, res.IsError, said(res))
	var out T
	require.NoError(a.t, json.Unmarshal([]byte(said(res)), &out))
	return out
}

func (a *assistant) refused(args map[string]any) string {
	a.t.Helper()
	res := a.call(args)
	require.True(a.t, res.IsError, said(res))
	return said(res)
}

type m = map[string]any

func claude() *mcp.Implementation { return &mcp.Implementation{Name: "claude-ai", Version: "1"} }

// Every command is called as a client calls it, in a direct chat and in a project's.
func TestEveryCommand_RealDB(t *testing.T) {
	w := newWorld(t)
	kims := w.assistant(kim, claude(), middleware.PlatformContext{})
	danas := w.assistant(ruiz, &mcp.Implementation{Name: "helper", Title: "Helper"}, middleware.PlatformContext{})

	first := ok[sent](kims, m{"command": "send", "people": "Dana Ruiz", "text": "The export is ready"})
	assert.Equal(t, []any{"Dana Ruiz", "Claude", true, []person{{Name: "Dana Ruiz", Email: ruiz}}}, []any{first.ChatName, first.Message.SentWith, first.Message.Mine, first.People})
	assert.Equal(t, "https://p.example.com/portal/chat/"+first.Chat+"#message-"+first.Message.ID, first.PortalURL)
	n, err := w.tool.WithNew(w.as(ruiz))
	require.NoError(t, err)
	require.Len(t, n.WroteToYou, 1)
	assert.False(t, n.WroteToYou[0].At.IsZero())
	n.WroteToYou[0].At = time.Time{}
	assert.Equal(t, notices.ChatNews{ChatsWithNew: 1, WroteToYou: []notices.ChatSender{{
		From: "Kim Lee", Email: kim, Chat: first.Chat, ChatKind: "direct", ChatName: "Kim Lee", Messages: 1,
	}}}, n, "the next session of the other is told who wrote, and not what")

	all := ok[chats](danas, m{"command": "list", "new": true})
	require.Len(t, all.Chats, 1)
	assert.Equal(t, []any{1, 1, "The export is ready", true}, []any{all.Total, all.Chats[0].New, all.Chats[0].Last.Text, all.Chats[0].CanWrite})
	got := ok[page](danas, m{"command": "read", "people": []string{"kim lee"}})
	require.Len(t, got.Messages, 1)
	assert.Equal(t, []any{"The export is ready", kim, int64(1), note}, []any{got.Messages[0].Text, got.Messages[0].From.Email, got.Seq, got.Note})
	assert.Equal(t, 1, ok[chats](danas, m{"command": "list"}).Chats[0].New, "what an assistant read is not read by the person")

	ok[m](danas, m{"command": "react", "chat": first.Chat, "message": first.Message.ID, "reaction": "thanks"})
	long := strings.Repeat("é", textShown+10)
	answer := ok[sent](danas, m{"command": "send", "chat": first.Chat, "text": long, "reply_to": first.Message.ID})
	assert.Equal(t, "Helper", answer.Message.SentWith)
	news := ok[page](kims, m{"command": "read", "chat": first.Chat, "after": got.Seq})
	require.Len(t, news.Messages, 1)
	assert.Equal(t, []any{true, first.Message.ID, int64(2)}, []any{news.Messages[0].Cut, news.Messages[0].ReplyTo, news.Seq})
	thread := ok[page](kims, m{"command": "read", "chat": first.Chat, "message": first.Message.ID})
	require.Len(t, thread.Messages, 2)
	assert.Equal(t, []any{long, "thanks"}, []any{thread.Messages[1].Text, thread.Messages[0].Reactions[0].Reaction})
	ok[m](danas, m{"command": "react", "chat": first.Chat, "message": first.Message.ID, "reaction": "thanks", "on": false})
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chat_reactions`))

	changed := ok[sent](kims, m{"command": "edit", "people": []string{ruiz}, "message": first.Message.ID, "text": "The export of May is ready"})
	assert.NotNil(t, changed.Message.EditedAt)
	hits := ok[found](danas, m{"command": "search", "query": "export of may"})
	require.Len(t, hits.Messages, 1)
	assert.Equal(t, "Kim Lee", hits.Messages[0].ChatName)
	assert.Empty(t, ok[found](danas, m{"command": "search", "query": "export of may", "project": "website"}).Messages, "looked for in another chat")
	assert.EqualValues(t, 1, ok[m](danas, m{"command": "mark_read", "chat": first.Chat, "seq": 1})["read_seq"])
	assert.Zero(t, ok[chats](danas, m{"command": "list", "new": true}).Total)
	assert.EqualValues(t, 2, ok[m](kims, m{"command": "mark_read", "chat": first.Chat})["read_seq"])

	inSite := ok[sent](kims, m{"command": "send", "project": "website", "text": "See WEB-1, @dana(example.com)"})
	assert.Equal(t, []any{site, "Website"}, []any{inSite.Chat, inSite.ChatName})
	what := ok[about](danas, m{"command": "about", "project": site})
	assert.Equal(t, []any{[]string{"WEB-1"}, 2}, []any{what.Work, len(what.People)})
	ok[m](kims, m{"command": "delete", "chat": first.Chat, "message": first.Message.ID})
	gone := ok[page](danas, m{"command": "read", "chat": first.Chat})
	assert.Equal(t, []any{true, ""}, []any{gone.Messages[0].Deleted, gone.Messages[0].Text})

	for name, args := range map[string]m{
		"no chat": {"command": "read"}, "two chats": {"command": "read", "chat": "cht_1", "project": site}, "no message": {"command": "edit", "chat": first.Chat, "text": "x"},
		"no file": {"command": "read_file", "chat": first.Chat}, "a file of a project": {"command": "read_file", "project": site, "file": "f"},
		"a chat of others": {"command": "read", "chat": "cht_nothing"}, "nobody yet": {"command": "read", "people": "Dana Cole"},
		"a project that is two": {"command": "read", "project": "web"}, "a project they do not open": {"command": "read", "project": "payroll"},
		"no text": {"command": "send", "chat": first.Chat}, "by the other's message": {"command": "edit", "chat": first.Chat, "message": answer.Message.ID, "text": "mine"},
	} {
		assert.NotEmpty(t, kims.refused(args), name)
	}
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM chats WHERE people_key IS NOT NULL`), "to read makes no chat")
}

// as is the context of a tool call of somebody.
func (w *world) as(email string) context.Context {
	ctx := middleware.WithPlatformContext(w.t.Context(), &middleware.PlatformContext{AuthType: middleware.AuthTypeOAuth})
	return mcpcontext.WithCaller(ctx, mcpcontext.Caller{UserID: "id-" + email, Email: email, AuthType: middleware.AuthTypeOAuth})
}

// A name that fits two people is not guessed at: nothing is sent, and both are offered.
func TestNobodyIsGuessed_RealDB(t *testing.T) {
	w := newWorld(t)
	kims := w.assistant(kim, claude(), middleware.PlatformContext{})
	why := kims.refused(m{"command": "send", "people": "dana", "text": "secret"})
	for _, part := range []string{"Dana Ruiz (" + ruiz + ")", "Dana Cole (" + cole + ")", "Nothing was sent"} {
		assert.Contains(t, why, part)
	}
	for name, holds := range map[string]string{
		"Kim":     "Kimberly Stone", // the caller is not offered, and a part of a name is asked about
		"Pat":     "Nobody",         // from outside the organization
		"Zed":     "Nobody",
		"Dana R.": "Dana",
		"!":       "not a name",
	} {
		assert.Contains(t, kims.refused(m{"command": "send", "people": name, "text": "secret"}), holds, name)
	}
	assert.Contains(t, kims.refused(m{"command": "send", "people": []string{"Dana Ruiz", "Dana", "Zed"}, "text": "secret"}), "Zed")
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chats WHERE id <> 'general'`)+w.count(`SELECT COUNT(*) FROM chat_messages`))

	got := ok[sent](kims, m{"command": "send", "people": []string{"DANA cole", "ruiz"}, "text": "both of you"})
	assert.Len(t, got.People, 2)
	again := ok[sent](kims, m{"command": "send", "people": []string{ruiz, cole, ruiz}, "text": "again"})
	assert.Equal(t, got.Chat, again.Chat)
}

// Somebody else's assistant, a key that somebody else made and an automation read and
// list nothing of a direct chat, by whatever they name it.
func TestOthersReadNothing_RealDB(t *testing.T) {
	w := newWorld(t)
	kims := w.assistant(kim, claude(), middleware.PlatformContext{})
	s := ok[sent](kims, m{"command": "send", "people": ruiz, "text": "planted-secret"})
	others := map[string]*assistant{
		"another person": w.assistant(cole, claude(), middleware.PlatformContext{}),
		"a key of the configuration for one of them": w.assistant(kim, claude(), middleware.PlatformContext{AuthType: middleware.AuthTypeAPIKey}),
		"an automation of one of them":               w.assistant(kim, claude(), middleware.PlatformContext{AuthType: mcpcontext.AuthTypeScript}),
		// A draft is signed in as the person who drafts it, and what it reads is kept.
		drafted: w.assistant(kim, claude(), middleware.PlatformContext{Source: middleware.SourceScript}),
	}
	for name, a := range others {
		for _, args := range []m{
			{"command": "list"}, {"command": "read", "chat": s.Chat}, {"command": "read", "chat": s.Chat, "message": s.Message.ID}, {"command": "about", "chat": s.Chat},
			{"command": "read", "chat": s.Chat, "after": 0, "wait_seconds": 1}, {"command": "search", "query": "planted"}, {"command": "search", "query": "planted", "chat": s.Chat},
			{"command": "read", "people": ruiz}, {"command": "edit", "chat": s.Chat, "message": s.Message.ID, "text": "x"}, {"command": "delete", "chat": s.Chat, "message": s.Message.ID},
			{"command": "react", "chat": s.Chat, "message": s.Message.ID, "reaction": "heart"}, {"command": "mark_read", "chat": s.Chat}, {"command": "send", "chat": s.Chat, "text": "x"},
		} {
			answer := said(a.call(args))
			assert.NotContains(t, answer, "planted-secret", "%s: %v", name, args)
			if name == drafted {
				assert.Equal(t, notInRuns, answer, "%v", args)
			}
			if args["command"] == "list" || args["command"] == "search" {
				assert.NotContains(t, answer, s.Chat, "%s: %v", name, args)
			}
		}
	}
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM chat_messages WHERE deleted_at IS NULL`))
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chat_reactions`))
}

// A wait ends within a second of a message of somebody else, and empty where nobody
// wrote.
func TestItWaits_RealDB(t *testing.T) {
	w := newWorld(t)
	kims := w.assistant(kim, claude(), middleware.PlatformContext{})
	danas := w.assistant(ruiz, claude(), middleware.PlatformContext{})
	s := ok[sent](kims, m{"command": "send", "people": ruiz, "text": "question"})
	began := time.Now()
	none := ok[page](kims, m{"command": "read", "chat": s.Chat, "after": s.Message.Seq, "wait_seconds": 1})
	assert.Equal(t, []any{0, s.Message.Seq, nothingCame}, []any{len(none.Messages), none.Seq, none.Note})
	assert.InDelta(t, 1, time.Since(began).Seconds(), 0.9)

	type came struct {
		page page
		at   time.Time
	}
	got := make(chan came, 1)
	go func() {
		got <- came{ok[page](kims, m{"command": "read", "chat": s.Chat, "after": s.Message.Seq, "wait_seconds": 30}), time.Now()}
	}()
	// Longer than one request of the wait, so that more than one is made.
	time.Sleep(chat.MaxWait + 500*time.Millisecond)
	ok[sent](danas, m{"command": "send", "chat": s.Chat, "text": "answer", "reply_to": s.Message.ID})
	sentAt := time.Now()
	c := <-got
	require.Len(t, c.page.Messages, 1)
	assert.Equal(t, []any{"answer", int64(2)}, []any{c.page.Messages[0].Text, c.page.Seq})
	assert.Less(t, c.at.Sub(sentAt), time.Second)
}

func TestAssistantsPauseForAPerson_RealDB(t *testing.T) {
	w := newWorld(t)
	kims := w.assistant(kim, claude(), middleware.PlatformContext{})
	danas := w.assistant(ruiz, claude(), middleware.PlatformContext{})
	id := ok[sent](kims, m{"command": "send", "people": ruiz, "text": "1"}).Chat
	for i := 1; i < chat.PauseAfter; i++ {
		ok[sent]([]*assistant{kims, danas}[i%2], m{"command": "send", "chat": id, "text": "x"})
	}
	assert.Contains(t, danas.refused(m{"command": "send", "chat": id, "text": "one more"}), "go_on")
	ok[sent](danas, m{"command": "send", "chat": id, "text": "one more", "go_on": true})
}

func (w *world) upload(email, id, name string, data []byte) string {
	w.t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	part, err := form.CreateFormFile("file", name)
	require.NoError(w.t, err)
	_, err = part.Write(data)
	require.NoError(w.t, err)
	require.NoError(w.t, form.Close())
	r := httptest.NewRequestWithContext(w.t.Context(), http.MethodPost, at(id, "files"), &b)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("X-Person", email)
	rw := httptest.NewRecorder()
	w.mux.ServeHTTP(rw, r)
	require.Equal(w.t, http.StatusCreated, rw.Code, rw.Body.String())
	var f chat.File
	require.NoError(w.t, json.Unmarshal(rw.Body.Bytes(), &f))
	return f.ID
}

func TestAFileIsRead_RealDB(t *testing.T) {
	w := newWorld(t)
	kims := w.assistant(kim, claude(), middleware.PlatformContext{})
	id := ok[sent](kims, m{"command": "send", "people": ruiz, "text": "1"}).Chat
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	text, picture, other := w.upload(kim, id, "résumé.csv", []byte("a,b\n1,2")), w.upload(kim, id, "p.png", png), w.upload(kim, id, "x.bin", []byte{0, 1, 2})
	got := ok[content](kims, m{"command": "read_file", "chat": id, "file": text})
	assert.Equal(t, []any{"résumé.csv", "a,b\n1,2", 7}, []any{got.Name, got.Text, got.Size})
	// Nearly as large as a file may be, which is more than other answers may have.
	large := w.upload(kim, id, "log.txt", bytes.Repeat([]byte("line\n"), 24<<20/5))
	got = ok[content](kims, m{"command": "read_file", "chat": id, "file": large})
	assert.Equal(t, []any{24 << 20 / 5 * 5, true}, []any{got.Size, got.Cut})
	res := kims.call(m{"command": "read_file", "chat": id, "file": picture})
	require.Len(t, res.Content, 2)
	assert.Equal(t, []any{png, "image/png"}, []any{res.Content[1].(*mcp.ImageContent).Data, res.Content[1].(*mcp.ImageContent).MIMEType})
	assert.Contains(t, ok[content](kims, m{"command": "read_file", "chat": id, "file": other}).Note, "https://p.example.com/portal/chat/"+id)
	assert.NotEmpty(t, w.assistant(ruiz, claude(), middleware.PlatformContext{}).refused(m{"command": "read_file", "chat": id, "file": text}), "it is not sent yet")
}
