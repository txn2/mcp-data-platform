//go:build integration

package attrstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/usecount"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// levels is each person's level on every item.
type levels map[string]attribute.Level

func (l levels) Levels(_ context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	for _, id := range ids {
		out[id] = l[who.Email]
	}
	return out, nil
}

func (levels) Every(context.Context, string) ([]string, error) {
	return []string{"prj_a", "prj_b"}, nil
}

var (
	admin  = attribute.Who{Email: "admin@example.com", Admin: true}
	lead   = attribute.Who{Email: "lead@example.com"}
	member = attribute.Who{Email: "member@example.com"}
)

func service(db *sql.DB) *attribute.Service {
	return &attribute.Service{Repo: New(db), Access: levels{
		admin.Email: attribute.Manage, lead.Email: attribute.Manage, member.Email: attribute.Write,
	}}
}

// define is the group Client project with one attribute of each shape the
// store treats differently.
func define(t *testing.T, s *attribute.Service) {
	t.Helper()
	ctx := context.Background()
	_, err := s.SaveGroup(ctx, admin, attribute.Group{Label: "Client project", Kinds: []string{"project", "site"}}, false)
	require.NoError(t, err)
	for _, a := range []attribute.Attribute{
		{Label: "Billing code", Type: attribute.TypeText, Required: true, ShowInLists: true},
		{Label: "Phone numbers", Type: attribute.TypePhone, Multiple: true},
		{Label: "Start", Type: attribute.TypeDate},
		{Label: "Service level", Type: attribute.TypeChoice, Options: []attribute.Option{{Label: "Standard"}, {Label: "Priority", Aliases: []string{"Prio"}}}},
		{Label: "Rate", Type: attribute.TypeMoney, Visibility: attribute.Managers},
		{Label: "Margin note", Type: attribute.TypeText, Visibility: attribute.Managers},
		{Label: "Background", Type: attribute.TypeLongText},
	} {
		_, err := s.SaveConfirmed(ctx, admin, "client-project", a, nil)
		require.NoError(t, err, a.Label)
	}
}

const filled = `{"client-project": {"billing-code": "ACME-2041", "start": "2026-11-03", "service-level": "prio",
	"phone-numbers": [{"value": "+1 212 555 0134", "label": "Mobile"}, "+1 (212) 555-0100"],
	"rate": {"amount": 185, "currency": "USD"}, "margin-note": "kestrel margin", "background": "They moved from a spreadsheet."}}`

func edit(raw string) attribute.Edit { return attribute.Edit{Attributes: json.RawMessage(raw)} }

func held(t *testing.T, s *attribute.Service, who attribute.Who, id string) map[string][]string {
	t.Helper()
	card, err := s.Of(context.Background(), who, "project", id)
	require.NoError(t, err)
	out := map[string][]string{}
	for _, g := range card.Groups {
		for _, a := range g.Attributes {
			for _, v := range a.Values {
				out[a.Key] = append(out[a.Key], v.Text)
			}
		}
	}
	return out
}

