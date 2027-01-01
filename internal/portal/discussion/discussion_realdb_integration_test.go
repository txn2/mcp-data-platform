//go:build integration

package discussion

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// store is object storage in memory.
type store struct {
	mu   sync.Mutex
	held map[string][]byte
}

func (s *store) PutObject(_ context.Context, _, key string, data []byte, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held[key] = data
	return nil
}

func (s *store) PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, ct string) (int64, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return 0, err
	}
	return int64(len(data)), s.PutObject(ctx, bucket, key, data, ct)
}

func (s *store) GetObject(_ context.Context, _, key string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.held[key]
	if !ok {
		return nil, "", errors.New("no such key")
	}
	return data, "", nil
}

func (s *store) DeleteObject(_ context.Context, _, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.held, key)
	return nil
}

func (s *store) keys() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.held)
}

// guard refuses a file that holds the word virus.
type guard struct{}

func (guard) AdmitFile(ctx context.Context, _ string, f filescan.File) error {
	body, err := f.Part(ctx, 0, f.Size)
	if err != nil {
		return err
	}
	if bytes.Contains(body, []byte("virus")) {
		return &filescan.RefusedError{Result: filescan.Result{Verdict: filescan.VerdictInfected, Signature: "Test"}}
	}
	return nil
}

type everybody struct{}

func (everybody) Get(_ context.Context, email string) (*user.User, error) {
	return &user.User{Email: email}, nil
}

// team is a project's team, which a test takes people off.
type team struct {
	mu    sync.Mutex
	roles map[string]string
}

func (m *team) of(email string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.roles[strings.ToLower(email)]
}

func (m *team) set(email, role string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roles[email] = role
}

type world struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	svc   *Service
	team  *team
	files *store
}

const (
	lead    = "lead@example.com"
	member  = "member@example.com"
	viewer  = "viewer@example.com"
	outside = "outside@example.com"
)

// newWorld's epics start at 11: a new project is given its first epic, number 1.
func newWorld(t *testing.T) *world {
	t.Helper()
	db := testdb.New(t)
	w := &world{
		t: t, db: db, mux: http.NewServeMux(), files: &store{held: map[string][]byte{}},
		team: &team{roles: map[string]string{lead: "lead", member: "member", viewer: "viewer"}},
	}
	w.run(`INSERT INTO projects (id, name, created_by, work_key) VALUES ('p1', 'Stores', 'x', 'OPS'), ('p2', 'Payroll', 'x', 'PAY')`)
	for _, pg := range [][3]string{{"kp_item", "Order the tills", "p1"}, {"kp_epic", "Open the store", "p1"}, {"kp_other", "Ongoing", "p1"}, {"kp_page", "Floor plan & notes", "p1"}, {"kp_theirs", "Salaries", "p2"}} {
		w.run(`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_email, project_id) VALUES ($1, $1, $2, '', $3, $4)`, pg[0], pg[1], lead, pg[2])
	}
	w.run(`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp_free', 'free', 'Free', '')`)
	w.run(`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) VALUES
		('kp_epic', 'p1', 'epic', 11, NULL), ('kp_other', 'p1', 'epic', 12, NULL), ('kp_item', 'p1', 'work_item', 42, 'kp_epic'), ('kp_theirs', 'p2', 'work_item', 7, NULL)`)

	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		if u := access.GetUser(ctx); u != nil && w.team.of(u.Email) != "" {
			return knowledgepage.ProjectAccess{Projects: []string{"p1"}}
		}
		return knowledgepage.ProjectAccess{Projects: []string{}}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	resource.InstallProjectFolderRule(func(address string, _ []string) (read, write []string) {
		switch w.team.of(address) {
		case "":
			return nil, nil
		case "viewer":
			return []string{"p1"}, nil
		}
		return []string{"p1"}, []string{"p1"}
	})
	t.Cleanup(func() { resource.InstallProjectFolderRule(nil) })
	libscope.InstallProjects(func(context.Context, string) (bool, error) { return true, nil })
	t.Cleanup(func() { libscope.InstallProjects(nil) })

	pages := knowledgepage.NewPostgresStore(db)
	checker := access.New(access.Config{PortalPermissions: func([]string) persona.PortalAccess { return persona.FullPortalAccess() }})
	reach := threadreach.New(threadreach.Config{Access: checker, KnowledgePages: pages, Directory: everybody{}})
	threadStore := threads.NewPostgresThreadStore(db)
	w.svc = New(Config{
		DB: db, Threads: threadStore, Reach: reach, Scanner: guard{},
		Leads: func(_ context.Context, u *access.User, _ string) bool { return w.team.of(u.Email) == "lead" },
	})
	claims := func(r *http.Request) (*resource.Claims, error) {
		u := access.GetUser(r.Context())
		c := resource.BuildClaims(u.UserID, u.Email, "", u.Roles, false)
		return &c, nil
	}
	files := resource.Deps{Store: resource.NewPostgresStore(db), S3Client: w.files, S3Bucket: "b", Trash: resourcetrash.New(db, w.files, "b")}
	w.svc.Keep(files, claims)
	files.Discussion = w.svc.Place
	h := resource.NewHandler(files, claims, nil)
	w.mux.Handle("/api/v1/resources/", h)
	w.mux.Handle("/api/v1/resources", h)
	feedbackapi.New(feedbackapi.Config{Threads: threadStore, KnowledgePages: pages, Access: checker, Reach: reach, Discussion: w.svc}).Register(w.mux)
	w.svc.Mount(w.mux, func(h http.Handler) http.Handler { return h })
	return w
}

