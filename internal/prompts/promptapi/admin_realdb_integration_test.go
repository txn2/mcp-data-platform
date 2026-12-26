//go:build integration

package promptapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/prompts/promptedit"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// What an administrator writes is for others at once, and belongs to whom they
// say.
func TestAnAdministratorWritesForOthers_RealDB(t *testing.T) {
	s := newServer(t)
	made := s.ok(alex, "POST", admin+"/create", `{"name":"opening","display_name":"Opening","content":"Read","owner":"sam@example.com","scope":"persona","personas":["store"]}`)
	assert.Equal(t, "persona", made["scope"])
	assert.Equal(t, sam, made["owner"])
	id := made["id"].(string)
	assert.Equal(t, "Read", s.ok(jordan, "GET", portal+"/"+id+"/detail", "")["content"])

	free := func(who, path string) any { return s.ok(who, "GET", path, "")["available"] }
	assert.Equal(t, false, free(alex, admin+"/name-available?name=opening"), "the library has it")
	mine := s.write(sam, "weekly")
	assert.Equal(t, false, free(alex, admin+"/name-available?name=weekly&scope=personal&owner=sam@example.com"))
	assert.Equal(t, true, free(alex, admin+"/name-available?name=weekly&scope=personal"), "sam's is not alex's")
	assert.Equal(t, true, free(alex, portal+"/name-available?name=weekly&id="+mine), "asked on the page of the prompt that has it")
	other := s.write(jordan, "stock")
	assert.Equal(t, true, free(alex, portal+"/name-available?name=weekly&id="+other), "a name is judged for the owner of the prompt")
	assert.Equal(t, false, free(jordan, portal+"/name-available?name=Not+a+name"))

	for _, c := range [][3]string{
		{"POST", "/create", `{"name":"opening","display_name":"x","content":"y","scope":"global"}`},
		{"POST", "/create", `{`},
		{"PATCH", "/" + id, `{`},
		{"POST", "/" + id + "/decide", `{`},
		{"POST", "/bulk", `{`},
		{"GET", "/list?sort=color", ""},
		{"GET", "/list?show=mine", ""},
	} {
		code, out := s.call(alex, c[0], admin+c[1], c[2])
		assert.GreaterOrEqual(t, code, 400, c)
		assert.Less(t, code, 500, "%v: %v", c, out)
	}
	code, _ := s.call(alex, "GET", admin+"/00000000-0000-0000-0000-000000000099/detail", "")
	assert.Equal(t, http.StatusNotFound, code)
	assert.Equal(t, http.StatusUnauthorized, first(s.call("", "GET", admin+"/list", "")))
}

func first(code int, _ obj) int { return code }

func TestWhatAMemberCannotSend_RealDB(t *testing.T) {
	s := newServer(t)
	id := s.write(sam, "weekly")
	for _, c := range [][3]string{
		{"POST", "/create", `{`}, {"PATCH", "/" + id, `{`}, {"POST", "/" + id + "/offer", `{`}, {"POST", "/bulk", `{`}, {"GET", "/list?show=requests", ""}, {"GET", "/list?sort=asked-by", ""},
	} {
		assert.Equal(t, http.StatusBadRequest, first(s.call(sam, c[0], portal+c[1], c[2])), c)
	}
	for _, version := range []string{"0", "9", "one"} {
		assert.Equal(t, http.StatusNotFound, first(s.call(sam, "GET", portal+"/"+id+"/history/"+version, "")), version)
	}
	exec(t, s.db, `INSERT INTO portal_shares (id, prompt_id, token, created_by, shared_with_email, permission) VALUES ('s1', $1, 't1', 'sam@example.com', 'jordan@example.com', 'viewer')`, id)
	code, out := s.call(jordan, "GET", portal+"/"+id+"/history", "")
	assert.Equal(t, http.StatusForbidden, code, "who was given a prompt reads what is in use, not its versions")
	assert.Contains(t, out["detail"], "Only the owner")
}

// A request to give a prompt to others says which of its files they could not
// open.
func TestARequestNamesTheFilesOthersCannotOpen_RealDB(t *testing.T) {
	s := newServer(t)
	id := s.write(sam, "weekly")
	exec(t, s.db, `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		VALUES ('r1', 'user', 'sub-sam@example.com', 'notes', 'notes.md', 'My notes', '', 'text/markdown', 1, 'k', 'mcp://user/sub-sam@example.com/notes/notes.md', 'sub-sam@example.com', 'sam@example.com')`)
	exec(t, s.db, `INSERT INTO prompt_resource_attachments (prompt_id, resource_id) VALUES ($1, 'r1')`, id)
	assert.NotContains(t, s.ok(sam, "GET", portal+"/"+id+"/detail", ""), "blocked_files", "nothing is asked yet")
	exec(t, s.db, `UPDATE prompts SET review_requested = TRUE, requested_scope = 'persona', requested_personas = '{store}' WHERE id = $1`, id)
	assert.Equal(t, []any{"My notes"}, s.ok(alex, "GET", admin+"/"+id+"/detail", "")["blocked_files"])
	exec(t, s.db, `UPDATE prompts SET requested_scope = 'global', requested_personas = '{}' WHERE id = $1`, id)
	assert.Equal(t, []any{"My notes"}, s.ok(alex, "GET", admin+"/"+id+"/detail", "")["blocked_files"])
}

func TestHowManyPromptsOfACollectionOneSees_RealDB(t *testing.T) {
	s := newServer(t)
	const col = "10000000-0000-0000-0000-000000000001"
	exec(t, s.db, `INSERT INTO prompt_collections (id, name, description, created_by) VALUES ($1, 'Weekly', '', 'sam@example.com')`, col)
	s.write(sam, "weekly")
	s.write(jordan, "stock")
	exec(t, s.db, `UPDATE prompts SET collection_id = $1 WHERE scope = 'personal'`, col)
	who := sam
	a := &API{Lists: &promptlist.Store{DB: s.db}, Caller: func(*http.Request) (promptedit.Actor, bool) { return promptedit.Actor{Email: who}, who != "" }}
	r := httptest.NewRequest("GET", "/", http.NoBody)
	got, err := a.VisibleCounts(r)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{col: 1, "": 1}, got, "another person's prompt is not counted")
	who = ""
	got, err = a.VisibleCounts(r)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestAFailureDoesNotRepeatTheDatabase_RealDB(t *testing.T) {
	db := testdb.New(t)
	require.NoError(t, db.Close())
	a := &API{Lists: &promptlist.Store{DB: db}}
	who := func(*http.Request) (promptedit.Actor, bool) { return promptedit.Actor{Email: alex, Admin: true}, true }
	a.Caller, a.Admin = who, who
	mux, open := http.NewServeMux(), func(h http.Handler) http.Handler { return h }
	a.Mount(mux, open, open)
	for path, says := range map[string]string{
		portal + "/list": "The prompts could not be loaded.", admin + "/list": "Could not load the prompts.", portal + "/x/detail": "The prompt could not be loaded.",
		portal + "/x/history": "The versions could not be loaded.", portal + "/name-available?name=a&id=x": "The name could not be checked.",
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, http.NoBody))
		assert.Equal(t, http.StatusInternalServerError, w.Code, path)
		assert.Contains(t, w.Body.String(), says, path)
		assert.NotContains(t, w.Body.String(), "sql:", path)
	}
}