// TestAttributesRealDB sets, reads, finds, hides, merges and clears values
// through the service over PostgreSQL.
func TestAttributesRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := service(db)
	define(t, s)
	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{AddGroup: "client-project", Attributes: json.RawMessage(filled)}))

	all := held(t, s, lead, "prj_a")
	assert.Equal(t, []string{"+1 212 555 0134", "+1 (212) 555-0100"}, all["phone-numbers"], "kept in order, as typed")
	assert.Equal(t, []string{"185.00 USD"}, all["rate"])
	assert.Equal(t, []string{"Priority"}, all["service-level"])
	seen := held(t, s, member, "prj_a")
	assert.NotContains(t, seen, "rate")
	assert.NotContains(t, seen, "margin-note")
	assert.Contains(t, seen, "billing-code")

	find := func(who attribute.Who, filter string) []string {
		t.Helper()
		terms, err := s.Filter(ctx, who, json.RawMessage(filter))
		require.NoError(t, err, filter)
		got, err := s.Holding(ctx, who, terms[0])
		require.NoError(t, err, filter)
		ids := []string{}
		for _, m := range got {
			ids = append(ids, m.ItemID)
		}
		return ids
	}
	for _, f := range []string{
		`{"client-project.billing-code": "acme-2041"}`,
		`{"client-project.billing-code": {"op": "contains", "value": "2041"}}`,
		`{"client-project.start": {"op": "after", "value": "2026-11-02"}}`,
		`{"client-project.start": {"op": "between", "from": "2026-11-03", "to": "2026-11-03"}}`,
		`{"client-project.service-level": ["Standard", "PRIO"]}`,
		`{"client-project.rate": "185 USD"}`,
		`{"client-project.rate": {"op": "between", "from": "100 USD", "to": "200 USD"}}`,
		`{"client-project.background": {"op": "contains", "value": "spreadsheet moved"}}`,
		`{"client-project.start": {"op": "set"}}`,
		`"{\"client-project.billing-code\": \"ACME-2041\"}"`,
	} {
		assert.Equal(t, []string{"prj_a"}, find(lead, f), f)
	}
	assert.Equal(t, []string{"prj_a"}, find(lead, `{"client-project.phone-numbers": "+1 212-555-0100"}`))
	for _, f := range []string{
		`{"client-project.start": {"op": "after", "value": "2026-11-03"}}`,
		`{"client-project.billing-code": {"op": "contains", "value": "2_41"}}`,
		`{"client-project.rate": {"op": "before", "value": "185 USD"}}`,
		`{"client-project.rate": "185 EUR"}`,
		`{"client-project.service-level": "Standard"}`,
		`{"client-project.start": {"op": "not_set"}}`,
	} {
		assert.Empty(t, find(lead, f), f)
	}

	words := func(who attribute.Who, q string) []attribute.Match {
		t.Helper()
		got, err := s.Found(ctx, who, q, 10)
		require.NoError(t, err)
		return got
	}
	for _, q := range []string{"ACME-2041", "what did we do for acme-2041 last year?", "spreadsheet", "Prio", "+1 212 555 0100"} {
		assert.NotEmpty(t, words(member, q), q)
	}
	assert.Equal(t, "client-project.billing-code", words(member, "ACME-2041")[0].Attribute)
	for _, who := range []attribute.Who{member, lead, admin} {
		assert.Empty(t, words(who, "kestrel"), "a managers-only value is in no search text")
	}
	var indexed int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM item_attribute_values WHERE search_text ILIKE '%kestrel%' OR search_tsv @@ 'kestrel'`).Scan(&indexed))
	assert.Zero(t, indexed)

	merged, err := s.Merge(ctx, admin, "client-project.service-level", "priority", "standard")
	require.NoError(t, err)
	require.Len(t, merged.Options, 1)
	assert.Equal(t, []string{"Standard"}, held(t, s, lead, "prj_a")["service-level"])
	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", edit(`{"client-project": {"service-level": "Prio"}}`)))
	assert.Equal(t, []string{"Standard"}, held(t, s, lead, "prj_a")["service-level"], "a merged spelling means the option it was merged into")

	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{RemoveGroup: "client-project"}))
	assert.Empty(t, held(t, s, lead, "prj_a"))
	assert.Empty(t, find(lead, `{"client-project.billing-code": "ACME-2041"}`), "a removed group's values are found by nobody")
	assert.Empty(t, words(member, "ACME-2041"))
	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{AddGroup: "client-project"}))
	assert.Equal(t, []string{"ACME-2041"}, held(t, s, lead, "prj_a")["billing-code"])
	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{RemoveGroup: "client-project", Clear: true}))
	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{AddGroup: "client-project"}))
	assert.Empty(t, held(t, s, lead, "prj_a"))
}

// TestAttributeVisibilityChangeRealDB: an attribute that becomes managers-only
// leaves the search text at once, and comes back with the readers.
func TestAttributeVisibilityChangeRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := service(db)
	define(t, s)
	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{AddGroup: "client-project", Attributes: json.RawMessage(filled)}))
	text := func() (v string) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT search_text FROM item_attribute_values WHERE text_value = 'ACME-2041'`).Scan(&v))
		return v
	}
	assert.Equal(t, "ACME-2041", text())
	a := attribute.Attribute{Key: "billing-code", Label: "Billing code", Type: attribute.TypeText, Visibility: attribute.Managers}
	_, err := s.SaveAttribute(ctx, admin, "client-project", a, nil)
	require.NoError(t, err)
	assert.Empty(t, text())
	a.Visibility = attribute.Readers
	_, err = s.SaveAttribute(ctx, admin, "client-project", a, nil)
	require.NoError(t, err)
	assert.Equal(t, "ACME-2041", text())
}

