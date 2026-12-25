// Package assetgone tells the owners of assets that use an asset when that
// asset was moved to Trash (#3364).
package assetgone

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const (
	every = time.Minute
	// grace is how long a deletion can be taken back before anyone is told,
	// and span how old one may be, so that an upgrade tells nobody of what was
	// in Trash long before.
	grace = "15 minutes"
	span  = "1 day"
	batch = 100
	// named bounds the assets one message names.
	named = 5
)

// Notifier queues one message.
type Notifier interface {
	Notify(ctx context.Context, recipient, category string, p notification.Payload) (bool, error)
}

// Teller sends the messages.
type Teller struct {
	DB       *sql.DB
	Notifier Notifier
	// CanOpen reports whether the person could open the asset before it was
	// deleted. Its name is told to nobody else.
	CanOpen func(ctx context.Context, assetID, email string) bool
	BaseURL string
}

// Run tells people until ctx ends.
func (t *Teller) Run(ctx context.Context) {
	bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameAssetsGone, Every: every, Body: t.Pass})
}

// link is one asset that uses a deleted one.
type link struct{ goneID, gone, by, id, name, owner string }

// claimSQL marks each deletion told as it reads it, so that one replica sends.
const claimSQL = `WITH due AS (
	UPDATE portal_assets SET users_told_at = NOW() WHERE id IN (
		SELECT id FROM portal_assets WHERE deleted_at < NOW() - INTERVAL '` + grace + `' AND deleted_at > NOW() - INTERVAL '` + span + `'
			AND (users_told_at IS NULL OR users_told_at < deleted_at)
		ORDER BY deleted_at LIMIT $1 FOR UPDATE SKIP LOCKED)
	RETURNING id, name, deleted_by)
SELECT DISTINCT due.id, due.name, due.deleted_by, a.id, a.name, LOWER(a.owner_email)
	FROM due
	JOIN (SELECT to_asset_id AS used, from_asset_id AS id FROM portal_asset_links
		UNION SELECT target_id, asset_id FROM portal_asset_refs WHERE target_kind = 'asset') l ON l.used = due.id
	JOIN portal_assets a ON a.id = l.id AND a.deleted_at IS NULL
	WHERE a.owner_email <> '' AND LOWER(a.owner_email) <> LOWER(due.deleted_by)
	ORDER BY LOWER(a.owner_email), due.name, due.id, a.name, a.id`

// Pass tells the owners of what was deleted since the last pass, each once.
func (t *Teller) Pass(ctx context.Context) error {
	links, err := t.claim(ctx)
	if err != nil {
		return err
	}
	for from := 0; from < len(links); {
		to := from
		for to < len(links) && links[to].owner == links[from].owner {
			to++
		}
		t.tell(ctx, links[from:to])
		from = to
	}
	return nil
}

func (t *Teller) claim(ctx context.Context) ([]link, error) {
	rows, err := t.DB.QueryContext(ctx, claimSQL, batch)
	if err != nil {
		return nil, fmt.Errorf("reading the deleted assets in use: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []link
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.goneID, &l.gone, &l.by, &l.id, &l.name, &l.owner); err != nil {
			return nil, fmt.Errorf("reading the deleted assets in use: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the deleted assets in use: %w", err)
	}
	return out, nil
}

// tell sends one owner one message about every asset theirs use.
func (t *Teller) tell(ctx context.Context, links []link) {
	owner, first := links[0].owner, links[0]
	lines := make([]string, 0, named+1)
	for i, l := range links {
		if i == named {
			lines = append(lines, fmt.Sprintf("And %d more.", len(links)-named))
			break
		}
		gone := "An asset"
		if t.CanOpen(ctx, l.goneID, owner) {
			gone = fmt.Sprintf("%q", l.gone)
		}
		lines = append(lines, fmt.Sprintf("%s, which your asset %q uses, was moved to Trash by %s.", gone, l.name, cmp.Or(l.by, "its owner")))
	}
	p := notification.Payload{
		Kind: notification.KindAssetGone, ItemID: first.id, ItemTitle: first.name,
		Message: strings.Join(lines, " ") + " It can be restored for a while; ask for it if you need it.",
	}
	if t.BaseURL != "" {
		p.Link = strings.TrimRight(t.BaseURL, "/") + "/portal/assets/" + first.id
	}
	if _, err := t.Notifier.Notify(ctx, owner, notification.CategoryMessage, p); err != nil {
		slog.Warn("a message about a deleted asset was not queued",
			"asset", logsan.SanitizeForLog(first.id), "error", logsan.SanitizeForLog(err.Error()))
	}
}
