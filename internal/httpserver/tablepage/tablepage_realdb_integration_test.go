//go:build integration

package tablepage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/platform/tablefiles"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regstore"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// tables records what the pages ask of the registrar, and refuses with err.
type tables struct {
	store   tableregister.Store
	remade  []tableregister.Change
	chosen  []tableregister.FollowChoice
	removed []string
	err     error
}

func (*tables) Check(_ context.Context, _ tableregister.Caller, connection, name string) (tableregister.Target, error) {
	if connection != "main" {
		return tableregister.Target{}, tableregister.ErrConnectionDenied
	}
	return tableregister.Target{Connection: connection, Catalog: "scratch", Schema: "uploads", Table: name}, nil
}

func (f *tables) Remake(_ context.Context, _ tableregister.Caller, _ string, _ tableregister.Source, ch tableregister.Change) (*tableregister.Result, error) {
	f.remade = append(f.remade, ch)
	return nil, f.err
}

func (f *tables) SetFollow(ctx context.Context, by tableregister.Caller, id string, c tableregister.FollowChoice) error {
	f.chosen = append(f.chosen, c)
	reg, err := f.store.Get(ctx, id)
	if err != nil {
		return err
	}
	c.By, c.Revision = by.Email, reg.Revision
	return f.store.SetFollow(ctx, id, c)
}

func (f *tables) Remove(_ context.Context, _ tableregister.Caller, id, _ string) (bool, error) {
	f.removed = append(f.removed, id)
	return false, f.err
}

// object is one stored file.
type object string

func (o object) GetObject(context.Context, string, string) ([]byte, string, error) {
	return []byte(o), "text/csv", nil
}

func (o object) GetObjectRange(_ context.Context, _, _ string, offset, length int64) ([]byte, int64, error) {
	size := int64(len(o))
	return []byte(o[min(offset, size):min(offset+length, size)]), size, nil
}

func (object) ListDirectory(context.Context, string, string) ([]tableregister.ObjectEntry, bool, error) {
	return nil, false, nil
}

// pages are the routes over a database, with the one file there is.
type pages struct {
	h    http.Handler
	fake *tables
	db   *sql.DB
	file *tableregister.Source
}

func fixture(t *testing.T) (http.Handler, *tables) {
	t.Helper()
	p := opened(t)
	return p.h, p.fake
}

