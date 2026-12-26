//go:build integration

package notifydelivery

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestDirectory_RealDB: an email names the people who have an account and a
// name, by any of their addresses, and knows which items were deleted since
// (#3538).
func TestDirectory_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, q := range []string{
		`INSERT INTO users (email, first_name, last_name) VALUES ('lena@example.com', 'Lena', 'Fischer'), ('sam@example.com', '', '')`,
		`INSERT INTO user_aliases (alias, email, added_by) VALUES ('l.fischer@example.org', 'lena@example.com', 'lena@example.com')`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, deleted_at) VALUES
			('here', 'u', 'lena@example.com', 'Here', 'text/html', 'b', 'k1', NULL),
			('trashed', 'u', 'lena@example.com', 'Gone', 'text/html', 'b', 'k2', NOW())`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1', 'u', 'lena@example.com', 'Reports')`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err)
	}
	d := directory(db)
	assert.Equal(t, map[string]string{"lena@example.com": "Lena Fischer", "l.fischer@example.org": "Lena Fischer", "sam@example.com": ""},
		d.People([]string{"lena@example.com", "l.fischer@example.org", "sam@example.com", "nobody@example.com"}), "an account without a name is known, a stranger is left out")
	assert.ElementsMatch(t, []notification.About{{Kind: "asset", ID: "trashed"}, {Kind: "collection", ID: "never"}, {Kind: "resource", ID: "r1"}, {Kind: "knowledge_page", ID: "k1"}},
		d.Gone([]notification.About{
			{Kind: "asset", ID: "here"},
			{Kind: "asset", ID: "trashed"},
			{Kind: "collection", ID: "c1"},
			{Kind: "collection", ID: "never"},
			{Kind: "resource", ID: "r1"},
			{Kind: "knowledge_page", ID: "k1"},
			{Kind: "prompt", ID: "not a uuid"},
			{Kind: "site", ID: "s1"},
		}), "a kind that is not looked up is never called deleted")

	require.NoError(t, db.Close())
	assert.Nil(t, d.People([]string{"lena@example.com"}))
	assert.Empty(t, d.Gone([]notification.About{{Kind: "asset", ID: "trashed"}}))
}
