//go:build integration

package embeduse

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

type objects map[string]string

func (o objects) GetObject(_ context.Context, _, key string) ([]byte, string, error) {
	if body, ok := o[key]; ok {
		return []byte(body), "text/html", nil
	}
	return nil, "", errors.New("no such key")
}

func TestRealDB_TheAssetsThatShowAWebsite(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	exec := func(q string) {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, size_bytes, current_version, deleted_at) VALUES
		('a', 'u', 'u@example.com', 'a', 'text/html', 'b', 'a1', 1, 1, NULL),
		('b', 'u', 'u@example.com', 'b', 'text/jsx', 'b', 'b1', 1, 1, NULL),
		('c', 'u', 'u@example.com', 'c', 'text/csv', 'b', 'c1', 1, 1, NULL),
		('d', 'u', 'u@example.com', 'd', 'text/html', 'b', 'a1', 1, 1, NOW()),
		('e', 'u', 'u@example.com', 'e', 'text/html', 'b', 'gone', 1, 1, NULL),
		('f', 'u', 'u@example.com', 'f', 'text/html', 'b', 'a1', 9000000, 1, NULL)`)
	files := objects{
		"a1": `<iframe src="https://one.example.com/x"></iframe><video src="https://two.example.com/v.mp4"></video>`,
		"b1": `<iframe src="https://one.example.com/y" />`, "a2": `<p>nothing</p>`,
	}
	s := &Service{DB: db, Objects: files}

	got, err := s.Read(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, got.Unread)
	assert.Empty(t, got.Hosts)

	require.Eventually(t, func() bool {
		got, err = s.Read(ctx)
		return err == nil && got.Unread == 1
	}, 10*time.Second, 20*time.Millisecond, "opening the page has them read; the one whose file is gone stays unread")
	assert.Equal(t, Use{Hosts: []Host{{"one.example.com", 2}, {"two.example.com", 1}}, Assets: 2, Unread: 1}, got)

	exec(`UPDATE portal_assets SET current_version = 2, s3_key = 'a2' WHERE id = 'a'`)
	require.Eventually(t, func() bool {
		require.NoError(t, s.Refresh(ctx))
		got, err = s.Read(ctx)
		return err == nil && got.Assets == 1
	}, 10*time.Second, 20*time.Millisecond, "a new version is read again")
	assert.Equal(t, []Host{{"one.example.com", 1}}, got.Hosts)
}
