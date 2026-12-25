//go:build integration

package tablelist

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func run(t *testing.T, db *sql.DB, statements ...string) {
	t.Helper()
	for _, q := range statements {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
}

func request(t *testing.T, s Store, query string) listquery.Request {
	t.Helper()
	req, err := listquery.Read(httptest.NewRequest("GET", "/tables/list?"+query, nil), s.List(Viewer{}).Fields())
	require.NoError(t, err)
	return req
}

// seed makes a table in every state: files in versions, a deleted file, a
// webhook, and one table on a connection others do not have.
func seed(t *testing.T) Store {
	t.Helper()
	db := testdb.New(t)
	regs := regstore.NewPostgresStore(db)
	run(t, db,
		`INSERT INTO users (email, first_name, last_name) VALUES ('alice@example.com', 'Zoe', 'Young') ON CONFLICT (email) DO UPDATE SET first_name = 'Zoe', last_name = 'Young'`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uploader_sub, uploader_email, uri)
		 VALUES ('res_1', 'global', NULL, 'lists', 'stores.csv', 'Store list', 'Every store', 'text/csv', 10, 'r/res_1/v3/stores.csv', 'a', 'alice@example.com', 'mcp://r/1')`,
		`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key) VALUES
		 ('res_1', 1, 'text/csv', 1, 'r/res_1/v1/stores.csv'), ('res_1', 2, 'text/csv', 1, 'r/res_1/v2/stores.csv'), ('res_1', 3, 'text/csv', 1, 'r/res_1/v3/stores.csv')
		 ON CONFLICT DO NOTHING`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, current_version)
		 VALUES ('ast_1', 'b', 'bob@example.com', 'Answers', '', 'application/x-ndjson', 'assets', 'a/ast_1/v2/answers.jsonl', 2)`,
		`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes) VALUES
		 ('v1', 'ast_1', 1, 'a/ast_1/answers.jsonl', 'assets', 'x', 1), ('v2', 'ast_1', 2, 'a/ast_1/v2/answers.jsonl', 'assets', 'x', 1)`,
	)
	cols := []tablecsv.Column{{Name: "store", Type: "VARCHAR"}, {Name: "The Region", Type: "VARCHAR"}}
	add := func(id, table, conn, kind, source, location, by string, change func(*tableregister.Registration)) {
		r := tableregister.Registration{
			ID: id, SourceKind: kind, SourceID: source, Connection: conn, Catalog: "scratch", Schema: "uploads", Table: table,
			Location: location, RegisteredBy: by, Columns: cols, Follow: true,
		}
		if change != nil {
			change(&r)
		}
		require.NoError(t, regs.Insert(context.Background(), r))
	}
	const res, alice, bob = tableregister.KindResource, "alice@example.com", "bob@example.com"
	add("ok", "stores", "main", res, "res_1", "s3://res/r/res_1/v3/", alice, nil)
	add("copy", "stores_typed", "main", res, "res_1", "s3://res/r/res_1/v3/_tables/copy/", alice, func(r *tableregister.Registration) {
		r.Follow, r.ConvertedKey, r.Rows, r.ColumnsGiven = false, "r/res_1/v3/_tables/copy/data.parquet", 4120, true
		r.Columns = []tablecsv.Column{{Name: "opened", Type: "DATE"}}
	})
	add("older", "stores_old", "main", res, "res_1", "s3://res/r/res_1/v2/", alice, func(r *tableregister.Registration) { r.Follow = false })
	add("stuck", "answers", "main", tableregister.KindAsset, "ast_1", "s3://assets/a/ast_1/", bob, nil)
	add("gone", "lost", "main", res, "res_gone", "s3://res/r/res_gone/", bob, nil)
	add("making", "big", "main", res, "res_1", "s3://res/r/res_1/v3/_tables/making/", bob, func(r *tableregister.Registration) {
		r.Columns, r.Asked, r.ColumnsGiven = nil, cols, true
		r.Conversion = tableregister.Conversion{State: tableregister.StateConverting, TotalBytes: 200, Token: "t"}
	})
	add("silent", "big_stopped", "main", res, "res_1", "s3://res/r/res_1/v3/_tables/silent/", bob, func(r *tableregister.Registration) {
		r.Columns = nil
		r.Conversion = tableregister.Conversion{State: tableregister.StateConverting, TotalBytes: 200, Token: "t"}
	})
	add("hook", "webhook_orders", "main", tableregister.KindWebhook, "orders", "s3://res/hooks/orders/", "", nil)
	add("other", "secret_plan", "finance", res, "res_1", "s3://res/r/res_1/v3/", bob, nil)
	require.NoError(t, regs.RecordFollowFailure(context.Background(), "stuck", "Two rows have a line break. "+tableregister.RepairOffer))
	run(t, db,
		`UPDATE table_registrations SET conversion_read_bytes = 80 WHERE id = 'making'`,
		`UPDATE table_registrations SET conversion_at = NOW() - INTERVAL '3 minutes' WHERE id = 'silent'`)
	return Store{DB: db, Registrations: regs, ResourceBucket: "res"}
}