func (w *world) run(q string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(q, args...)
	require.NoError(w.t, err)
}

func (w *world) count(q string, args ...any) (n int) {
	w.t.Helper()
	require.NoError(w.t, w.db.QueryRow(q, args...).Scan(&n))
	return n
}

// ask sends a request as who, and answers its status and its body.
func (w *world) ask(who, method, path string, body any) (int, map[string]any) {
	w.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(w.t, err)
	return w.send(who, httptest.NewRequest(method, path, bytes.NewReader(raw)))
}

func (w *world) send(who string, r *http.Request) (int, map[string]any) {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: "sub-" + who, Email: who})))
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	}
	return rec.Code, out
}

// upload attaches a file to a comment that is not posted yet.
func (w *world) upload(who, page, name, content string, fields ...string) (int, map[string]any) {
	w.t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	require.NoError(w.t, form.WriteField("discussion", page))
	for i := 0; i < len(fields); i += 2 {
		require.NoError(w.t, form.WriteField(fields[i], fields[i+1]))
	}
	part, err := form.CreateFormFile("file", name)
	require.NoError(w.t, err)
	_, err = io.WriteString(part, content)
	require.NoError(w.t, err)
	require.NoError(w.t, form.Close())
	r := httptest.NewRequest(http.MethodPost, "/api/v1/resources", &buf)
	r.Header.Set("Content-Type", form.FormDataContentType())
	return w.send(who, r)
}

// attached uploads a file and is its id.
func (w *world) attached(who, page, name, content string) string {
	w.t.Helper()
	status, res := w.upload(who, page, name, content)
	require.Equal(w.t, http.StatusCreated, status, "%v", res)
	return res["id"].(string)
}

// comment opens a thread on a page and is its id and its first message.
func (w *world) comment(who, page, text string, files ...string) (thread string, event map[string]any) {
	w.t.Helper()
	status, out := w.ask(who, http.MethodPost, "/api/v1/portal/threads", map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": page, "body": text, "format": "markdown", "attachments": files,
	})
	require.Equal(w.t, http.StatusCreated, status, "%v", out)
	thread = out["id"].(string)
	return thread, w.events(who, thread)[0]
}

func (w *world) events(who, thread string) []map[string]any {
	w.t.Helper()
	status, out := w.ask(who, http.MethodGet, "/api/v1/portal/threads/"+thread+"/events", nil)
	require.Equal(w.t, http.StatusOK, status, "%v", out)
	var events []map[string]any
	for key := range out {
		if list, ok := out[key].([]any); ok {
			for _, e := range list {
				events = append(events, e.(map[string]any))
			}
		}
	}
	return events
}

func file(event map[string]any, i int) map[string]any {
	files, _ := event["files"].([]any)
	if i >= len(files) {
		return nil
	}
	return files[i].(map[string]any)
}