func opened(t *testing.T) pages {
	t.Helper()
	db, ctx := testdb.New(t), context.Background()
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, current_version)
		 VALUES ('ast', 'a', 'alice@example.com', 'Stores', '', 'text/csv', 'assets', 'a/ast/v2/stores.csv', 2)`,
		`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes) VALUES
		 ('v1', 'ast', 1, 'a/ast/stores.csv', 'assets', 'x', 1), ('v2', 'ast', 2, 'a/ast/v2/stores.csv', 'assets', 'x', 1)`,
		`INSERT INTO scripts (name, display_name, source_code, owner_email) VALUES ('weekly', 'Weekly stores', 'SELECT * FROM t_new', 'alice@example.com')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	store := regstore.NewPostgresStore(db)
	add := func(id, conn, kind, location string, follow bool) {
		require.NoError(t, store.Insert(ctx, tableregister.Registration{
			ID: id, SourceKind: kind, SourceID: "ast", Connection: conn, Catalog: "scratch", Schema: "uploads", Table: "t_" + id,
			Location: location, RegisteredBy: "alice@example.com", Follow: follow, Columns: []tablecsv.Column{{Name: "store", Type: "VARCHAR"}},
		}))
	}
	add("new", "main", tableregister.KindAsset, "s3://assets/a/ast/v2/", true)
	add("old", "main", tableregister.KindAsset, "s3://assets/a/ast/", false)
	add("hook", "main", tableregister.KindWebhook, "s3://assets/h/", false)
	add("away", "finance", tableregister.KindAsset, "s3://assets/a/ast/v2/", true)

	server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "trino_query"}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, any, error) {
		if strings.Contains(in["sql"].(string), "count(*)") {
			return nil, map[string]any{"columns": []Column{{Name: "n", Type: "bigint"}}, "rows": []map[string]any{{"n": 184}}}, nil
		}
		if in["sql"] != `SELECT * FROM "scratch"."uploads"."t_new" LIMIT 5` {
			return &mcp.CallToolResult{IsError: true}, map[string]any{"error": map[string]any{"message": "dial tcp 10.0.0.9:8080"}}, nil
		}
		return nil, map[string]any{
			"columns": []Column{{Name: "store", Type: "varchar"}, {Name: "district", Type: "varchar"}},
			"rows":    []map[string]any{{"store": "Harbor Street", "district": nil}},
		}, nil
	})
	fake := &tables{store: store}
	file := &tableregister.Source{Kind: tableregister.KindAsset, ID: "ast", Bucket: "assets", HeadKey: "a/ast/v2/stores.csv", ContentType: "text/csv"}
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who := r.Header.Get("X-Who")
			ctx := portalperm.WithAccess(r.Context(), persona.PortalAccess{Automations: new(who == alice), Prompts: new(true)})
			h.ServeHTTP(w, r.WithContext(portal.ContextWithUser(ctx, &portal.User{Email: who, UserID: who})))
		})
	}, Config{
		Store: tablelist.Store{DB: db, Registrations: store}, Picker: tablefiles.Picker{DB: db}, Tables: fake,
		Caller: func(u *portal.User) tableregister.Caller {
			return tableregister.Caller{UserID: u.UserID, Email: u.Email}
		},
		Visible: func(context.Context, tableregister.Caller) ([]string, bool) { return []string{"main"}, false },
		Files: map[string]tableregister.Subject{tableregister.KindAsset: func(_ context.Context, id string, c tableregister.Caller) (tableregister.Source, bool) {
			return *file, id == file.ID && c.Email == "alice@example.com"
		}},
		Objects: map[string]tableregister.ObjectReader{tableregister.KindAsset: object("store,district\nHarbor Street," + strings.Repeat("x", 400) + "\n")},
		Connections: func(*http.Request, tableregister.Caller) []Connection {
			return []Connection{{Name: "a_crm", Reason: "Scratch tables are not supported"}, {Name: "main", Catalog: "scratch", Schema: "uploads"}}
		},
		Query: Query{Server: server, Callers: toolrun.Callers{}},
	})
	return pages{basedon.Guard("/api/v1/", mux), fake, db, file}
}