func member(email string) Viewer {
	return Viewer{Caller: tableregister.Caller{UserID: "u", Email: email, Persona: "analyst"}, Connections: []string{"main"}, OpensAutomations: true, OpensPrompts: true}
}

func ids(p *Page) []string {
	out := make([]string, 0, len(p.Items))
	for _, r := range p.Items {
		out = append(out, r.ID)
	}
	return out
}

func number(p *Page, filter, value string) int {
	for _, v := range p.Filters[filter] {
		if v.Value == value {
			return v.Count
		}
	}
	return 0
}

func TestList_SaysWhatEachTableShows_RealDB(t *testing.T) {
	s := seed(t)
	page, err := s.Read(context.Background(), member("alice@example.com"), request(t, s, "sort=name"))
	require.NoError(t, err)
	got := map[string]Row{}
	for _, r := range page.Items {
		got[r.ID] = r
	}
	for id, state := range map[string]string{
		"ok": StateOK, "copy": StatePinned, "older": StateOlder, "stuck": StateStuck, "gone": StateFileGone,
		"making": StateMaking, "silent": StateFailed, "hook": StateLive,
	} {
		assert.Equal(t, state, got[id].State, id)
		assert.Equal(t, 1, number(page, "state", state), state)
	}
	assert.Equal(t, []int{3, 3}, []int{got["copy"].Version, got["copy"].NewestVersion}, "a converted copy is of its version")
	assert.Equal(t, []int{2, 3}, []int{got["older"].Version, got["older"].NewestVersion})
	assert.Equal(t, []int{1, 2}, []int{got["stuck"].Version, got["stuck"].NewestVersion})
	assert.Equal(t, 40, got["making"].Percent)
	assert.Equal(t, "Two rows have a line break.", got["stuck"].Reason)
	assert.True(t, got["stuck"].MayCorrect)
	assert.Equal(t, stopped, got["silent"].Reason)
	assert.Equal(t, "Store list", got["ok"].Source.Name)
	assert.True(t, got["gone"].Source.Missing)
	assert.Equal(t, "orders", got["hook"].Source.Name)
	assert.False(t, got["hook"].Source.Missing)
	assert.True(t, got["ok"].MayChange)
	assert.False(t, got["stuck"].MayChange, "another person's")
	assert.False(t, got["hook"].MayChange)
}

// TestList_AnotherConnectionIsNotThere: neither a row nor a number says that
// the connection a person does not have holds a table.
func TestList_AnotherConnectionIsNotThere_RealDB(t *testing.T) {
	s, ctx := seed(t), context.Background()
	v := member("alice@example.com")
	page, err := s.Read(ctx, v, request(t, s, ""))
	require.NoError(t, err)
	assert.Equal(t, 8, page.Total)
	assert.Equal(t, 8, page.All)
	assert.NotContains(t, ids(page), "other")
	assert.Zero(t, number(page, "connection", "finance"))
	page, err = s.Read(ctx, v, request(t, s, "q=secret&f.connection=finance"))
	require.NoError(t, err)
	assert.Zero(t, page.Total)
	_, err = s.Detail(ctx, v, "other", request(t, s, ""))
	require.ErrorIs(t, err, ErrNoTable)
	page, err = s.Read(ctx, Viewer{Caller: v.Caller}, request(t, s, ""))
	require.NoError(t, err)
	assert.Zero(t, page.All, "nobody's connections are nothing")
	page, err = s.Read(ctx, Viewer{Everything: true}, request(t, s, "f.connection=finance"))
	require.NoError(t, err)
	assert.Equal(t, []string{"other"}, ids(page))
}

func TestList_SearchesFilesAndPeopleAndSortsByShownName_RealDB(t *testing.T) {
	s, ctx, v := seed(t), context.Background(), member("alice@example.com")
	page, err := s.Read(ctx, v, request(t, s, "q=stores"))
	require.NoError(t, err)
	assert.Equal(t, "ok", page.Items[0].ID, "the table with exactly that name is first")
	page, err = s.Read(ctx, v, request(t, s, "q=zoe"))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"ok", "copy", "older"}, ids(page), "a person is found by name")
	page, err = s.Read(ctx, v, request(t, s, "sort=-made_by&f.state=ok&f.state=stuck"))
	require.NoError(t, err)
	assert.Equal(t, []string{"ok", "stuck"}, ids(page), "by the name shown: Zoe comes after bob@example.com")
	for _, sort := range []string{"file", "state", "connection", "columns", "made"} {
		_, err = s.Read(ctx, v, request(t, s, "sort="+sort))
		require.NoError(t, err, sort)
	}
}