// TestAttributesFollowTheItemRealDB: a deleted item's values go with it, by a
// row's deletion or its mark, and a renamed application keeps its values and
// its project links.
func TestAttributesFollowTheItemRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	run := func(q string) {
		t.Helper()
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	run(`INSERT INTO attribute_groups (id, key, label, kinds) VALUES ('agr_x', 'x', 'X', '{application}')`)
	run(`INSERT INTO attributes (id, group_id, key, label, type) VALUES ('atr_x', 'agr_x', 'code', 'Code', 'text')`)
	run(`INSERT INTO projects (id, name, created_by) VALUES ('prj_x', 'X', 'a@example.com')`)
	run(`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_x', 'orders', 'a@example.com', 'a@example.com')`)
	run(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('prj_x', 'application', 'orders', 'a@example.com')`)
	run(`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key) VALUES ('ast_x', 'u', 'Logo', 'text/html', 'b', 'k')`)
	run(`INSERT INTO connection_instances (kind, name) VALUES ('trino', 'warehouse')`)
	for _, item := range [][2]string{{"application", "orders"}, {"asset", "ast_x"}, {"connection", "trino/warehouse"}, {"project", "prj_x"}} {
		_, err := db.ExecContext(ctx, `INSERT INTO item_attribute_groups (item_kind, item_id, group_id) VALUES ($1, $2, 'agr_x')`, item[0], item[1])
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value) VALUES ($1, $2, $3, 'atr_x', 'v')`,
			"atv_"+item[0], item[0], item[1])
		require.NoError(t, err)
	}
	count := func(kind, id string) (n int) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT (SELECT COUNT(*) FROM item_attribute_values WHERE item_kind = $1 AND item_id = $2) +
			       (SELECT COUNT(*) FROM item_attribute_groups WHERE item_kind = $1 AND item_id = $2)`, kind, id).Scan(&n))
		return n
	}
	run(`UPDATE applications SET name = 'booking' WHERE name = 'orders'`)
	assert.Equal(t, 2, count("application", "booking"))
	assert.Zero(t, count("application", "orders"))
	var linked string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT item_id FROM project_links WHERE kind = 'application'`).Scan(&linked))
	assert.Equal(t, "booking", linked)
	run(`DELETE FROM applications`)
	assert.Zero(t, count("application", "booking"))
	run(`UPDATE portal_assets SET deleted_at = NOW()`)
	assert.Equal(t, 2, count("asset", "ast_x"), "a thing in Trash keeps its attributes")
	run(`DELETE FROM portal_assets`)
	assert.Zero(t, count("asset", "ast_x"))
	run(`DELETE FROM connection_instances`)
	assert.Zero(t, count("connection", "trino/warehouse"))
	run(`DELETE FROM projects`)
	assert.Zero(t, count("project", "prj_x"))
}