func ofPage(what, page string) string {
	return ofPagePath + "/" + what + "?knowledge_page_id=" + url.QueryEscape(page)
}

// TestFilesOfADiscussionRealDB: anybody on the team attaches a file to a
// comment on an epic, a work item and another page, and it is kept in that
// discussion's folder of the project's library.
func TestFilesOfADiscussionRealDB(t *testing.T) {
	w := newWorld(t)
	for page, folder := range map[string]string{"kp_item": "discussions/ops-42", "kp_epic": "discussions/ops-11", "kp_page": "discussions/floor-plan-notes"} {
		for _, who := range []string{lead, member, viewer} {
			id := w.attached(who, page, "Floor Plan.pdf", "%PDF-1.4 "+who)
			_, event := w.comment(who, page, "", id, "mcp:resource:"+id)
			require.Len(t, event["files"], 1, "a file named twice is attached once")
			assert.Equal(t, "Floor Plan.pdf", file(event, 0)["name"])
			assert.Equal(t, "application/pdf", file(event, 0)["mime_type"])
			assert.Equal(t, 1, w.count(`SELECT count(*) FROM resources WHERE id = $1 AND scope = 'project' AND scope_id = 'p1' AND path = $2`, id, folder), "%s %s", page, who)
		}
		status, got := w.ask(viewer, http.MethodGet, ofPage("files", page), nil)
		require.Equal(t, http.StatusOK, status)
		assert.Len(t, got["files"], 3)
		assert.Equal(t, folder, got["folder"])
		assert.Equal(t, "p1", got["project_id"])
		assert.Equal(t, "OPS", got["work_key"])
		assert.Equal(t, false, got["leads"], "a Viewer deletes nobody else's comments")
		_, got = w.ask(lead, http.MethodGet, ofPage("files", page), nil)
		assert.Equal(t, true, got["leads"])
	}
	assert.Equal(t, 3, w.count(`SELECT count(DISTINCT filename) FROM resources WHERE path = 'discussions/ops-42'`), "a taken name is numbered")
	assert.Zero(t, w.count(`SELECT count(*) FROM portal_thread_uploads`), "a posted file waits for nothing")

	// The epic of the item changes, and the item is archived and restored.
	w.run(`UPDATE project_work SET epic_id = 'kp_other' WHERE page_id = 'kp_item'`)
	w.run(`UPDATE project_work SET archived_at = NOW() WHERE page_id = 'kp_item'`)
	_, got := w.ask(member, http.MethodGet, ofPage("files", "kp_item"), nil)
	assert.Len(t, got["files"], 3)
	status, refused := w.upload(member, "kp_item", "late.txt", "x")
	assert.Equal(t, http.StatusConflict, status)
	assert.Contains(t, fmt.Sprint(refused), "archived")
	status, _ = w.ask(member, http.MethodPut, ofPage("following", "kp_item"), map[string]any{"following": false})
	assert.Equal(t, http.StatusConflict, status)
	w.run(`UPDATE project_work SET archived_at = NULL WHERE page_id = 'kp_item'`)
	status, _ = w.upload(member, "kp_item", "late.txt", "x")
	assert.Equal(t, http.StatusCreated, status)
}

// TestOneNameAtTheSameMomentRealDB: files of one name that arrive together are
// all kept, each under a name of its own.
func TestOneNameAtTheSameMomentRealDB(t *testing.T) {
	w := newWorld(t)
	const people = 6
	answered := make(chan int, people)
	for i := range people {
		go func() {
			status, _ := w.upload([]string{lead, member, viewer}[i%3], "kp_item", "desk.png", fmt.Sprintf("picture %d", i))
			answered <- status
		}()
	}
	for range people {
		assert.Equal(t, http.StatusCreated, <-answered)
	}
	assert.Equal(t, people, w.count(`SELECT count(DISTINCT filename) FROM resources WHERE path = 'discussions/ops-42' AND filename ~ '^desk(-[2-6])?\.png$'`))
}