func TestDetail_IsThePageOfATable_RealDB(t *testing.T) {
	s, ctx, v := seed(t), context.Background(), member("alice@example.com")
	run(t, s.DB,
		`INSERT INTO scripts (id, name, display_name, source_code, owner_email) VALUES
		 (gen_random_uuid(), 'weekly', 'Weekly stores', 'SELECT * FROM scratch.uploads.stores', 'bob@example.com'),
		 (gen_random_uuid(), 'other', 'Other', 'SELECT * FROM scratch.uploads.stores_old', 'bob@example.com')`,
		`UPDATE scripts SET status = 'active', enabled = TRUE`,
		`INSERT INTO script_schedules (script_id, cron_spec, timezone, enabled, next_run_at, created_at)
		 SELECT id, spec, 'America/Chicago', on_, next, NOW() + n * INTERVAL '1 second' FROM scripts, (VALUES
		 (1, '0 8 * * 1-5', TRUE, NOW()), (2, '@every 2h', TRUE, NOW()), (3, '0 1 * * *', FALSE, NOW()), (4, '0 2 * * *', TRUE, NULL)) w (n, spec, on_, next)
		 WHERE name = 'weekly'`,
		`INSERT INTO prompts (id, name, display_name, content, scope, owner_email, status, enabled) VALUES
		 (gen_random_uuid(), 'mine', 'Mine', 'Read uploads.stores first', 'personal', 'alice@example.com', 'approved', TRUE),
		 (gen_random_uuid(), 'his', 'Secret of Bob', 'Read uploads.stores first', 'personal', 'bob@example.com', 'approved', TRUE)`)
	d, err := s.Detail(ctx, v, "ok", request(t, s, "sort=name&f.state=ok&f.state=older&f.state=pinned"))
	require.NoError(t, err)
	assert.Equal(t, "Every store", d.Description)
	assert.Equal(t, "csv", d.Format)
	assert.Equal(t, "SELECT store, \"The Region\"\nFROM scratch.uploads.stores\nLIMIT 100", d.SQL)
	assert.Equal(t, "1", d.BaseVersion)
	assert.Nil(t, d.Rows)
	assert.Equal(t, listquery.Place{Next: "older", Position: 1, Total: 3}, d.Place)
	require.Len(t, d.UsedBy.Data, 2)
	assert.Equal(t, "Weekly stores", d.UsedBy.Data[0].Name)
	assert.Equal(t, "Mine", d.UsedBy.Data[1].Name)
	assert.Equal(t, []int{1, 1, 0, 3}, []int{d.UsedBy.Hidden, d.UsedBy.HiddenPrompts, d.UsedBy.HiddenAutomations, d.UsedBy.Total},
		"another person's prompt is a number")
	assert.Equal(t, []string{"Weekdays at 8:00 AM, Chicago time", "Every 2 hours, counted from when it was saved"}, d.UsedBy.Data[0].Schedules,
		"not the one that is paused, nor the one that is over")

	closed := v
	closed.OpensAutomations = false
	uses, err := s.UsedBy(ctx, closed, "stores")
	require.NoError(t, err)
	assert.Equal(t, []Use{{Kind: "prompt", ID: d.UsedBy.Data[1].ID, Name: "Mine", Href: d.UsedBy.Data[1].Href}}, uses.Data)
	assert.Equal(t, []int{2, 1, 1, 3}, []int{uses.Hidden, uses.HiddenPrompts, uses.HiddenAutomations, uses.Total},
		"somebody without the section of automations reads how many there are, and no name")
	closed.OpensPrompts = false
	uses, err = s.UsedBy(ctx, closed, "stores")
	require.NoError(t, err)
	assert.Empty(t, uses.Data)
	assert.Equal(t, 2, uses.HiddenPrompts)

	run(t, s.DB, `UPDATE scripts SET enabled = FALSE`)
	uses, err = s.UsedBy(ctx, v, "stores")
	require.NoError(t, err)
	assert.Empty(t, uses.Data[0].Schedules, "an automation that is off does not start")

	d, err = s.Detail(ctx, v, "copy", request(t, s, ""))
	require.NoError(t, err)
	require.NotNil(t, d.Rows)
	assert.EqualValues(t, 4120, *d.Rows)
	assert.Contains(t, d.Copy, "given types")

	d, err = s.Detail(ctx, v, "making", request(t, s, ""))
	require.NoError(t, err)
	assert.Len(t, d.Declared, 2, "the columns it was asked with")
	assert.Empty(t, d.SQL, "there is nothing to query yet")

	d, err = s.Detail(ctx, v, "gone", request(t, s, ""))
	require.NoError(t, err)
	assert.Empty(t, d.Format)
}

func TestNames_AreThoseOfTablesAndFiles_RealDB(t *testing.T) {
	s, ctx := seed(t), context.Background()
	rows, err := s.Rows(ctx, []string{"older", "other"})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "Store list", rows["older"].Source.Name)
	assert.Equal(t, 2, rows["older"].Version)
	run(t, s.DB, `UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'ast_1'`)
	gone, never := Source{Kind: "asset", ID: "ast_1"}, Source{Kind: "resource", ID: "res_gone"}
	names, err := s.FileNames(ctx, []Source{gone, never})
	require.NoError(t, err)
	assert.Equal(t, map[Source]string{gone: "Answers", never: ""}, names, "a deleted file keeps its name")
}
