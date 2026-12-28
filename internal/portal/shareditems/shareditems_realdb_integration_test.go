//go:build integration

package shareditems

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const longAgo = "2020-01-01"

// world is what other people shared with Lee (lee, lee@example.com, persona
// buyer), and all that must not be listed. A share's minute orders it.
var world = []string{
	`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
		('plan', 'ann', 'ann@example.com', 'Staffing plan', 'text/html', 'b', 'k'),
		('inside', 'ann', 'ann@example.com', 'In a shared collection', 'text/html', 'b', 'k'),
		('mine', 'lee', 'lee@example.com', 'Mine', 'text/html', 'b', 'k'),
		('revoked', 'ann', 'ann@example.com', 'Revoked', 'text/html', 'b', 'k'),
		('ended', 'ann', 'ann@example.com', 'Ended', 'text/html', 'b', 'k'),
		('deleted', 'ann', 'ann@example.com', 'Deleted', 'text/html', 'b', 'k'),
		('open', 'ann', 'ann@example.com', 'Open to everyone', 'text/html', 'b', 'k'),
		('others', 'ann', 'ann@example.com', 'For somebody else', 'text/html', 'b', 'k')`,
	`UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'deleted'`,
	`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('monday', 'ann', 'ann@example.com', 'Monday meeting')`,
	`INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s1', 'monday', 'One', 0)`,
	`INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i1', 's1', 'inside', 0), ('i2', 's1', 'plan', 1)`,
	`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email) VALUES
		('sheet', 'user', 'ann', '', 'costs.csv', 'Costs', 'd', 'text/csv', 1, 'k', 'mcp://user/ann/samples/costs.csv', 'ann', 'ann@example.com')`,
	`INSERT INTO prompts (id, name, display_name, content, owner_email, scope) VALUES
		('11111111-1111-1111-1111-111111111111', 'weekly', 'Weekly report', 'c', 'ann@example.com', 'personal'),
		('22222222-2222-2222-2222-222222222222', 'off', 'Turned off', 'c', 'ann@example.com', 'personal')`,
	`UPDATE prompts SET enabled = false WHERE name = 'off'`,
	share("asset_id", "plan", "shared_with_email", "'Lee@Example.com'", "viewer", 1),
	share("collection_id", "monday", "shared_with_user_id", "'lee'", "editor", 2),
	share("resource_id", "sheet", "shared_with_persona", "'buyer'", "viewer", 3),
	share("prompt_id", "11111111-1111-1111-1111-111111111111", "shared_with_email", "'lee@example.com'", "viewer", 4),
	share("prompt_id", "22222222-2222-2222-2222-222222222222", "shared_with_email", "'lee@example.com'", "viewer", 5),
	share("asset_id", "mine", "shared_with_persona", "'buyer'", "viewer", 6),
	share("asset_id", "revoked", "shared_with_email", "'lee@example.com'", "viewer", 7),
	share("asset_id", "ended", "shared_with_email", "'lee@example.com'", "viewer", 8),
	share("asset_id", "deleted", "shared_with_email", "'lee@example.com'", "viewer", 9),
	share("asset_id", "open", "shared_with_email", "NULL", "viewer", 10),
	share("asset_id", "others", "shared_with_email", "'kim@example.com'", "viewer", 11),
	`UPDATE portal_shares SET revoked = TRUE WHERE asset_id = 'revoked'`,
	`UPDATE portal_shares SET expires_at = NOW() - INTERVAL '1 minute' WHERE asset_id = 'ended'`,
}

// share is one share by Ann, made so many minutes after tomorrow began, which
// is after opens of files and prompts were first counted.
func share(column, id, to, who, permission string, minute int) string {
	key := id + to + permission
	return `INSERT INTO portal_shares (id, token, ` + column + `, ` + to + `, created_by, permission, created_at)
		VALUES (md5('` + key + `'), md5('t` + key + `'), '` + id + `', ` + who + `, 'ann@example.com', '` + permission + `',
		date_trunc('day', NOW()) + INTERVAL '1 day' + INTERVAL '1 minute' * ` + strconv.Itoa(minute) + `)`
}

func TestListRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	do := func(q string) {
		t.Helper()
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	for _, q := range world {
		do(q)
	}
	asked := Asked{Reach: portaldomain.NewReach("lee", "lee@example.com", "analyst+buyer", portaldomain.ScopeAll), Key: "lee", Kinds: Kinds, Limit: 20}
	list := func(change func(*Asked)) []Item {
		t.Helper()
		in := asked
		if change != nil {
			change(&in)
		}
		items, err := (&Store{DB: db}).List(ctx, in)
		require.NoError(t, err)
		return items
	}
	names := func(items []Item) []string {
		out := []string{}
		for _, it := range items {
			out = append(out, it.Name)
		}
		return out
	}

	all := list(nil)
	require.Equal(t, []string{"Weekly report", "Costs", "Monday meeting", "Staffing plan"}, names(all), "the last shared first, and nothing else")
	assert.Equal(t, "ann@example.com", all[0].SharedBy)
	assert.Equal(t, portaldomain.PermissionViewer, all[1].Permission)
	assert.Equal(t, portaldomain.PermissionEditor, all[2].Permission)
	assert.Equal(t, portaldomain.PermissionEditor, all[3].Permission, "the collection it is in lets them edit it")
	for _, it := range all {
		assert.True(t, it.New, it.Name)
	}

	// Shared again with a persona they hold: once, by the later share.
	do(share("asset_id", "plan", "shared_with_persona", "'buyer'", "viewer", 20))
	assert.Equal(t, []string{"Staffing plan", "Weekly report", "Costs", "Monday meeting"}, names(list(nil)))
	assert.Equal(t, []string{"Staffing plan"}, names(list(func(a *Asked) { a.Limit = 1 })))
	assert.Equal(t, []string{"Costs", "Monday meeting"}, names(list(func(a *Asked) { a.Kinds = []string{"file", "collection"} })))
	assert.Empty(t, list(func(a *Asked) { a.Kinds = nil }))
	assert.Empty(t, list(func(a *Asked) { a.Reach = portaldomain.NewReach("", "", "", portaldomain.ScopeAll) }))

	// A person from outside reads, whatever a share says.
	for _, it := range list(func(a *Asked) {
		outside := *a.Reach
		outside.External = true
		a.Reach = &outside
	}) {
		assert.Equal(t, portaldomain.PermissionViewer, it.Permission, it.Name)
	}

	// What they opened is not new, and what somebody else opened still is.
	do(`INSERT INTO portal_opens (user_id, target_type, target_id) VALUES
		('lee', 'asset', 'plan'), ('lee', 'resource', 'sheet'), ('lee', 'prompt', '11111111-1111-1111-1111-111111111111'), ('kim', 'collection', 'monday')`)
	assert.Equal(t, []string{"Monday meeting"}, names(list(func(a *Asked) { a.Unopened = true })))
	assert.Len(t, list(nil), 4)

	// Before opens of files and prompts were counted, nobody knows.
	do(`DELETE FROM portal_opens WHERE user_id = 'lee'`)
	do(`UPDATE portal_shares SET created_at = '` + longAgo + `'`)
	assert.ElementsMatch(t, []string{"Staffing plan", "Monday meeting"}, names(list(func(a *Asked) { a.Unopened = true })))
}
