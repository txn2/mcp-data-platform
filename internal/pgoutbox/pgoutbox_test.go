package pgoutbox

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pgmigration"
)

func TestIdentifier(t *testing.T) {
	ident, err := Identifier("app.outbox")
	require.NoError(t, err)
	assert.Equal(t, `"app"."outbox"`, ident)
	for _, bad := range []string{"outbox", "App.outbox", `app.out"box`, "app.out box", "a.b.c", "app." + strings.Repeat("x", 60)} {
		_, err := Identifier(bad)
		assert.Error(t, err, bad)
	}
	assert.Equal(t, "app.outbox", Channel("app", "outbox"))
}

// TestTemplate names nothing in its schema with the schema (#2709):
// the migration applies to every environment's schema, the function pins the
// one it was created in and notifies that one's channel.
func TestTemplate(t *testing.T) {
	up, down, err := Template("app", "events", []string{"orders", "billing.invoices"}, true)
	require.NoError(t, err)
	for _, want := range []string{
		`CREATE TABLE "events"`, `CREATE FUNCTION "events_capture"() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT`,
		`pg_notify(current_schema() || '.events', '')`, `ON "orders" FOR EACH ROW`, `ON "billing"."invoices" FOR EACH ROW`,
	} {
		assert.Contains(t, up, want)
	}
	assert.NotContains(t, up, `"app".`, "the schema the template is written for is never named")
	assert.Equal(t, `DROP TRIGGER IF EXISTS "events_capture" ON "orders";
DROP TRIGGER IF EXISTS "events_capture" ON "billing"."invoices";
DROP FUNCTION IF EXISTS "events_capture"();
DROP TABLE IF EXISTS "events";
`, down)
	require.NoError(t, pgmigration.CheckSQL(up, true), "the template passes the checks every migration does")
	require.NoError(t, pgmigration.CheckSQL(down, true))

	quiet, quietDown, err := Template("app", "events", []string{"orders"}, false)
	require.NoError(t, err)
	assert.NotContains(t, quiet, "pg_notify", "notify off writes the row and sends nothing")
	assert.Contains(t, quiet, `INSERT INTO "events"`)
	assert.Contains(t, quiet, `ON "orders" FOR EACH ROW`)
	require.NoError(t, pgmigration.CheckSQL(quiet, true))
	assert.Contains(t, quietDown, `DROP TABLE IF EXISTS "events"`)

	_, _, err = Template("app", "events", []string{"Orders"}, true)
	require.Error(t, err)
	_, _, err = Template("app", "Events", nil, true)
	require.Error(t, err)
}

func TestDrainSQL(t *testing.T) {
	sel, del := DrainSQL(`"app"."outbox"`)
	assert.Contains(t, sel, `FROM "app"."outbox" ORDER BY id LIMIT $1::int FOR UPDATE SKIP LOCKED`)
	assert.Equal(t, `/* mcp-data-platform */ DELETE FROM "app"."outbox" WHERE id = ANY($1::bigint[])`, del)
}
