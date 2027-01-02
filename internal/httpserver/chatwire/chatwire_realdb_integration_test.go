//go:build integration

package chatwire

import (
	"bytes"
	"context"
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

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectpagewire"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/live"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/discussion"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const (
	priya  = "priya@example.com"
	sam    = "sam@example.com"
	olga   = "olga@example.com"
	quiet  = "quiet@example.com"
	client = "client@example.org"
)

// rolesOf is the role of each person, which the platform keeps of their last sign-in.
var rolesOf = map[string]string{priya: "web", sam: "web", olga: "web", quiet: "quiet", client: "client"}

type blobs struct {
	mu   sync.Mutex
	held map[string][]byte
}

func (b *blobs) PutObject(_ context.Context, _, key string, data []byte, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held[key] = data
	return nil
}

func (b *blobs) PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, kind string) (int64, error) {
	data, err := io.ReadAll(body)
	return int64(len(data)), errors.Join(err, b.PutObject(ctx, bucket, key, data, kind))
}

func (b *blobs) GetObject(_ context.Context, _, key string) ([]byte, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.held[key]
	if !ok {
		return nil, "", errors.New("no such key")
	}
	return data, "", nil
}

func (b *blobs) DeleteObject(_ context.Context, _, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.held, key)
	return nil
}

// mounted is the chats as the server puts them together, over a real database, with
// the project p1 of priya's, which sam, quiet and client are members of.
type mounted struct {
	t     *testing.T
	p     *platform.Platform
	mux   *http.ServeMux
	chats *Chats
	files *blobs
	talks *discussion.Service
}

func as(ctx context.Context, email string) context.Context {
	return access.ContextWithUser(ctx, &access.User{UserID: email, Email: email, Roles: []string{rolesOf[email]}, FromCookie: true, AuthType: "browser_session"})
}

// areasOf is what the portal shows to whom.
func areasOf(p *platform.Platform) func(roles []string) persona.PortalAccess {
	return func(roles []string) persona.PortalAccess {
		per, _ := p.PersonaRegistry().GetForRoles(roles)
		return per.PortalPermissions(nil)
	}
}
func mount(t *testing.T) mounted {
	t.Helper()
	_, dsn := testdb.NewWithDSN(t)
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: new(true), PublicBaseURL: "https://p.example.com"},
		Sessions: platform.SessionsConfig{Handles: platform.SessionHandlesConfig{Enabled: new(bool)}},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"web-team": {DisplayName: "Web team", Roles: []string{"web"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}},
			"quiet":    {DisplayName: "Quiet", Roles: []string{"quiet"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}, Portal: &persona.PortalAccess{Feedback: new(bool)}},
			"client":   {DisplayName: "Client", Roles: []string{"client"}, External: true},
		}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	m := mounted{t: t, p: p, mux: http.NewServeMux(), files: &blobs{held: map[string][]byte{}}}
	for email, role := range rolesOf {
		m.run(`INSERT INTO users (email, first_name, source, confirmed, roles) VALUES ($1, $2, 'test', true, jsonb_build_array($3::text))`, email, strings.Split(email, "@")[0], role)
	}
	require.NoError(t, peoplewire.Service(p).Resolver.Reload(t.Context()))
	m.run(`INSERT INTO projects (id, name, created_by, work_key) VALUES ('p1', 'Harbor', $1, 'HAR')`, priya)
	for email, role := range map[string]string{priya: "lead", sam: "member", quiet: "member", client: "member"} {
		m.run(`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('p1', $1, $2, $3)`, email, role, priya)
	}
	on := func(u *access.User) bool { return u != nil && slices.Contains([]string{priya, sam}, u.Email) }
	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		in := knowledgepage.ProjectAccess{Projects: []string{}, Person: access.InPerson(ctx), Chats: portalperm.ShowsChats(ctx)}
		if on(access.GetUser(ctx)) {
			in.Projects = []string{"p1"}
		}
		return in
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	resource.InstallProjectFolderRule(func(address string, _ []string) (read, write []string) {
		if on(&access.User{Email: address}) {
			return []string{"p1"}, []string{"p1"}
		}
		return nil, nil
	})
	t.Cleanup(func() { resource.InstallProjectFolderRule(nil) })
	libscope.InstallProjects(func(context.Context, string) (bool, error) { return true, nil })
	t.Cleanup(func() { libscope.InstallProjects(nil) })

	talks := discussion.New(discussion.Config{
		DB: p.DB(), Threads: threads.NewPostgresThreadStore(p.DB()),
		Reach: threadreach.New(threadreach.Config{Access: access.New(access.Config{PortalPermissions: areasOf(p)}), KnowledgePages: knowledgepage.NewPostgresStore(p.DB()), Directory: p.UserStore()}),
	})
	claims := func(r *http.Request) (*resource.Claims, error) {
		u := access.GetUser(r.Context())
		c := resource.BuildClaims(u.UserID, u.Email, "", u.Roles, false)
		return &c, nil
	}
	kept := resource.Deps{Store: resource.NewPostgresStore(p.DB()), S3Client: m.files, S3Bucket: "b", Trash: resourcetrash.New(p.DB(), m.files, "b")}
	talks.Keep(kept, claims)
	m.talks = talks
	kept.Discussion = talks.Place
	wrap := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if who := r.Header.Get("X-Who"); who != "" {
				r = r.WithContext(portalperm.WithAccess(as(r.Context(), who), areasOf(p)([]string{rolesOf[who]})))
			}
			h.ServeHTTP(w, r)
		})
	}
	library := wrap(resource.NewHandler(kept, claims, nil))
	m.mux.Handle("/api/v1/resources/", library)
	m.mux.Handle("/api/v1/resources", library)

	notify, err := notifydelivery.New(notifydelivery.Config{DB: p.DB()})
	require.NoError(t, err)
	t.Cleanup(notify.Stop)
	m.chats = Build(notify)
	tell, err := m.chats.mayTell(t.Context(), notification.Notification{Payload: notification.Payload{Kind: notification.KindChat}})
	require.ErrorIs(t, err, errNotReady, "a notice waits for the chats")
	assert.False(t, tell)
	hears, err := m.chats.MayHear(as(t.Context(), sam), "p1")
	require.NoError(t, err)
	assert.False(t, hears)
	m.chats.Mount(m.mux, p, Deps{Wrap: wrap, Notify: notify, Discussion: talks, Live: live.New(p.DB(), dsn), Search: p.KnowledgeRouter(), Portal: areasOf(p)})
	t.Cleanup(m.chats.Close)
	return m
}

