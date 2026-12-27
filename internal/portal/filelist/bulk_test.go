package filelist

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/portal/itembulk"
)

// single is the routes of one file, which let nobody change readonly.
type single struct {
	mu     sync.Mutex
	served []string
}

func (s *single) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.served = append(s.served, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
	s.mu.Unlock()
	switch {
	case strings.Contains(r.URL.Path, "readonly"):
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"insufficient permissions"}`)
	case strings.HasSuffix(r.URL.Path, "/shares"):
		_, _ = io.WriteString(w, `{"id":"s1","outcome":"created"}`)
	default:
		_, _ = io.WriteString(w, `{}`)
	}
}

func (s *single) asked() []string { return slices.Sorted(slices.Values(s.served)) }

// stepOf is the step a change of several files stored.
type stepOf struct{ items []bulkroute.Back }

func (k *stepOf) Match(v driver.Value) bool {
	raw, ok := v.([]byte)
	return ok && json.Unmarshal(raw, &k.items) == nil
}

func (s *site) keeps(kind string) *stepOf {
	k := &stepOf{}
	s.mock.ExpectQuery("jsonb_build_array").WillReturnRows(sqlmock.NewRows([]string{"id", "now"}))
	s.mock.ExpectExec("INSERT INTO undo_steps").WithArgs(sqlmock.AnyArg(), kind, sqlmock.AnyArg(), "ann@example.com", k, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	return k
}

// were are the files the caller can open among those named.
func (s *site) were() {
	s.mock.ExpectQuery("SELECT resources.id, resources.scope").WillReturnRows(sqlmock.NewRows([]string{"id", "scope", "scope_id", "path", "tags"}).
		AddRow("a", "user", "u-ann", "old", "{Weekly,q3}").AddRow("readonly", "global", "", "reports", "{}"))
}

func (s *site) bulk(t *testing.T, body string) itembulk.Done {
	t.Helper()
	return into[itembulk.Done](t, s.ask(t, http.MethodPost, "/bulk", body, signed))
}

func TestMoveFiles(t *testing.T) {
	s := newSite(t, ann())
	s.were()
	k := s.keeps("bulk.resource")
	got := s.bulk(t, `{"action":"move","ids":["a","hidden","readonly","a"],"args":{"library":"mine","path":"/reports/weekly/"}}`)
	assert.Equal(t, 3, got.Requested)
	assert.Equal(t, []string{"a"}, got.Applied)
	assert.Equal(t, []bulkroute.Skipped{{ID: "hidden", Reason: bulkroute.ReasonHidden}, {ID: "readonly", Reason: "You do not have permission to edit this file"}}, got.Skipped)
	require.Len(t, s.routes.asked(), 2, "a file they cannot open is not asked for")
	assert.Equal(t, `PATCH /api/v1/resources/a {"path":"reports/weekly","scope":"user","scope_id":"u-ann"}`, s.routes.asked()[0])
	require.NotNil(t, got.Undo)
	assert.Equal(t, []bulkroute.Back{{ID: "a", Calls: []bulkroute.Call{{
		Method: http.MethodPatch, Path: "/api/v1/resources/a", Body: map[string]any{"scope": "user", "scope_id": "u-ann", "path": "old"},
	}}}}, k.items)
}

func TestMoveToEachLibrary(t *testing.T) {
	for library, want := range map[string]string{
		"global": `"scope":"global","scope_id":""`, "persona:analyst": `"scope":"persona","scope_id":"analyst"`,
		"user:gus@client.example": `"scope":"user","scope_id":"u-gus"`, "user:new@client.example": `"scope":"user","scope_id":"new@client.example"`,
	} {
		s := newSite(t, boss())
		s.were()
		id := strings.TrimPrefix(library, "user:")
		ids := sqlmock.NewRows([]string{"id"}).AddRow(id)
		if id == "gus@client.example" {
			ids.AddRow("u-gus")
		}
		s.mock.ExpectQuery("identity_subjects").WillReturnRows(ids)
		s.bulk(t, `{"action":"move","ids":["a"],"args":{"library":"`+library+`","path":"in"}}`)
		require.Len(t, s.routes.asked(), 1, library)
		assert.Contains(t, s.routes.asked()[0], want)
	}
}

func TestTagsOfFiles(t *testing.T) {
	for _, tc := range []struct{ body, sent string }{
		{`{"action":"add_tags","ids":["a"],"args":{"tags":["weekly"," board ","board"]}}`, `{"tags":["Weekly","q3","board"]}`},
		{`{"action":"remove_tags","ids":["a"],"args":{"tags":["WEEKLY","none"]}}`, `{"tags":["q3"]}`},
	} {
		s := newSite(t, ann())
		s.were()
		k := s.keeps("bulk.resource")
		assert.Equal(t, []string{"a"}, s.bulk(t, tc.body).Applied)
		assert.Equal(t, []string{"PATCH /api/v1/resources/a " + tc.sent}, s.routes.asked())
		require.Len(t, k.items, 1)
		assert.Equal(t, map[string]any{"tags": []any{"Weekly", "q3"}}, k.items[0].Calls[0].Body)
	}
}

func TestShareLinkAndTrashFiles(t *testing.T) {
	s := newSite(t, ann())
	k := s.keeps("bulk.added.resource")
	s.bulk(t, `{"action":"share","ids":["a"],"args":{"shares":[{"shared_with_persona":"finance","permission":"editor"}]}}`)
	assert.Equal(t, []string{`POST /api/v1/resources/a/shares {"notify":false,"permission":"editor","shared_with_email":"","shared_with_persona":"finance"}`}, s.routes.asked())
	assert.Equal(t, "/api/v1/resources/a/shares/s1", k.items[0].Calls[0].Path)

	s = newSite(t, ann())
	k = s.keeps("bulk.added.resource")
	s.mock.ExpectQuery("project_links").WillReturnRows(sqlmock.NewRows([]string{"i", "p"}).AddRow("a", "p1"))
	s.bulk(t, `{"action":"add_to_project","ids":["a"],"args":{"project_ids":["p1","p2"]}}`)
	assert.Len(t, s.routes.asked(), 2)
	require.Len(t, k.items[0].Calls, 1, "it stays in the project it was in")
	assert.Contains(t, k.items[0].Calls[0].Path, "/p2/links")

	s = newSite(t, ann())
	got := s.bulk(t, `{"action":"trash","ids":["a"]}`)
	assert.Equal(t, []string{"DELETE /api/v1/resources/a"}, s.routes.asked())
	assert.Nil(t, got.Undo, "Trash gives it back")
}

func TestBulkRefusals(t *testing.T) {
	bad, gone, fault := http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError
	for _, tc := range []struct {
		body string
		code int
		says string
	}{
		{`[`, bad, "invalid request body"},
		{`{"action":"trash","ids":[""]}`, bad, "ids names from 1 to 500 files"},
		{`{"action":"burn","ids":["a"]}`, bad, "use share, add_to_project, trash, move, add_tags or remove_tags"},
		{`{"action":"share","ids":["a"],"args":{"shares":[{"shared_with_user_id":"u"}]}}`, bad, "a file is shared with an address or a persona"},
		{`{"action":"share","ids":["a"]}`, bad, "share needs exactly one of"},
		{`{"action":"add_to_project","ids":["a"]}`, bad, "add_to_project needs project_ids"},
		{`{"action":"add_tags","ids":["a"],"args":{"tags":[" "]}}`, bad, "add_tags needs tags"},
		{`{"action":"move","ids":["a"],"args":{"library":"mine","path":"a//b"}}`, bad, "move needs the path of a folder, or none for the top level"},
		{`{"action":"move","ids":["a"],"args":{"library":"persona:finance","path":"x"}}`, gone, "this library is not there, or you cannot open it"},
		{`{"action":"move","ids":["a"],"args":{"library":"shared","path":"x"}}`, gone, "this library is not there, or you cannot open it"},
		{`{"action":"move","ids":["a"],"args":{"library":"user:bob@example.com","path":"x"}}`, fault, "could not be read"},
		{`{"action":"move","ids":["a"],"args":{"library":"mine","path":"x"}}`, fault, "could not be read"},
		{`{"action":"add_to_project","ids":["a"],"args":{"project_ids":["p"]}}`, fault, "could not be read"},
	} {
		s := newSite(t, ann())
		for _, q := range []string{"identity_subjects", "SELECT resources.id, resources.scope", "project_links"} {
			s.mock.ExpectQuery(q).WillReturnError(errors.New("secret"))
		}
		refused(t, s.ask(t, http.MethodPost, "/bulk", tc.body, signed), tc.code, tc.says)
		assert.Empty(t, s.routes.asked(), tc.body)
	}
}