// TestAViewerWritesNowhereElseRealDB: a Viewer's file goes where the discussion
// says, and they change and delete their own and nobody else's.
func TestAViewerWritesNowhereElseRealDB(t *testing.T) {
	w := newWorld(t)
	for _, field := range [][]string{{"scope", "project"}, {"scope_id", "p1"}, {"path", "contracts"}, {"if_exists", "skip_unchanged"}} {
		status, out := w.upload(viewer, "kp_item", "a.txt", "x", field...)
		assert.Equal(t, http.StatusBadRequest, status, "%v", out)
	}
	mine, theirs := w.attached(viewer, "kp_item", "mine.txt", "one"), w.attached(member, "kp_item", "theirs.txt", "two")
	w.run(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		VALUES ('old', 'project', 'p1', 'contracts', 'c.txt', 'c.txt', '', 'text/plain', 1, 'k', 'mcp://project/p1/contracts/c.txt', $1, $2)`, "sub-"+viewer, viewer)

	patch := func(id string, body map[string]any) int {
		status, _ := w.ask(viewer, http.MethodPatch, "/api/v1/resources/"+id, body)
		return status
	}
	assert.Equal(t, http.StatusOK, patch(mine, map[string]any{"description": "The order"}))
	assert.Equal(t, http.StatusForbidden, patch(mine, map[string]any{"path": "contracts"}), "it is not moved out")
	assert.Equal(t, http.StatusForbidden, patch(theirs, map[string]any{"description": "x"}))
	assert.Equal(t, http.StatusForbidden, patch("old", map[string]any{"description": "x"}), "an upload of theirs from when they were a Member")
	status, _ := w.ask(viewer, http.MethodDelete, "/api/v1/resources/"+theirs, nil)
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = w.ask(viewer, http.MethodDelete, "/api/v1/resources/"+mine, nil)
	assert.Equal(t, http.StatusNoContent, status)
	_, err := w.svc.Place(context.Background(), &resource.Claims{Email: outside}, "kp_item", "a.txt")
	assert.ErrorIs(t, err, errGone)
}

// TestAPersonOffTheTeamGetsNothingRealDB: by the file's id, its reference, the
// item, the thread, and every route of the discussion.
func TestAPersonOffTheTeamGetsNothingRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.attached(member, "kp_item", "plan.txt", "the plan")
	thread, event := w.comment(member, "kp_item", "see the plan", id)
	eventID := event["id"].(string)
	status, _ := w.ask(member, http.MethodPut, ofPage("following", "kp_item"), map[string]any{"following": true})
	require.Equal(t, http.StatusOK, status)
	people, ofProject, err := w.svc.Followers(context.Background(), "kp_item")
	require.NoError(t, err)
	assert.True(t, ofProject)
	assert.Equal(t, []string{lead, member}, people, "who made it, and who wrote")

	w.team.set(member, "")
	base := "/api/v1/portal/threads/" + thread
	for _, who := range []string{member, outside} {
		for _, path := range []string{ofPage("files", "kp_item"), ofPage("following", "kp_item"), base + "/events", base, base + "/events/" + eventID + "/revisions", "/api/v1/resources/" + id, "/api/v1/resources/" + id + "/content"} {
			status, out := w.ask(who, http.MethodGet, path, nil)
			assert.Equal(t, http.StatusNotFound, status, "%s %s", who, path)
			assert.NotContains(t, fmt.Sprint(out), "plan", path)
		}
		status, _ = w.ask(who, http.MethodPut, base+"/events/"+eventID+"/reaction", map[string]any{"reaction": "heart", "on": true})
		assert.Equal(t, http.StatusNotFound, status)
		status, _ = w.upload(who, "kp_item", "a.txt", "x")
		assert.Equal(t, http.StatusNotFound, status)
		status, out := w.ask(who, http.MethodPost, "/api/v1/portal/threads", map[string]any{"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": "kp_free", "body": "x", "attachments": []string{id}})
		assert.Equal(t, http.StatusBadRequest, status)
		assert.NotContains(t, fmt.Sprint(out), "plan.txt")
	}
	people, _, err = w.svc.Followers(context.Background(), "kp_item")
	require.NoError(t, err)
	assert.Equal(t, []string{lead}, people, "a person who left follows nothing here")
	assert.Equal(t, "plan.txt", file(w.events(lead, thread)[0], 0)["name"], "the file of a person who left stays")
}

// TestARefusedFileIsNotKeptRealDB: what the scanner refuses leaves no object,
// no resource and nothing that waits.
func TestARefusedFileIsNotKeptRealDB(t *testing.T) {
	w := newWorld(t)
	status, out := w.upload(member, "kp_item", "bad.txt", "a virus")
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Contains(t, fmt.Sprint(out), "infected")
	assert.Zero(t, w.files.keys())
	assert.Zero(t, w.count(`SELECT (SELECT count(*) FROM resources) + (SELECT count(*) FROM portal_thread_uploads)`))
}

// TestAttachAReferenceRealDB: a file the project has is attached where it is,
// one from elsewhere is copied, and one the caller cannot open is no file.
func TestAttachAReferenceRealDB(t *testing.T) {
	w := newWorld(t)
	for _, r := range [][]string{{"held", "project", "p1", "contracts", "sub-x"}, {"own", "user", "sub-" + member, "", "sub-" + member}, {"hidden", "user", "sub-x", "", "sub-x"}} {
		require.NoError(t, w.files.PutObject(context.Background(), "b", r[0], []byte("content of "+r[0]), ""))
		w.run(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			VALUES ($1, $2, $3, $4, $1 || '.txt', $1, '', 'text/plain', length('content of ' || $1), $1, 'mcp://' || $2 || '/' || $1, $5, '')`, r[0], r[1], r[2], r[3], r[4])
	}
	_, event := w.comment(member, "kp_item", "two files", "held", "mcp:resource:own")
	assert.Equal(t, "held", file(event, 0)["resource_id"])
	copied := file(event, 1)["resource_id"].(string)
	assert.NotEqual(t, "own", copied)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM resources WHERE id = $1 AND scope = 'project' AND scope_id = 'p1' AND path = 'discussions/ops-42'`, copied))
	assert.Zero(t, w.count(`SELECT count(*) FROM portal_thread_uploads`))

	for page, ref := range map[string]string{"kp_item": "hidden", "kp_free": "held"} {
		status, out := w.ask(member, http.MethodPost, "/api/v1/portal/threads", map[string]any{"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": page, "body": "x", "attachments": []string{ref}})
		assert.Equal(t, http.StatusBadRequest, status, "%v", out)
	}
	status, _ := w.ask(member, http.MethodPost, "/api/v1/portal/threads", map[string]any{"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": "kp_item", "body": "x", "attachments": strings.Split(strings.Repeat("held,", maxFiles)+"held", ",")})
	assert.Equal(t, http.StatusBadRequest, status)

	// The file goes to where the viewer has no access, and then away.
	w.run(`UPDATE resources SET scope = 'user', scope_id = 'sub-x', uri = 'mcp://moved' WHERE id = 'held'`)
	w.run(`UPDATE resources SET deleted_at = NOW() WHERE id = $1`, copied)
	event = w.events(viewer, event["thread_id"].(string))[0]
	assert.Equal(t, "no_access", file(event, 0)["unavailable"])
	assert.Equal(t, "deleted", file(event, 1)["unavailable"])
	assert.NotContains(t, file(event, 0), "size_bytes")
	_, got := w.ask(viewer, http.MethodGet, ofPage("files", "kp_item"), nil)
	assert.Equal(t, []any{}, got["files"])
}

// said is a picture as the comment box writes it.
func said(name, id string) string { return "![" + name + "](mcp:resource:" + id + ")" }

// TestPicturesInTheTextRealDB: a picture that stands in a comment's text is one
// of its files without being listed (#3731), and an edit adds and takes out.
func TestPicturesInTheTextRealDB(t *testing.T) {
	w := newWorld(t)
	desk, door := w.attached(member, "kp_item", "desk.png", "one"), w.attached(member, "kp_item", "door.png", "two")
	plan := w.attached(member, "kp_item", "plan.txt", "three")
	thread, event := w.comment(member, "kp_item", "Before\n\n"+said("desk", desk)+"\n\nAfter", plan)
	require.Len(t, event["files"], 2)
	assert.Equal(t, "plan.txt", file(event, 0)["name"])
	assert.Equal(t, "desk.png", file(event, 1)["name"])
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM portal_thread_uploads`), "only the door still waits to be posted")

	edit := func(who, body, version string, files ...string) (int, map[string]any) {
		raw, err := json.Marshal(map[string]any{"body": body, "attachments": files})
		require.NoError(t, err)
		r := httptest.NewRequest(http.MethodPatch, "/api/v1/portal/threads/"+thread+"/events/"+event["id"].(string), bytes.NewReader(raw))
		if version != "" {
			r = r.WithContext(basedon.With(r.Context(), version))
		}
		return w.send(who, r)
	}
	first := event["version"].(string)
	status, got := edit(member, "Now "+said("door", door), first)
	require.Equal(t, http.StatusOK, status, "%v", got)
	require.Len(t, got["files"], 2, "the desk left the text and the message, the plan stayed")
	assert.Equal(t, "plan.txt", file(got, 0)["name"])
	assert.Equal(t, "door.png", file(got, 1)["name"])
	assert.NotEqual(t, first, got["version"])
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM resources WHERE id = $1`, desk), "a picture taken out stays in Resources")
	assert.Zero(t, w.count(`SELECT count(*) FROM portal_thread_uploads`))

	status, refused := edit(member, "Over it", first)
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, member, refused["changed_by"])
	assert.Equal(t, got["version"], refused["latest_version"])
	assert.Equal(t, "Now "+said("door", door), w.events(member, thread)[0]["body"], "a refused edit changes nothing")

	status, got = edit(member, "Both "+said("door", door), "", desk)
	require.Equal(t, http.StatusOK, status, "%v", got)
	assert.Len(t, got["files"], 3)

	// A picture nobody can open stays as written, and keeps nobody from saving.
	status, got = edit(member, "Lost "+said("x", "no-such-file"), "")
	require.Equal(t, http.StatusOK, status, "%v", got)
	assert.Contains(t, got["body"], "no-such-file")
	assert.Len(t, got["files"], 2)

	// A page of no project shows what its text says and holds no files.
	status, got = w.ask(member, http.MethodPost, "/api/v1/portal/threads", map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": "kp_free", "body": said("door", door), "format": "markdown"})
	assert.Equal(t, http.StatusCreated, status, "%v", got)
}

// TestAPictureFromElsewhereRealDB: a picture of another library is copied into
// the discussion, and the text names the copy. One the writer cannot open is
// not, whoever else could (#3731).
func TestAPictureFromElsewhereRealDB(t *testing.T) {
	w := newWorld(t)
	put := func(id, owner string) {
		w.run(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			VALUES ($1, 'user', $2, '', $1 || '.png', $1, '', 'image/png', 3, $1, 'mcp://user/' || $1, $2, $3)`, id, "sub-"+owner, owner)
		require.NoError(t, w.files.PutObject(t.Context(), "b", id, []byte("png"), ""))
	}
	put("mine", member)
	put("theirs", outside)
	thread, event := w.comment(member, "kp_item", said("a", "mine")+" and "+said("b", "theirs")+" and "+said("a", "mine"))
	require.Len(t, event["files"], 1)
	copied := file(event, 0)["resource_id"].(string)
	assert.NotEqual(t, "mine", copied)
	assert.Equal(t, said("a", copied)+" and "+said("b", "theirs")+" and "+said("a", copied), event["body"])
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM resources WHERE path = 'discussions/ops-42'`), "theirs was not copied")
	assert.Equal(t, copied, file(w.events(viewer, thread)[0], 0)["resource_id"], "everybody in the project opens it")

	over := make([]string, 0, maxFiles)
	for i := range maxFiles {
		over = append(over, w.attached(member, "kp_item", fmt.Sprintf("n%d.txt", i), "x"))
	}
	status, refused := w.ask(member, http.MethodPost, "/api/v1/portal/threads", map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": "kp_item", "body": said("a", "mine"), "attachments": over})
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(refused), "at most 20 files")
	assert.Equal(t, 1+maxFiles, w.count(`SELECT count(*) FROM resources WHERE path = 'discussions/ops-42'`), "a refused message copies nothing")
}

// TestADeletedCommentKeepsItsFilesRealDB: and says how many.
func TestADeletedCommentKeepsItsFilesRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.attached(member, "kp_item", "plan.txt", "x")
	thread, event := w.comment(member, "kp_item", "the plan", id)
	status, _ := w.ask(lead, http.MethodPost, "/api/v1/portal/threads/"+thread+"/events", map[string]any{"body": "thanks"})
	require.Equal(t, http.StatusCreated, status)
	path := "/api/v1/portal/threads/" + thread + "/events/" + event["id"].(string)
	status, _ = w.ask(viewer, http.MethodDelete, path, nil)
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = w.ask(member, http.MethodPatch, path, map[string]any{"body": "the last plan"})
	require.Equal(t, http.StatusOK, status)
	_, said := w.ask(viewer, http.MethodGet, path+"/revisions", nil)
	assert.Equal(t, "the plan", said["revisions"].([]any)[0].(map[string]any)["body"])

	status, _ = w.ask(member, http.MethodDelete, path, nil)
	require.Less(t, status, 300)
	gone := w.events(viewer, thread)[0]
	assert.EqualValues(t, 1, gone["files_kept"])
	assert.NotContains(t, fmt.Sprint(gone), "plan", "neither its words nor its file's name")
	status, _ = w.ask(viewer, http.MethodGet, path+"/revisions", nil)
	assert.Equal(t, http.StatusNotFound, status)
	_, got := w.ask(viewer, http.MethodGet, ofPage("files", "kp_item"), nil)
	assert.Len(t, got["files"], 1)
}

// TestReactionsRealDB: anybody who reads a message reacts to it once with each
// of the six, and takes it back.
func TestReactionsRealDB(t *testing.T) {
	w := newWorld(t)
	for _, page := range []string{"kp_item", "kp_epic", "kp_free"} {
		thread, event := w.comment(member, page, "done")
		path := "/api/v1/portal/threads/" + thread + "/events/" + event["id"].(string) + "/reaction"
		react := func(who, name string, on bool) (int, any) {
			status, out := w.ask(who, http.MethodPut, path, map[string]any{"reaction": name, "on": on})
			return status, out["reactions"]
		}
		for _, who := range []string{viewer, member, member} {
			status, _ := react(who, "thumbs_up", true)
			assert.Equal(t, http.StatusOK, status)
		}
		_, got := react(lead, "heart", true)
		assert.Equal(t, []any{map[string]any{"reaction": "thumbs_up", "by": []any{viewer, member}}, map[string]any{"reaction": "heart", "by": []any{lead}}}, got)
		_, got = react(lead, "heart", false)
		assert.Len(t, got, 1)
		assert.Len(t, w.events(viewer, thread)[0]["reactions"], 1)
		status, _ := react(lead, "poop", true)
		assert.Equal(t, http.StatusBadRequest, status)
	}
	status, _ := w.ask(lead, http.MethodPut, "/api/v1/portal/threads/none/events/none/reaction", map[string]any{"reaction": "heart", "on": true})
	assert.Equal(t, http.StatusNotFound, status)
}

// TestFollowingRealDB: whoever made an item, is assigned to it or wrote in it
// follows it until they stop, and anybody may follow.
func TestFollowingRealDB(t *testing.T) {
	w := newWorld(t)
	following := func(who string) map[string]any {
		status, out := w.ask(who, http.MethodGet, ofPage("following", "kp_item"), nil)
		require.Equal(t, http.StatusOK, status)
		return out
	}
	assert.Equal(t, []any{lead}, following(viewer)["people"])
	assert.Equal(t, false, following(viewer)["following"])
	w.run(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value) VALUES ('v1', 'knowledge_page', 'kp_item', 'atr_work_assignee', 0, 'Member@example.com')`)
	assert.Equal(t, []any{lead, member}, following(member)["people"])
	w.comment(viewer, "kp_item", "I can help")
	assert.Equal(t, true, following(viewer)["following"])
	for _, on := range []bool{false, true} {
		status, out := w.ask(viewer, http.MethodPut, ofPage("following", "kp_item"), map[string]any{"following": on})
		assert.Equal(t, http.StatusOK, status)
		assert.Equal(t, on, slices.Contains(out["people"].([]any), any(viewer)))
	}
	_, ofProject, err := w.svc.Followers(context.Background(), "kp_free")
	require.NoError(t, err)
	assert.False(t, ofProject)
	assert.Empty(t, w.svc.WorkAt(context.Background(), "kp_free"), "a page of no project is no work item")
	assert.Equal(t, "/projects/p1/work/OPS-42", w.svc.WorkAt(context.Background(), "kp_item"))
	status, _ := w.ask(viewer, http.MethodGet, ofPage("following", "kp_free"), nil)
	assert.Equal(t, http.StatusNotFound, status, "a page of no project has no followers")
}