func call(t *testing.T, h http.Handler, who, method, path, body, base string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, "/api/v1/tables/"+path, strings.NewReader(body))
	r.Header.Set("X-Who", who)
	if base != "" {
		r.Header.Set("If-Match", `"`+base+`"`)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

const alice, bob = "alice@example.com", "bob@example.com"

func TestPages_OpenOnlyTablesOfOnesConnections_RealDB(t *testing.T) {
	h, _ := fixture(t)
	code, got := call(t, h, bob, "GET", "list", "", "")
	require.Equal(t, 200, code)
	assert.EqualValues(t, 3, got["total"])
	for _, path := range []string{"away/detail", "away/rows", "nothing/detail"} {
		code, got = call(t, h, bob, "GET", path, "", "")
		assert.Equal(t, 404, code, path)
		assert.Equal(t, notFound, got["detail"])
	}
	for method, path := range map[string]string{"POST": "away/update", "PATCH": "away", "DELETE": "away"} {
		code, _ = call(t, h, alice, method, path, `{}`, "")
		assert.Equal(t, 404, code, method)
	}
	_, got = call(t, h, alice, "GET", "new/detail", "", "")
	assert.EqualValues(t, 0, got["used_by"].(map[string]any)["hidden_automations"])
	assert.Contains(t, fmt.Sprint(got["used_by"]), "Weekly stores")
	_, got = call(t, h, bob, "GET", "new/detail", "", "")
	assert.EqualValues(t, 1, got["used_by"].(map[string]any)["hidden_automations"], "his persona has no automations in the portal")
	assert.NotContains(t, fmt.Sprint(got["used_by"]), "Weekly stores")
	code, _ = call(t, h, bob, "GET", "list?sort=nothing", "", "")
	assert.Equal(t, 400, code)
}

func TestRows_AreReadByTheQueryTool_RealDB(t *testing.T) {
	h, _ := fixture(t)
	code, got := call(t, h, bob, "GET", "new/rows", "", "")
	require.Equal(t, 200, code, got)
	assert.EqualValues(t, 184, got["total"])
	assert.Equal(t, []any{[]any{"Harbor Street", nil}}, got["rows"])
	code, got = call(t, h, bob, "GET", "old/rows", "", "")
	assert.Equal(t, 503, code)
	assert.Equal(t, "The rows could not be loaded.", got["detail"], "no address of the network")
}

func TestChange_IsForTheMakerAndChecksTheVersion_RealDB(t *testing.T) {
	h, fake := fixture(t)
	for method, path := range map[string]string{"POST": "old/update", "PATCH": "old", "DELETE": "old"} {
		code, _ := call(t, h, bob, method, path, `{"follows":true}`, "")
		assert.Equal(t, 403, code, method)
		code, _ = call(t, h, alice, method, strings.Replace(path, "old", "hook", 1), `{}`, "")
		assert.Equal(t, 409, code, "the table of a webhook")
	}
	assert.Empty(t, fake.remade)
	assert.Empty(t, fake.removed)

	code, got := call(t, h, alice, "PATCH", "new", `{"follows":false}`, "1")
	require.Equal(t, 200, code, got)
	assert.Equal(t, "pinned", got["state"])
	assert.Equal(t, "2", got["base_version"])
	assert.Equal(t, alice, got["changed_by"])
	assert.Empty(t, fake.remade, "it is not made again to keep what it shows")
	code, got = call(t, h, alice, "PATCH", "new", `{"follows":true}`, "1")
	require.Equal(t, 409, code)
	assert.Equal(t, alice, got["changed_by"])

	code, _ = call(t, h, alice, "PATCH", "old", `{"follows":true}`, "")
	require.Equal(t, 200, code)
	require.Len(t, fake.remade, 1, "it moves to the newest version at once")
	assert.True(t, *fake.remade[0].Follow, "the new table is written with it")
	code, _ = call(t, h, alice, "PATCH", "new", `{"header_line":false,"columns":[{"name":"a","type":"DATE"}]}`, "")
	require.Equal(t, 200, code)
	assert.Equal(t, []tableregister.Column{{Name: "a", Type: "DATE"}}, fake.remade[1].Columns)
	assert.Nil(t, fake.remade[1].Follow, "what was not sent stays")
	code, _ = call(t, h, alice, "POST", "old/update", `{"correct_file":true}`, "")
	require.Equal(t, 200, code)
	assert.True(t, *fake.remade[2].Repair)
	code, _ = call(t, h, alice, "PATCH", "new", `{"columns":[],"follows":true,"corrects_file":true}`, "")
	require.Equal(t, 200, code)
	require.Len(t, fake.remade, 4)
	assert.True(t, *fake.remade[3].Follow && *fake.remade[3].Repair)
	assert.Len(t, fake.chosen, 1, "one request is one write: only the first one changed nothing else")
	fake.err = &basedon.StaleError{By: bob}
	code, got = call(t, h, alice, "PATCH", "new", `{"columns":[]}`, "")
	assert.Equal(t, 409, code)
	assert.Equal(t, bob, got["changed_by"], "somebody changed it while it was made")

	fake.err = errors.Join(tableregister.ErrRefused, tableregister.ErrNeedsRepair)
	code, got = call(t, h, alice, "POST", "old/update", "", "")
	assert.Equal(t, 409, code)
	assert.Contains(t, got["type"], "csv-needs-repair")
	fake.err = errors.New("dial tcp 10.0.0.9")
	code, got = call(t, h, alice, "DELETE", "old", "", "")
	assert.Equal(t, 500, code)
	assert.NotContains(t, got["detail"], "10.0")
	fake.err = nil
	code, got = call(t, h, alice, "DELETE", "old", "", "")
	assert.Equal(t, 200, code)
	assert.Equal(t, map[string]any{"id": "old", "left": false}, got)
}

func TestMake_FindsAndShowsAFile_RealDB(t *testing.T) {
	h, _ := fixture(t)
	code, got := call(t, h, alice, "GET", "files?q=stores", "", "")
	require.Equal(t, 200, code)
	assert.Len(t, got["items"], 1)
	_, got = call(t, h, bob, "GET", "files?q=stores", "", "")
	assert.Empty(t, got["items"], "a colleague's file")
	code, got = call(t, h, alice, "GET", "files/asset/ast/preview", "", "")
	require.Equal(t, 200, code, got)
	records := got["records"].([]any)
	assert.Equal(t, []any{"store", "district"}, records[0])
	assert.Len(t, []rune(records[1].([]any)[1].(string)), previewCell+1)
	for _, path := range []string{"files/asset/ast/preview", "files/webhook/x/preview"} {
		code, _ = call(t, h, bob, "GET", path, "", "")
		assert.Equal(t, 404, code, path)
	}
	_, got = call(t, h, bob, "GET", "connections", "", "")
	assert.Equal(t, "main", got["connections"].([]any)[0].(map[string]any)["name"], "one that can hold tables is first")

	_, got = call(t, h, alice, "GET", "name-available?connection=main&name=t_new", "", "")
	assert.Equal(t, map[string]any{"available": true, "full_name": "scratch.uploads.t_new", "replaces": "new"}, got)
	_, got = call(t, h, alice, "GET", "name-available?connection=finance&name=x", "", "")
	assert.Equal(t, false, got["available"])
	_, got = call(t, h, alice, "GET", "name-available?connection=main&name="+strings.Repeat("a", 97), "", "")
	assert.Equal(t, false, got["available"])
}

func TestPages_RefuseWhatCannotBeDone_RealDB(t *testing.T) {
	h, fake := fixture(t)
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Config{})
	for _, path := range []string{"list", "connections", "name-available", "files", "files/asset/ast/preview", "new/detail", "new/rows"} {
		nobody := httptest.NewRecorder()
		mux.ServeHTTP(nobody, httptest.NewRequest("GET", "/api/v1/tables/"+path, nil))
		assert.Equal(t, 401, nobody.Code, path)
	}
	for _, c := range []struct {
		method, path, body string
		status             int
		says               string
	}{
		{"GET", "name-available?connection=main&name=+", "", 400, "Select a connection and enter a name."},
		{"GET", "files?q=" + strings.Repeat("a", longestSearch+1), "", 400, "The search can have up to 500 characters."},
		{"POST", "new/update", "{", 400, "The request is not valid JSON."},
		{"PATCH", "new", `{"follows":"yes"}`, 400, "The request is not valid JSON."},
	} {
		code, got := call(t, h, alice, c.method, c.path, c.body, "")
		assert.Equal(t, c.status, code, c.path)
		assert.Equal(t, c.says, got["detail"], c.path)
	}

	fake.err = &fileread.RefusalError{Line: 7, Column: "opened"}
	code, got := call(t, h, alice, "PATCH", "new", `{"columns":[{"name":"opened","type":"DATE"}]}`, "")
	assert.Equal(t, 409, code)
	assert.Equal(t, []any{7.0, "opened"}, []any{got["line"], got["column"]}, "the place in the file that does not fit")
}