func (m mounted) run(query string, args ...any) {
	m.t.Helper()
	_, err := m.p.DB().ExecContext(m.t.Context(), query, args...)
	require.NoError(m.t, err)
}

// ask is a route of the chats as who, which has to answer want.
func (m mounted) ask(who string, want int, method, path string, body io.Reader, kind string) map[string]any {
	m.t.Helper()
	r := httptest.NewRequestWithContext(m.t.Context(), method, "/api/v1/portal/chats"+path, body)
	r.Header.Set("X-Who", who)
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	w := httptest.NewRecorder()
	m.mux.ServeHTTP(w, r)
	require.Equal(m.t, want, w.Code, "%s %s %s: %s", who, method, path, w.Body.String())
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func (m mounted) say(who string, want int, body string) map[string]any {
	m.t.Helper()
	return m.ask(who, want, http.MethodPost, "/p1/messages", strings.NewReader(body), "application/json")
}

func form(t *testing.T, field, name, content string) (io.Reader, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	part, err := w.CreateFormFile(field, name)
	require.NoError(t, err)
	_, err = io.WriteString(part, content)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return &b, w.FormDataContentType()
}

// Who opens the project talks in its chat: nobody who is not on its team, of an
// external persona, or whose portal has no Feedback, whatever the team says of them.
func TestWhoOpensAProjectsChat_RealDB(t *testing.T) {
	m := mount(t)
	first := m.say(priya, http.StatusCreated, `{"text":"The harbor shop opens on Friday","key":"k1"}`)
	assert.Equal(t, "p1", first["chat"])
	assert.NotEmpty(t, m.ask(sam, http.StatusOK, http.MethodGet, "/p1/messages", nil, "")["messages"])
	for _, who := range []string{olga, quiet, client} {
		m.ask(who, http.StatusNotFound, http.MethodGet, "/p1/messages", nil, "")
		m.say(who, http.StatusNotFound, `{"text":"me too","key":"k2"}`)
		hears, err := m.chats.MayHear(as(t.Context(), who), "p1")
		require.NoError(t, err)
		assert.False(t, hears, who)
	}
	hears, err := m.chats.MayHear(as(t.Context(), sam), "p1")
	require.NoError(t, err)
	assert.True(t, hears)

	tells := func(who string) bool {
		tell, err := m.chats.mayTell(t.Context(), notification.Notification{Recipient: who, Payload: notification.Payload{Kind: notification.KindChat, ItemID: "p1"}})
		require.NoError(t, err)
		return tell
	}
	assert.Equal(t, []bool{true, false, false}, []bool{tells(sam), tells(olga), tells(client)})
	other, err := m.chats.mayTell(t.Context(), notification.Notification{Recipient: olga, Payload: notification.Payload{Kind: notification.KindAsset}})
	require.NoError(t, err)
	assert.True(t, other, "a notice of something else is not the chats' to judge")

	people, err := projectpagewire.Directory(m.p)(t.Context())
	require.NoError(t, err)
	assert.NotEmpty(t, people)
	of := &projects{reg: m.p.PersonaRegistry(), portal: areasOf(m.p), admin: func([]string) bool { return false }}
	find := func(ctx context.Context, role string) []knowledge.Hit {
		hits, err := finds(m.chats.svc.Load(), of, "https://p.example.com/")(ctx, knowledge.Query{
			Intent: "friday harbor", Limit: 5, Caller: knowledge.Caller{Email: sam, Roles: []string{role}},
		})
		require.NoError(t, err)
		return hits
	}
	assert.Empty(t, find(as(t.Context(), sam), "quiet"), "whom the portal shows no Feedback")
	assert.Empty(t, find(middleware.WithPlatformContext(as(t.Context(), sam), &middleware.PlatformContext{Source: middleware.SourceScript}), "web"), "an automation reads no chat")
	hits := find(as(t.Context(), sam), "web")
	require.Len(t, hits, 1)
	id, _ := first["id"].(string)
	assert.Equal(t, []any{"https://p.example.com/portal/chat/p1#message-" + id, priya, knowledge.SourceFeedback}, []any{hits[0].PortalURL, hits[0].CapturedBy, hits[0].Source})
	assert.Contains(t, hits[0].Text, "Harbor")
}

// A file of a project's chat is kept in the project's Resources, by their own route.
func TestAFileOfAProjectsChatIsInItsResources_RealDB(t *testing.T) {
	m := mount(t)
	body, kind := form(t, "file", "plan.txt", "the plan")
	up := m.ask(sam, http.StatusCreated, http.MethodPost, "/p1/files", body, kind)
	id, _ := up["id"].(string)
	assert.Equal(t, "plan.txt", up["name"])
	send, err := json.Marshal(map[string]any{"text": "", "files": []string{id}, "key": "k1"})
	require.NoError(t, err)
	sent := m.say(sam, http.StatusCreated, string(send))
	files, _ := sent["files"].([]any)
	require.Len(t, files, 1)
	m.ask(sam, http.StatusNotFound, http.MethodDelete, "/p1/files/"+id, nil, "")
	var waiting int
	require.NoError(t, m.p.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM portal_thread_uploads`).Scan(&waiting))
	assert.Zero(t, waiting, "it is in a message, so nothing takes it for one that nobody posted")

	body, kind = form(t, "file", "draft.txt", "not sent")
	draft, _ := m.ask(sam, http.StatusCreated, http.MethodPost, "/p1/files", body, kind)["id"].(string)
	m.ask(priya, http.StatusNotFound, http.MethodDelete, "/p1/files/"+draft, nil, "")
	m.ask(sam, http.StatusNoContent, http.MethodDelete, "/p1/files/"+draft, nil, "")

	body, kind = form(t, "other", "plan.txt", "the plan")
	m.ask(sam, http.StatusBadRequest, http.MethodPost, "/p1/files", body, kind)
	m.ask(sam, http.StatusBadRequest, http.MethodPost, "/p1/files", strings.NewReader("{}"), "application/json")
	m.say(sam, http.StatusBadRequest, `{"text":"see","files":["res_nothing"],"key":"k3"}`)
	body, kind = form(t, "file", "plan.txt", "the plan")
	m.ask(olga, http.StatusNotFound, http.MethodPost, "/p1/files", body, kind)
}

// The routes an open chat reads beside its messages: what changed, who writes in it,
// what it alerts about, and who is in it.
func TestAnOpenChat_RealDB(t *testing.T) {
	m := mount(t)
	first := m.say(priya, http.StatusCreated, `{"text":"The harbor shop opens on Friday","key":"k1"}`)
	got := m.ask(sam, http.StatusOK, http.MethodGet, "/p1/changes?since=0", nil, "")
	changed, _ := got["messages"].([]any)
	require.Len(t, changed, 1)
	assert.Equal(t, first["id"], changed[0].(map[string]any)["id"])
	m.ask(sam, http.StatusBadRequest, http.MethodGet, "/p1/changes?since=last", nil, "")
	m.ask(olga, http.StatusNotFound, http.MethodGet, "/p1/changes", nil, "")

	m.ask(priya, http.StatusNoContent, http.MethodPost, "/p1/writing", nil, "")
	m.ask(olga, http.StatusNotFound, http.MethodPost, "/p1/writing", nil, "")
	assert.Equal(t, []any{}, m.ask(sam, http.StatusOK, http.MethodGet, "/p1/writing", nil, "")["people"])
	m.ask(olga, http.StatusNotFound, http.MethodGet, "/p1/writing", nil, "")

	set := func(who string, want int, body string) map[string]any {
		return m.ask(who, want, http.MethodPut, "/p1/level", strings.NewReader(body), "application/json")
	}
	assert.Equal(t, "none", set(sam, http.StatusOK, `{"level":"none"}`)["level"])
	assert.Equal(t, "none", m.ask(sam, http.StatusOK, http.MethodGet, "/p1", nil, "")["level"])
	set(sam, http.StatusBadRequest, `{"level":"loud"}`)
	set(sam, http.StatusBadRequest, `level`)
	set(sam, http.StatusRequestEntityTooLarge, `{"level":"`+strings.Repeat("a", 1<<20)+`"}`)
	set(olga, http.StatusNotFound, `{"level":"none"}`)

	about := m.ask(sam, http.StatusOK, http.MethodGet, "/p1/about", nil, "")
	people, _ := json.Marshal(about["people"])
	for who, in := range map[string]bool{priya: true, sam: true, olga: false, client: false} {
		assert.Equal(t, in, strings.Contains(string(people), who), "%s: %s", who, people)
	}
	chats, _ := m.ask(sam, http.StatusOK, http.MethodGet, "", nil, "")["chats"].([]any)
	require.Len(t, chats, 2)
	assert.Equal(t, []any{"p1", "general"}, []any{chats[0].(map[string]any)["id"], chats[1].(map[string]any)["id"]})
	chats, _ = m.ask(olga, http.StatusOK, http.MethodGet, "", nil, "")["chats"].([]any)
	require.Len(t, chats, 1, "somebody on no team")
	assert.Equal(t, "general", chats[0].(map[string]any)["id"])
}

// General takes whom the portal shows chats, and a file sent in it is in the folder of
// General in the Global library, where nobody of them may write by themselves.
func TestGeneral_RealDB(t *testing.T) {
	m := mount(t)
	shown := func(who string) context.Context {
		return portalperm.WithAccess(as(t.Context(), who), areasOf(m.p)([]string{rolesOf[who]}))
	}
	for who, want := range map[string]bool{sam: true, olga: true, quiet: false, client: false} {
		hears, err := m.chats.MayHear(shown(who), chat.GeneralID)
		require.NoError(t, err)
		assert.Equal(t, want, hears, "hears: %s", who)
		tell, err := m.chats.mayTell(t.Context(), notification.Notification{Recipient: who, Payload: notification.Payload{Kind: notification.KindChat, ItemID: chat.GeneralID}})
		require.NoError(t, err)
		assert.Equal(t, want, tell, "is told: %s", who)
	}
	post := func(who, body string) map[string]any {
		t.Helper()
		return m.ask(who, http.StatusCreated, http.MethodPost, "/general/messages", strings.NewReader(body), "application/json")
	}
	said := post(olga, `{"text":"The harbor fair is on Friday, @sam(example.com) @client(example.org) @quiet(example.com)","key":"g1"}`)
	var told string
	require.NoError(t, m.p.DB().QueryRowContext(t.Context(), `SELECT string_agg(recipient, ',') FROM notifications WHERE payload->>'item_id' = 'general'`).Scan(&told))
	assert.Equal(t, sam, told, "somebody of an external persona, or without chats, is told nothing")

	people, _ := json.Marshal(m.ask(sam, http.StatusOK, http.MethodGet, "/general/about", nil, "")["people"])
	for who, in := range map[string]bool{priya: true, olga: true, client: false} {
		assert.Equal(t, in, strings.Contains(string(people), who), who)
	}

	body, kind := form(t, "file", "plan.txt", "the plan")
	id, _ := m.ask(olga, http.StatusCreated, http.MethodPost, "/general/files", body, kind)["id"].(string)
	m.ask(sam, http.StatusNotFound, http.MethodDelete, "/general/files/"+id, nil, "")
	m.ask(olga, http.StatusNotFound, http.MethodDelete, "/p1/files/"+id, nil, "")
	files, _ := post(olga, `{"text":"","files":["`+id+`"],"key":"g2"}`)["files"].([]any)
	require.Len(t, files, 1)
	var where string
	require.NoError(t, m.p.DB().QueryRowContext(t.Context(), `SELECT scope || ':' || COALESCE(scope_id, '') || ':' || path FROM resources WHERE id = $1`, id).Scan(&where))
	assert.Equal(t, "global::chat", where)
	body, kind = form(t, "file", "plan.txt", "another plan")
	second := m.ask(sam, http.StatusCreated, http.MethodPost, "/general/files", body, kind)
	assert.NotEqual(t, "plan.txt", second["name"], "two files of one name are both kept")
	draft, _ := second["id"].(string)
	m.ask(sam, http.StatusNoContent, http.MethodDelete, "/general/files/"+draft, nil, "")

	of := &projects{reg: m.p.PersonaRegistry(), portal: areasOf(m.p), admin: func([]string) bool { return false }}
	hits, err := finds(m.chats.svc.Load(), of, "https://p.example.com/")(as(t.Context(), sam), knowledge.Query{Intent: "harbor fair", Limit: 5, Caller: knowledge.Caller{Email: sam, Roles: []string{"web"}}})
	require.NoError(t, err)
	require.Len(t, hits, 1)
	key, _ := said["id"].(string)
	assert.Equal(t, "https://p.example.com/portal/chat/general#message-"+key, hits[0].PortalURL)
	assert.Contains(t, hits[0].Text, "Message in the channel General")
}

// The files of a deleted message are erased with its text when the time of the Trash
// is over. One that somebody took out of the chat's folder is theirs to keep.
func TestTheFilesOfADeletedMessageAreErased_RealDB(t *testing.T) {
	m := mount(t)
	var ids, messages []string
	for _, name := range []string{"deleted.txt", "moved.txt", "there.txt"} {
		body, kind := form(t, "file", name, "what "+name+" holds")
		id, _ := m.ask(sam, http.StatusCreated, http.MethodPost, "/p1/files", body, kind)["id"].(string)
		send, err := json.Marshal(map[string]any{"text": "see " + name, "files": []string{id}, "key": name})
		require.NoError(t, err)
		message, _ := m.say(sam, http.StatusCreated, string(send))["id"].(string)
		ids, messages = append(ids, id), append(messages, message)
	}
	for _, message := range messages[:2] {
		m.ask(sam, http.StatusNoContent, http.MethodDelete, "/p1/messages/"+message, nil, "")
	}
	m.run(`UPDATE resources SET path = 'plans' WHERE id = $1`, ids[1])
	left := func() (names []string) {
		t.Helper()
		rows, err := m.p.DB().QueryContext(t.Context(), `SELECT filename FROM resources WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY filename`, pq.Array(ids))
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var name string
			require.NoError(t, rows.Scan(&name))
			names = append(names, name)
		}
		require.NoError(t, rows.Err())
		return names
	}
	svc := sweeper(m.p, m.talks)
	_, err := svc.Run(t.Context(), time.Now().Add(-time.Hour), time.Time{})
	require.NoError(t, err)
	assert.Equal(t, []string{"deleted.txt", "moved.txt", "there.txt"}, left(), "before its time")
	_, err = svc.Run(t.Context(), time.Now().Add(time.Hour), time.Time{})
	require.NoError(t, err)
	assert.Equal(t, []string{"moved.txt", "there.txt"}, left())
	m.files.mu.Lock()
	for _, data := range m.files.held {
		assert.NotContains(t, string(data), "deleted.txt")
	}
	m.files.mu.Unlock()
	_, err = svc.Run(t.Context(), time.Now().Add(time.Hour), time.Time{})
	require.NoError(t, err)
	assert.Equal(t, []string{"moved.txt", "there.txt"}, left())
}