// TestSweepRealDB: a file attached and never posted is deleted after a day, and
// one that was posted, moved, or is newer is kept.
func TestSweepRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	left, posted, moved, fresh := w.attached(viewer, "kp_item", "left.txt", "1"), w.attached(viewer, "kp_item", "posted.txt", "2"), w.attached(member, "kp_item", "moved.txt", "3"), w.attached(viewer, "kp_item", "fresh.txt", "4")
	trashed := w.attached(viewer, "kp_item", "trashed.txt", "5")
	w.comment(viewer, "kp_item", "x", posted)
	w.run(`INSERT INTO portal_thread_uploads (resource_id, page_id, uploaded_by) VALUES ($1, 'kp_item', '')`, posted)
	w.run(`UPDATE resources SET path = 'contracts' WHERE id = $1`, moved)
	status, _ := w.ask(viewer, http.MethodDelete, "/api/v1/resources/"+trashed, nil)
	require.Equal(t, http.StatusNoContent, status)
	w.run(`UPDATE portal_thread_uploads SET uploaded_at = NOW() - INTERVAL '25 hours' WHERE resource_id <> $1`, fresh)

	n, err := w.svc.Sweep(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	rest, err := w.svc.files.Store.GetByIDs(ctx, []string{left, posted, moved, fresh})
	require.NoError(t, err)
	assert.NotContains(t, rest, left)
	assert.Len(t, rest, 3)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM portal_thread_uploads`))
}

// TestStandingRealDB: what a page makes of its caller.
func TestStandingRealDB(t *testing.T) {
	w := newWorld(t)
	of := func(who, page string) threads.Standing {
		s, err := w.svc.Standing(access.ContextWithUser(context.Background(), &access.User{UserID: who, Email: who}), page)
		require.NoError(t, err)
		return s
	}
	assert.Equal(t, threads.Standing{ProjectID: "p1", Leads: true}, of(lead, "kp_item"))
	assert.Equal(t, threads.Standing{ProjectID: "p1"}, of(viewer, "kp_item"))
	assert.Equal(t, threads.Standing{ProjectID: "p1", Closed: true}, of(outside, "kp_item"))
	assert.Equal(t, threads.Standing{}, of(outside, "kp_free"))
	assert.Equal(t, threads.Standing{}, of(outside, "kp_none"))
}

// TestALongDiscussionIsReadFastRealDB: 500 comments, each with a file and a
// reaction, are read with three statements more, not three for each.
func TestALongDiscussionIsReadFastRealDB(t *testing.T) {
	w := newWorld(t)
	thread, _ := w.comment(member, "kp_item", "the first")
	w.run(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, created_at)
		SELECT 'e' || n, $1, 'comment', 'x', $2, 'comment ' || n, NOW() + n * INTERVAL '1 second' FROM generate_series(1, 499) n`, thread, member)
	w.run(`INSERT INTO portal_thread_files (page_id, event_id, resource_id, name) SELECT 'kp_item', 'e' || n, 'r' || n, 'f' FROM generate_series(1, 499) n`)
	w.run(`INSERT INTO portal_thread_reactions (event_id, email, reaction) SELECT 'e' || n, 'a@example.com', 'eyes' FROM generate_series(1, 499) n`)
	began := time.Now()
	events := w.events(viewer, thread)
	assert.Less(t, time.Since(began), time.Second)
	require.Len(t, events, 500)
	assert.Equal(t, "comment 499", events[499]["body"])
	assert.Equal(t, "deleted", file(events[499], 0)["unavailable"])
}