// Its file decides what can be done with a table: nothing for one that was
// deleted, and no names and types for one that carries its own.
func TestChange_DependsOnTheFile_RealDB(t *testing.T) {
	w := opened(t)
	code, got := call(t, w.h, alice, "PATCH", "new", `{"follows":false,"corrects_file":true}`, "")
	require.Equal(t, 200, code, got)
	require.Len(t, w.fake.chosen, 1)
	assert.Equal(t, []bool{false, true}, []bool{w.fake.chosen[0].Follow, w.fake.chosen[0].Repair})

	w.file.ContentType, w.file.HeadKey = "application/x-ndjson", "a/ast/v2/stores.jsonl"
	code, got = call(t, w.h, alice, "PATCH", "new", `{"columns":[]}`, "")
	assert.Equal(t, 409, code)
	assert.Contains(t, got["detail"], "for CSV files only")
	_, got = call(t, w.h, alice, "GET", "files/asset/ast/preview", "", "")
	assert.Equal(t, map[string]any{"format": "jsonl", "records": []any{}}, got)
	w.file.ContentType, w.file.HeadKey = "image/png", "a/ast/v2/stores.png"
	code, got = call(t, w.h, alice, "GET", "files/asset/ast/preview", "", "")
	assert.Equal(t, 409, code)
	assert.Contains(t, got["detail"], "CSV, JSON lines and Parquet files only")

	w.file.ID = ""
	code, got = call(t, w.h, alice, "POST", "new/update", "", "")
	assert.Equal(t, 403, code)
	assert.Equal(t, "You do not have edit access to the file of this table.", got["detail"])
	_, err := w.db.ExecContext(context.Background(), `UPDATE portal_assets SET deleted_at = NOW()`)
	require.NoError(t, err)
	code, got = call(t, w.h, alice, "POST", "new/update", "", "")
	assert.Equal(t, 409, code)
	assert.Equal(t, "The file of this table was deleted.", got["detail"])
	assert.Empty(t, w.fake.remade)
}
