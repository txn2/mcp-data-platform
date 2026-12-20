//go:build integration

package attrstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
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
		_, err := s.SaveAttribute(ctx, admin, "client-project", a, true)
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
	_, err := s.SaveAttribute(ctx, admin, "client-project", a, false)
	require.NoError(t, err)
	assert.Empty(t, text())
	a.Visibility = attribute.Readers
	_, err = s.SaveAttribute(ctx, admin, "client-project", a, false)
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
	assert.Zero(t, count("asset", "ast_x"))
	run(`DELETE FROM connection_instances`)
	assert.Zero(t, count("connection", "trino/warehouse"))
	run(`DELETE FROM projects`)
	assert.Zero(t, count("project", "prj_x"))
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
