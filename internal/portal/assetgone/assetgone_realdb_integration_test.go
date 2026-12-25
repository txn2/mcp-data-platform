//go:build integration

package assetgone

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

type sent map[string]notification.Payload

func (s sent) Notify(_ context.Context, to, category string, p notification.Payload) (bool, error) {
	s[to+" "+category] = p
	return true, nil
}

func TestRealDB_TellsTheOwnersOnce(t *testing.T) {
	db := testdb.New(t)
	run := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(context.Background(), q, args...)
		require.NoError(t, err)
	}
	for id, by := range map[string]string{"logo": "ann", "font": "ann", "old": "ann", "fresh": "ann", "report": "bob", "own": "ann", "binned": "kim"} {
		run(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, size_bytes) VALUES ($1, $2, $3, 'The ' || $1, 'text/html', 'b', $1, 1)`, id, "sub-"+by, by+"@example.com")
	}
	run(`INSERT INTO portal_asset_links (from_asset_id, to_asset_id) VALUES ('report', 'logo'), ('own', 'logo'), ('binned', 'logo'), ('report', 'old'), ('report', 'fresh')`)
	run(`INSERT INTO portal_asset_refs (asset_id, target_kind, target_id, uri, ref_token) VALUES ('report', 'asset', 'logo', 'u', 't1'), ('report', 'asset', 'font', 'u2', 't2')`)
	run(`UPDATE portal_assets SET deleted_by = 'ann@example.com', deleted_at = NOW() - INTERVAL '20 minutes' WHERE id IN ('logo', 'font', 'binned')`)
	run(`UPDATE portal_assets SET deleted_by = 'ann@example.com', deleted_at = NOW() - INTERVAL '5 days' WHERE id = 'old'`)
	run(`UPDATE portal_assets SET deleted_by = 'ann@example.com', deleted_at = NOW() WHERE id = 'fresh'`)

	got := sent{}
	teller := &Teller{DB: db, Notifier: got, BaseURL: "https://data.example.com/", CanOpen: func(_ context.Context, id, _ string) bool { return id == "logo" }}
	require.NoError(t, teller.Pass(context.Background()))
	require.Len(t, got, 1, "not the person who deleted it, nor the owner of an asset in Trash")
	p := got["bob@example.com "+notification.CategoryMessage]
	assert.Equal(t, `An asset, which your asset "The report" uses, was moved to Trash by ann@example.com. `+
		`"The logo", which your asset "The report" uses, was moved to Trash by ann@example.com. It can be restored for a while; ask for it if you need it.`, p.Message)
	assert.Equal(t, "https://data.example.com/portal/assets/report", p.Link)

	clear(got)
	require.NoError(t, teller.Pass(context.Background()))
	assert.Empty(t, got, "each deletion is told once")
	run(`UPDATE portal_assets SET deleted_at = NOW() - INTERVAL '16 minutes', users_told_at = NOW() - INTERVAL '1 hour' WHERE id = 'logo'`)
	require.NoError(t, teller.Pass(context.Background()))
	assert.Len(t, got, 1, "restored and deleted again")
}