// TestTrashKeepsAttributesUnseenRealDB: an asset, a collection and a file in
// Trash keep their attributes, and no filter, search, count or carrier list
// finds them by those until they are restored.
func TestTrashKeepsAttributesUnseenRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	run := func(q string) {
		t.Helper()
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	run(`INSERT INTO attribute_groups (id, key, label, kinds) VALUES ('agr_x', 'x', 'X', '{asset,collection,resource,knowledge_page}')`)
	run(`INSERT INTO attributes (id, group_id, key, label, type) VALUES ('atr_x', 'agr_x', 'code', 'Code', 'choice')`)
	run(`INSERT INTO attribute_options (id, attribute_id, key, label) VALUES ('ato_x', 'atr_x', 'kestrel', 'Kestrel')`)
	run(`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key) VALUES ('it_x', 'u', 'Logo', 'text/html', 'b', 'k')`)
	run(`INSERT INTO portal_collections (id, owner_id, name) VALUES ('it_x', 'u', 'Logos')`)
	run(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		VALUES ('it_x', 'global', NULL, 'logos', 'a.txt', 'A', '', 'text/plain', 1, 'k', 'mcp://global/logos/a.txt', 'u', 'u@example.com')`)
	run(`INSERT INTO portal_knowledge_pages (id, title, body) VALUES ('it_x', 'Logos', '')`)
	tables := map[string]string{"knowledge_page": "portal_knowledge_pages", "asset": "portal_assets", "collection": "portal_collections", "resource": "resources"}
	for kind := range tables {
		run(`INSERT INTO item_attribute_groups (item_kind, item_id, group_id) VALUES ('` + kind + `', 'it_x', 'agr_x')`)
		run(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, match_text) VALUES ('atv_` + kind + `', '` + kind + `', 'it_x', 'atr_x', 'ato_x', 'ato_x')`)
	}
	store := New(db)
	seen := func(want ...string) {
		t.Helper()
		slices.Sort(want)
		kinds := func(list []attribute.Entry, err error) []string {
			require.NoError(t, err)
			out := []string{}
			for _, e := range list {
				out = append(out, e.Kind)
			}
			slices.Sort(out)
			return out
		}
		assert.Equal(t, want, kinds(store.Holders(ctx, attribute.Test{AttributeID: "atr_x", Equal: []string{"ato_x"}})))
		assert.Equal(t, want, kinds(store.Found(ctx, "kestrel", []string{"ato_x"}, 10)))
		carriers, err := store.Carriers(ctx, "agr_x")
		require.NoError(t, err)
		assert.Len(t, carriers, len(want))
		counts, err := store.Counts(ctx)
		require.NoError(t, err)
		assert.Len(t, counts.Groups["agr_x"], len(want))
		assert.Equal(t, len(want), counts.Attributes["atr_x"])
		assert.Equal(t, len(want), counts.Options["ato_x"])
	}
	seen("asset", "collection", "resource", "knowledge_page")
	for kind, table := range tables {
		run(`UPDATE ` + table + ` SET deleted_at = NOW()`)
		var left []string
		for other := range tables {
			if other != kind {
				left = append(left, other)
			}
		}
		seen(left...)
		held, err := store.Entries(ctx, kind, []string{"it_x"})
		require.NoError(t, err)
		assert.Len(t, held["it_x"], 1, "it keeps them")
		run(`UPDATE ` + table + ` SET deleted_at = NULL`)
		seen("asset", "collection", "resource", "knowledge_page")
	}
	for _, table := range tables {
		run(`UPDATE ` + table + ` SET deleted_at = NOW()`)
	}
	used, err := store.DeleteGroup(ctx, "agr_x")
	require.NoError(t, err)
	assert.Empty(t, used.Added, "nothing in Trash holds a group back")
}

