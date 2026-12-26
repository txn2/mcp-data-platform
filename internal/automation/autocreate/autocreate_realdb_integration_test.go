//go:build integration

package autocreate

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

func TestCreate_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := scriptstore.New(db)
	who := &Caller{Caller: scriptsave.Caller{Email: "jane@example.com", Roles: []string{"analyst"}}}
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{
		Names: Names{DB: db}, Scripts: store, Gate: &scriptsave.Gate{}, Caller: func(*http.Request) *Caller { return who },
	})
	ask := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/portal/scripts"+path, strings.NewReader(body)))
		return rec
	}

	made := ask(http.MethodPost, "", `{"display_name":"Weekly sales","description":"Adds up."}`)
	require.Equal(t, http.StatusCreated, made.Code, made.Body.String())
	assert.Contains(t, made.Body.String(), `"name":"weekly-sales"`)
	first, err := store.GetByName(t.Context(), "jane@example.com", "weekly-sales")
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, Empty, first.Source, "the empty script passes the save gate as it is")
	assert.True(t, first.Enabled)

	assert.JSONEq(t, `{"available":false,"reason":"An automation with this name exists. Choose another name."}`,
		ask(http.MethodGet, "/name-available?name=WEEKLY+sales", "").Body.String())
	assert.JSONEq(t, `{"available":true,"name":"weekly-sales-2"}`, ask(http.MethodGet, "/name-available?name=Weekly,+sales!", "").Body.String())

	_, err = db.Exec(`UPDATE scripts SET category = 'reports', tags = '{sales}', params = '[{"name":"region","type":"string"}]' WHERE id = $1`, first.ID)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO script_schedules (script_id, cron_spec) VALUES ($1, '@daily')`, first.ID)
	require.NoError(t, err)
	who = &Caller{Caller: scriptsave.Caller{Email: "sam@example.com"}}
	copied := ask(http.MethodPost, "", `{"display_name":"Mine","start_with":"copy","copy_of":"`+first.ID+`"}`)
	require.Equal(t, http.StatusCreated, copied.Code, copied.Body.String())
	mine, err := store.GetByName(t.Context(), "sam@example.com", "mine")
	require.NoError(t, err)
	assert.Equal(t, "reports", mine.Category)
	assert.Equal(t, []string{"sales"}, mine.Tags)
	require.Len(t, mine.Params, 1)
	var starts int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM script_handlers WHERE script_id = $1`, mine.ID).Scan(&starts))
	assert.Zero(t, starts, "nothing starts a copy")

	for body, want := range map[string]int{
		`{"display_name":" "}`: http.StatusBadRequest, `{"display_name":"!!"}`: http.StatusBadRequest,
		`{"display_name":"weekly sales"}`:                                                           http.StatusBadRequest,
		`{"display_name":"` + strings.Repeat("a", 201) + `"}`:                                       http.StatusBadRequest,
		`{"display_name":"b","description":"` + strings.Repeat("a", 2001) + `"}`:                    http.StatusBadRequest,
		`{"display_name":"c","start_with":"magic"}`:                                                 http.StatusBadRequest,
		`{"display_name":"d","start_with":"copy","copy_of":"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"}`: http.StatusNotFound,
		`{"display_name":"e","start_with":"copy","copy_of":"no id"}`:                                http.StatusNotFound,
	} {
		assert.Equal(t, want, ask(http.MethodPost, "", body).Code, body)
	}
	_, err = db.Exec(`UPDATE scripts SET library = TRUE WHERE id = $1`, first.ID)
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, ask(http.MethodPost, "", `{"display_name":"f","start_with":"copy","copy_of":"`+first.ID+`"}`).Code)

	who = nil
	assert.Equal(t, http.StatusUnauthorized, ask(http.MethodPost, "", `{}`).Code)
	assert.Equal(t, http.StatusUnauthorized, ask(http.MethodGet, "/name-available?name=x", "").Code)
}

func TestCodeName_RealDB(t *testing.T) {
	for in, want := range map[string]string{
		"Weekly sales by store": "weekly-sales-by-store", "  Café – Übersicht 2026! ": "cafe-ubersicht-2026",
		"売上": "automation", "a_b": "a-b", strings.Repeat("x", 300): strings.Repeat("x", 100),
	} {
		assert.Equal(t, want, CodeName(in))
	}
}

func TestAddressFree_RealDB(t *testing.T) {
	db := testdb.New(t)
	var id string
	require.NoError(t, db.QueryRow(`INSERT INTO scripts (name, display_name, owner_email) VALUES ('stock', 'Check stock', 'sam@example.com') RETURNING id::text`).Scan(&id))
	_, err := db.Exec(`INSERT INTO script_endpoints (script_id, name, methods, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit)
		VALUES ($1, 'stock', '{GET}', 'public', 10, 1, 1, 1, 1)`, id)
	require.NoError(t, err)
	who := &Caller{Caller: scriptsave.Caller{Email: "jane@example.com"}}
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{Names: Names{DB: db}, Caller: func(*http.Request) *Caller { return who }, ValidAddress: epbinding.ValidName})
	ask := func(query string) string {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/endpoints/name-available?"+query, http.NoBody))
		return rec.Body.String()
	}
	assert.JSONEq(t, `{"available":true,"name":"free_1"}`, ask("name=free_1"))
	assert.JSONEq(t, `{"available":false,"name":"stock","reason":"Another endpoint has this address. Choose another name."}`, ask("name=stock&automation="+id))
	assert.Contains(t, ask("name=Stock"), "Use up to 63 small letters")
	assert.Contains(t, ask("name="), "Type the last part")
	who.Email = "sam@example.com"
	assert.Contains(t, ask("name=stock"), "“Check stock” has this address. Choose another name.")
	assert.Contains(t, ask("name=stock&automation="+id), "This automation has this address already.")
	who.Email, who.Admin = "alex@example.com", true
	assert.Contains(t, ask("name=stock"), "“Check stock” has this address")
	who = nil
	assert.Contains(t, ask("name=stock"), "authentication required")
}

// late creates an automation of the same name just before the one asked for.
type late struct {
	*scriptstore.Store
	db *sql.DB
}

func (l late) Create(ctx context.Context, sc *script.Script, author script.Author) error {
	if _, err := l.db.ExecContext(ctx, `INSERT INTO scripts (name, display_name, owner_email) VALUES ($1, $2, $3)`, sc.Name, sc.DisplayName, sc.OwnerEmail); err != nil {
		return err
	}
	return l.Store.Create(ctx, sc, author)
}

// Two that are created at the same moment: the second is told the name is taken.
func TestCreate_TakenMeanwhile_RealDB(t *testing.T) {
	db := testdb.New(t)
	who := &Caller{Caller: scriptsave.Caller{Email: "jane@example.com", Roles: []string{"analyst"}}}
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{
		Names: Names{DB: db}, Scripts: late{scriptstore.New(db), db}, Gate: &scriptsave.Gate{}, Caller: func(*http.Request) *Caller { return who },
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/portal/scripts", strings.NewReader(`{"display_name":"Weekly sales"}`)))
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), nameTaken)
}
