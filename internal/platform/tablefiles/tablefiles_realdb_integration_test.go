//go:build integration

package tablefiles

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestFind_AnswersOnlyFilesTheCallerMayChange: a colleague's file is not
// there, one shared to edit is, and one of another kind says why it is no
// table.
func TestFind_AnswersOnlyFilesTheCallerMayChange_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, current_version)
		 VALUES ('ast_1', 'b', 'bob@example.com', 'Answers', '', 'application/x-ndjson', 'assets', 'a/ast_1/v2/answers.jsonl', 2)`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uploader_sub, uploader_email, uri) VALUES
		 ('res_1', 'global', NULL, 'lists', 'stores.csv', 'Store list', 'Every store', 'text/csv', 10, 'r/res_1/v3/stores.csv', 'a', 'alice@example.com', 'mcp://r/1'),
		 ('res_bob', 'user', 'bob', 'x', 'bob.csv', 'Bobs list', '', 'text/csv', 1, 'r/b/bob.csv', 'bob', 'bob@example.com', 'mcp://r/2'),
		 ('res_doc', 'user', 'u', 'x', 'my list.pdf', 'My list', '', 'application/pdf', 1, 'r/d/l.pdf', 'u', 'alice@example.com', 'mcp://r/3')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	names := func(p Picker, email, words string) map[string]string {
		got, err := p.Find(ctx, tableregister.Caller{UserID: "u", Email: email, Persona: "analyst"}, words)
		require.NoError(t, err)
		out := map[string]string{}
		for _, f := range got.Items {
			out[f.ID] = f.Reason
		}
		return out
	}
	alone := Picker{DB: db}
	assert.Equal(t, map[string]string{"res_1": "", "res_doc": notTabular}, names(alone, "alice@example.com", "list"))
	assert.Empty(t, names(alone, "carol@example.com", "bob"))
	assert.Contains(t, names(alone, "bob@example.com", ""), "ast_1", "an asset of one's own")
	assert.NotContains(t, names(alone, "alice@example.com", ""), "ast_1")
	shared := Picker{DB: db, Shared: func(context.Context, tableregister.Caller) (map[string]string, error) {
		return map[string]string{"res_bob": "editor"}, nil
	}}
	assert.Contains(t, names(shared, "alice@example.com", "bob"), "res_bob")
	viewer := Picker{DB: db, Shared: func(context.Context, tableregister.Caller) (map[string]string, error) {
		return map[string]string{"res_bob": "viewer"}, nil
	}}
	assert.NotContains(t, names(viewer, "alice@example.com", "bob"), "res_bob")
	got, err := alone.Find(ctx, tableregister.Caller{Email: "sam@example.com", IsAdmin: true}, "")
	require.NoError(t, err)
	assert.Len(t, got.Items, 4)
	assert.Equal(t, "res_doc", got.Items[3].ID, "what can be a table comes first")
}

// TestMarkOpen_RealDB: a file opens to those its own page opens to, a webhook
// to administrators, and a deleted file to nobody.
func TestMarkOpen_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, current_version) VALUES
		 ('ast_own', 'x', 'alice@example.com', 'Own', '', 'text/csv', 'assets', 'a/1.csv', 1),
		 ('ast_shared', 'b', 'bob@example.com', 'Shared', '', 'text/csv', 'assets', 'a/2.csv', 1),
		 ('ast_bob', 'b', 'bob@example.com', 'Not shared', '', 'text/csv', 'assets', 'a/3.csv', 1)`,
		`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email) VALUES ('s1', 'ast_shared', 't1', 'bob@example.com', 'alice@example.com')`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uploader_sub, uploader_email, uri) VALUES
		 ('res_all', 'global', NULL, 'lists', 'stores.csv', 'Store list', '', 'text/csv', 10, 'r/1.csv', 'a', 'bob@example.com', 'mcp://r/1'),
		 ('res_finance', 'persona', 'finance', 'x', 'f.csv', 'Finance', '', 'text/csv', 1, 'r/2.csv', 'bob', 'bob@example.com', 'mcp://r/2'),
		 ('res_bob', 'user', 'bob', 'x', 'bob.csv', 'Bobs list', '', 'text/csv', 1, 'r/3.csv', 'bob', 'bob@example.com', 'mcp://r/3')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	opens := func(p Picker, c tableregister.Caller) map[string]bool {
		sources := []*tablelist.Source{{Kind: tableregister.KindWebhook, ID: "hook"}, {Kind: tableregister.KindAsset, ID: "gone", Missing: true}}
		for _, id := range []string{"ast_own", "ast_shared", "ast_bob"} {
			sources = append(sources, &tablelist.Source{Kind: tableregister.KindAsset, ID: id})
		}
		for _, id := range []string{"res_all", "res_finance", "res_bob"} {
			sources = append(sources, &tablelist.Source{Kind: tableregister.KindResource, ID: id})
		}
		require.NoError(t, p.MarkOpen(ctx, c, sources))
		out := map[string]bool{}
		for _, s := range sources {
			if s.MayOpen {
				out[s.ID] = true
			}
		}
		return out
	}
	alice := tableregister.Caller{UserID: "u", Email: "alice@example.com", Persona: "analyst"}
	assert.Equal(t, map[string]bool{"ast_own": true, "ast_shared": true, "res_all": true}, opens(Picker{DB: db}, alice))
	shared := Picker{DB: db, Shared: func(context.Context, tableregister.Caller) (map[string]string, error) {
		return map[string]string{"res_bob": "viewer"}, nil
	}}
	assert.True(t, opens(shared, alice)["res_bob"], "a shared resource")
	assert.Equal(t, map[string]bool{"res_all": true}, opens(Picker{DB: db}, tableregister.Caller{}), "a caller without an address")
	assert.Equal(t, map[string]bool{"hook": true, "ast_own": true, "ast_shared": true, "ast_bob": true, "res_all": true, "res_finance": true, "res_bob": true},
		opens(Picker{DB: db}, tableregister.Caller{Email: "sam@example.com", IsAdmin: true}))
}