// TestWriteIsOneTransactionRealDB: what a change writes to an item's history
// fails with the change, and the change with it.
func TestWriteIsOneTransactionRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := service(db)
	define(t, s)
	s.History = func(attribute.Who, attribute.Changed) func(context.Context, *sql.Tx) error {
		return func(context.Context, *sql.Tx) error { return errors.New("no history") }
	}
	require.Error(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{AddGroup: "client-project", Attributes: json.RawMessage(filled)}))
	assert.Empty(t, held(t, s, lead, "prj_a"))
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM item_attribute_groups`).Scan(&n))
	assert.Zero(t, n)
}

// groupOf defines a group with one text attribute, Code.
func groupOf(t *testing.T, s *attribute.Service, label string, everyProject bool) *attribute.Group {
	t.Helper()
	ctx := context.Background()
	g, err := s.SaveGroup(ctx, admin, attribute.Group{Label: label, Kinds: []string{"project", "site"}, EveryProject: everyProject}, true)
	require.NoError(t, err)
	a, err := s.SaveConfirmed(ctx, admin, g.Key, attribute.Attribute{Label: "Code", Type: attribute.TypeText}, nil)
	require.NoError(t, err)
	g.Attributes = []attribute.Attribute{*a}
	return g
}

// TestDeleteGroupRealDB (#3206): the items a group is on and the ones that
// keep a value of it are counted once each, a retired attribute's value
// counts, and an unused group goes with its attributes and options.
func TestDeleteGroupRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := service(db)
	store := New(db)
	g := groupOf(t, s, "Billing", false)
	set := func(id string, in attribute.Edit) {
		t.Helper()
		require.NoError(t, s.Set(ctx, lead, "project", id, in))
	}
	code := json.RawMessage(`{"billing": {"code": "ACME-2041"}}`)
	set("prj_a", attribute.Edit{AddGroup: "billing", Attributes: code})
	set("prj_b", attribute.Edit{AddGroup: "billing", Attributes: code})
	set("prj_b", attribute.Edit{RemoveGroup: "billing"})
	set("prj_c", attribute.Edit{AddGroup: "billing"})
	retired := g.Attributes[0]
	retired.Retired = true
	_, err := s.SaveAttribute(ctx, admin, "billing", retired, nil)
	require.NoError(t, err)

	used, err := store.DeleteGroup(ctx, g.ID)
	require.NoError(t, err)
	assert.Equal(t, usecount.Usage{Added: map[string]int{"project": 2}, Holding: map[string]int{"project": 1}}, used)
	assert.Equal(t, []string{"ACME-2041"}, held(t, s, lead, "prj_a")["code"], "a refused delete changes nothing")

	set("prj_b", attribute.Edit{AddGroup: "billing"})
	for _, id := range []string{"prj_a", "prj_b", "prj_c"} {
		set(id, attribute.Edit{RemoveGroup: "billing", Clear: true})
	}
	define(t, s)
	used, err = store.DeleteGroup(ctx, g.ID)
	require.NoError(t, err)
	assert.Equal(t, usecount.Usage{Added: map[string]int{}, Holding: map[string]int{}}, used)
	groups, err := store.Groups(ctx)
	require.NoError(t, err)
	groups = slices.DeleteFunc(groups, func(g attribute.Group) bool { return g.Builtin }) // the project work groups of 000335
	require.Len(t, groups, 1)
	assert.Equal(t, "client-project", groups[0].Key)
	require.NoError(t, s.DeleteGroup(ctx, admin, "client-project"), "a group with a choice's options")
	var left int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM attributes a JOIN attribute_groups g ON g.id = a.group_id WHERE NOT g.builtin)
		     + (SELECT COUNT(*) FROM attribute_options o JOIN attributes a ON a.id = o.attribute_id
		          JOIN attribute_groups g ON g.id = a.group_id WHERE NOT g.builtin)`).Scan(&left))
	assert.Zero(t, left)

	_, err = store.DeleteGroup(ctx, g.ID)
	require.ErrorIs(t, err, attribute.ErrNotFound)
	require.ErrorIs(t, store.UpdateGroup(ctx, g), attribute.ErrNotFound, "a group deleted while it was edited")
	require.ErrorIs(t, store.InsertAttribute(ctx, &attribute.Attribute{ID: "atr_new", GroupID: g.ID, Key: "k", Label: "K", Type: attribute.TypeText, Visibility: attribute.Readers}, ""), attribute.ErrNotFound)
	require.ErrorIs(t, store.UpdateAttribute(ctx, &retired, nil), attribute.ErrNotFound)

	every := groupOf(t, s, "Everywhere", true)
	set("prj_a", edit(`{"everywhere": {"code": "ACME-2041"}}`))
	used, err = store.DeleteGroup(ctx, every.ID)
	require.NoError(t, err)
	assert.Equal(t, usecount.Usage{Added: map[string]int{}, Holding: map[string]int{"project": 1}}, used, "a group on every project is on none by row")
}

// blockedOn waits until a session is waiting for a lock.
func blockedOn(t *testing.T, db *sql.DB, what string) {
	t.Helper()
	require.Eventually(t, func() bool {
		var n int
		err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		return err == nil && n > 0
	}, 20*time.Second, 10*time.Millisecond, what)
}

