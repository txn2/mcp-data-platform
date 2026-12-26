//go:build integration

package changesapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/changesapi"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/configstore/postgres"
)

const oldSecret = "p4ssw0rd-of-an-old-release"

type smtpLike struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Password string `json:"password"`
}

func filled(t *testing.T) *sql.DB {
	t.Helper()
	db, ctx := testdb.New(t), context.Background()
	exec := func(q string, args ...any) {
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	exec(`TRUNCATE config_changelog`)
	exec(`INSERT INTO users (email, first_name, last_name) VALUES ('priya@example.com', 'Priya', 'Shah')`)
	exec(`INSERT INTO config_changelog (key, action, value_text, changed_by, changed_at) VALUES
		('smtp.settings', 'set', $1, 'old@example.com', now() - interval '90 days')`, oldSecret)
	store := postgres.New(db)
	require.NoError(t, store.Set(ctx, "server.agent_instructions", "Weeks start on Monday.", "sam@example.com"))
	require.NoError(t, store.Set(ctx, "server.agent_instructions", "Weeks start on Monday. Prices are net.", "priya@example.com"))
	require.NoError(t, store.Set(ctx, "tools.deny", `["crm__delete_*"]`, "sam@example.com"))
	require.NoError(t, store.Set(ctx, "tools.deny", `["graphql_query","graphql_export"]`, "sam@example.com"))
	require.NoError(t, store.Set(ctx, "tool.trino_query.description", "Ask the warehouse.", "sam@example.com"))
	require.NoError(t, store.Delete(ctx, "tool.trino_query.description", "sam@example.com"))
	require.NoError(t, configlog.SaveSection(ctx, db, "smtp", smtpLike{"mail.example.com", 587, "hunter2-secret"}, "priya@example.com"))
	require.NoError(t, configlog.SaveSection(ctx, db, "smtp", smtpLike{"mail.example.com", 587, "hunter2-secret"}, ""))
	exec(`INSERT INTO config_changelog (kind, key, action, fields, changed_by) VALUES
		('connection', 's3/receipts', 'create', '{region,secret_access_key,"other fields"}', 'sam@example.com'),
		('connection', 's3/receipts', 'delete', '{region}', 'sam@example.com')`)
	return db
}

type list struct {
	changesapi.ChangeList
}

func served(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	changesapi.Register(mux, func(h http.Handler) http.Handler { return h }, &changesapi.Changes{
		DB: db, Titles: func(context.Context) toollist.Titles { return toollist.Titles{"trino_query": "Run a query"} },
	})
	return mux
}

func get(t *testing.T, h http.Handler, path string, into any) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
	assert.NotContains(t, rec.Body.String(), oldSecret, "a text of an old release is never shown")
	assert.NotContains(t, rec.Body.String(), "hunter2-secret")
	if into != nil {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	return rec.Code
}

func summaries(l list) []string {
	out := []string{}
	for _, c := range l.Items {
		out = append(out, c.Name+": "+c.Action+": "+c.Summary)
	}
	return out
}

const listPath = "/api/v1/admin/config/changes/list"

func TestTheChangeLogSaysWhatWasDone_RealDB(t *testing.T) {
	db := filled(t)
	h := served(db)
	var all list
	require.Equal(t, http.StatusOK, get(t, h, listPath, &all))
	assert.Equal(t, []string{
		"receipts: deleted: Region",
		"receipts: created: Region, Secret access key, Other fields",
		"Email: changed: Nothing changed",
		"Email: created: Password, Port, Server",
		"Description of Run a query: original: The text written here was deleted",
		"Description of Run a query: changed: New text, 3 words",
		"Hidden tools: changed: 2 more hidden, 1 shown again",
		"Hidden tools: changed: 1 more hidden",
		"Agent instructions: changed: 3 words more",
		"Agent instructions: changed: New text, 4 words",
		"smtp.settings: changed: A text of an earlier version of the platform",
	}, summaries(all))
	assert.True(t, all.Recorded)
	assert.Equal(t, 11, all.Total)
	assert.True(t, all.Items[0].Gone)
	assert.Empty(t, all.Items[0].Page)
	assert.Equal(t, "/admin/settings/email", all.Items[2].Page)
	assert.True(t, all.Items[2].Newest)
	assert.False(t, all.Items[3].Newest)
	assert.Empty(t, all.Items[2].By)

	labels := map[string]string{}
	for _, v := range all.Filters["what"] {
		labels[v.Value] = v.Label
	}
	assert.Equal(t, "Email", labels["setting/smtp"])

	// By the name the page shows: nobody, old@example.com, Priya Shah, and Zed
	// Ant, whose address begins with an s.
	_, err := db.ExecContext(t.Context(), `INSERT INTO users (email, first_name, last_name) VALUES ('sam@example.com', 'Zed', 'Ant')`)
	require.NoError(t, err)
	get(t, h, listPath+"?sort=by", &all)
	people := []string{}
	for _, c := range all.Items {
		if len(people) == 0 || people[len(people)-1] != c.By {
			people = append(people, c.By)
		}
	}
	assert.Equal(t, []string{"", "old@example.com", "priya@example.com", "sam@example.com"}, people)
	assert.Equal(t, "Description of Run a query", labels["platform/tool.trino_query.description"])
}

func TestTheChangeLogIsSearchedByTheShownWords_RealDB(t *testing.T) {
	h := served(filled(t))
	for query, want := range map[string]int{
		"q=email": 2, "q=priya+shah": 2, "q=password": 1, "q=monday": 2, "q=run+a+query": 2, "q=deleted+receipts": 1,
		"q=back+to+the+original": 1, "q=p4ssw0rd": 0, "q=hunter2": 0, "f.kind=connection": 2, "f.kind=hidden_tools&f.kind=description": 2,
		"f.act=original": 1, "f.by=": 1, "f.what=" + url.QueryEscape("setting/smtp"): 2, "f.at=24h": 10, "f.what=connection%2Fs3%2Fold-crm": 0,
	} {
		var got list
		require.Equal(t, http.StatusOK, get(t, h, listPath+"?"+query, &got), query)
		assert.Equal(t, want, got.Total, query)
		assert.Len(t, got.Items, want, query)
		assert.Equal(t, 11, got.All, query)
	}
	assert.Equal(t, http.StatusBadRequest, get(t, h, listPath+"?f.person=x", nil))
}

func TestOneChangeComparesItsTextAndOffersAnEarlierOne_RealDB(t *testing.T) {
	db := filled(t)
	h := served(db)
	var all list
	get(t, h, listPath+"?f.kind=agent_instructions", &all)
	require.Len(t, all.Items, 2)
	newest, first := all.Items[0].ID, all.Items[1].ID
	read := func(id int64, query string) (d changesapi.Detail) {
		require.Equal(t, http.StatusOK, get(t, h, "/api/v1/admin/config/changes/"+strconv.FormatInt(id, 10)+query, &d))
		return d
	}
	one := read(newest, "?f.kind=agent_instructions")
	assert.Equal(t, "Weeks start on Monday.", *one.Text.Before)
	assert.Equal(t, "Weeks start on Monday. Prices are net.", *one.Text.After)
	require.NotNil(t, one.Use, "the newest offers the one before it")
	assert.Equal(t, "Weeks start on Monday.", one.Use.Value)
	assert.Equal(t, strconv.FormatInt(newest, 10), one.Use.Version)
	assert.True(t, one.Use.At.Before(one.At), "the date of the earlier text")
	assert.Equal(t, 1, one.Place.Position)
	assert.Equal(t, strconv.FormatInt(first, 10), one.Place.Next)
	assert.Equal(t, 2, one.Place.Total)

	old := read(first, "")
	assert.True(t, old.First)
	assert.Nil(t, old.Text.Before)
	assert.Equal(t, "Weeks start on Monday.", old.Use.Value)
	assert.Equal(t, "Weeks start on Monday. Prices are net.", *old.Use.Now)

	get(t, h, listPath+"?f.kind=hidden_tools", &all)
	tools := read(all.Items[0].ID, "")
	assert.Equal(t, []string{"graphql_query", "graphql_export"}, tools.Tools.Hidden)
	assert.Equal(t, []string{"crm__delete_*"}, tools.Tools.Shown)
	assert.Nil(t, tools.Text)

	get(t, h, listPath+"?f.kind=other", &all)
	older := read(all.Items[0].ID, "")
	assert.Nil(t, older.Text)
	assert.Nil(t, older.Use)

	get(t, h, listPath+"?f.act=original", &all)
	back := read(all.Items[0].ID, "")
	assert.Nil(t, back.Text.After)
	assert.Equal(t, "Ask the warehouse.", back.Use.Value)
	assert.Equal(t, http.StatusNotFound, get(t, h, "/api/v1/admin/config/changes/999999", nil))
	assert.Equal(t, http.StatusNotFound, get(t, h, "/api/v1/admin/config/changes/x", nil))
}

func TestAServerWithoutADatabaseRecordsNothing_RealDB(t *testing.T) {
	var got list
	require.Equal(t, http.StatusOK, get(t, served(nil), listPath, &got))
	assert.False(t, got.Recorded)
	assert.Empty(t, got.Items)
}