// TestDeleteGroupWaitsForAValueBeingSetRealDB (#3206): a delete that starts
// while a value is being set waits for it and is refused by it, and a value set
// while a group is being deleted waits and is refused by name. A plain delete
// would take the value with it.
func TestDeleteGroupWaitsForAValueBeingSetRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := service(db)
	store := New(db)

	billing := groupOf(t, s, "Billing", true)
	setting, release := make(chan struct{}), make(chan struct{})
	written := make(chan error, 1)
	go func() {
		written <- store.Write(ctx, attribute.Change{
			Kind: "project", ItemID: "prj_a", Set: map[string][]attribute.Entry{billing.Attributes[0].ID: {{Text: "ACME-2041"}}},
			Then: func(context.Context, *sql.Tx) error { close(setting); <-release; return nil },
		})
	}()
	<-setting
	type answer struct {
		used usecount.Usage
		err  error
	}
	deleted := make(chan answer, 1)
	go func() { used, err := store.DeleteGroup(ctx, billing.ID); deleted <- answer{used, err} }()
	blockedOn(t, db, "the delete waits for the value being set")
	close(release)
	require.NoError(t, <-written)
	got := <-deleted
	require.NoError(t, got.err)
	assert.Equal(t, map[string]int{"project": 1}, got.used.Holding, "the value set meanwhile is counted")
	assert.Equal(t, []string{"ACME-2041"}, held(t, s, lead, "prj_a")["code"])

	for _, of := range []func(g *attribute.Group) attribute.Change{
		func(g *attribute.Group) attribute.Change { return attribute.Change{AddGroup: g.ID} },
		func(g *attribute.Group) attribute.Change {
			return attribute.Change{Set: map[string][]attribute.Entry{g.Attributes[0].ID: {{Text: "x"}}}}
		},
	} {
		launch := groupOf(t, s, "Launch", false)
		change := of(launch)
		change.Kind, change.ItemID = "project", "prj_b"
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `SELECT 1 FROM attribute_groups WHERE id = $1 FOR UPDATE`, launch.ID)
		require.NoError(t, err)
		go func() { written <- store.Write(ctx, change) }()
		blockedOn(t, db, "the write waits for the delete")
		_, err = tx.ExecContext(ctx, `DELETE FROM attribute_groups WHERE id = $1`, launch.ID)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		var refused *attribute.RefusedError
		require.ErrorAs(t, <-written, &refused)
		assert.Contains(t, refused.Msg, "deleted")
	}
}

// TestTwoPeopleSavingAttributesNoticeEachOtherRealDB (#3328): a save that began
// from what the page showed is refused once somebody else saved, naming them;
// what a Member may not read changes nothing for them, not even the version.
func TestTwoPeopleSavingAttributesNoticeEachOtherRealDB(t *testing.T) {
	s := service(testdb.New(t))
	ctx := context.Background()
	define(t, s)
	set := func(ctx context.Context, who attribute.Who, values string) error {
		return s.Set(ctx, who, "project", "prj_a", attribute.Edit{Attributes: json.RawMessage(values)})
	}
	version := func(who attribute.Who) string {
		card, err := s.Of(ctx, who, "project", "prj_a")
		require.NoError(t, err)
		require.NotEmpty(t, card.Version)
		return card.Version
	}
	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{AddGroup: "client-project"}))
	require.NoError(t, set(ctx, lead, `{"client-project": {"billing-code": "OPS-1"}}`))
	opened := version(member)

	require.NoError(t, set(ctx, lead, `{"client-project": {"rate": {"amount": "185.00", "currency": "USD"}}}`))
	assert.Equal(t, opened, version(member), "a Member must not learn that a managers-only value changed")

	require.NoError(t, set(ctx, lead, `{"client-project": {"billing-code": "OPS-1"}}`))
	assert.Equal(t, opened, version(member), "saving the same value again changes nothing")

	require.NoError(t, set(ctx, lead, `{"client-project": {"billing-code": "OPS-2"}}`))
	err := set(basedon.With(ctx, opened), member, `{"client-project": {"billing-code": "OPS-3"}}`)
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, lead.Email, stale.By)
	card, err := s.Of(ctx, member, "project", "prj_a")
	require.NoError(t, err)
	assert.Equal(t, "OPS-2", card.Groups[0].Attributes[0].Values[0].Text)

	require.NoError(t, set(basedon.With(ctx, card.Version), member, `{"client-project": {"billing-code": "OPS-3"}}`))
	require.NoError(t, set(ctx, member, `{"client-project": {"billing-code": "OPS-4"}}`), "a client that sends no version saves as before")
}
