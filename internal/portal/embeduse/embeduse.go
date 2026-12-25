// Package embeduse keeps which websites each asset shows content of (#3518):
// the players and media files its current version names, so an administrator
// who takes a website off the embed hosts sees how many assets it leaves with
// an empty place.
//
// The page that shows the figures is their only reader, so nothing runs until
// somebody opens it: Refresh then reads the assets saved since the last time.
// An address a script puts together while the asset is open is not seen.
package embeduse

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const (
	lockKey = 3518_000_001
	// batch is how many assets one statement claims, atOnce how many of them
	// are read at a time.
	batch  = 100
	atOnce = 8
	// passLimit bounds a pass. What it did not reach the next one reads.
	passLimit = 10 * time.Minute
)

// readable is the assets that can show a website, pages and components, up to
// 8 MiB: a page longer than that is data.
const readable = `a.deleted_at IS NULL AND (a.content_type LIKE 'text/html%' OR a.content_type LIKE '%jsx%') AND a.size_bytes <= 8388608`

// element is an element that shows content of its src. The text between them
// has no "<", so a src further down the page is not taken for its own.
var element = regexp.MustCompile(`(?i)<(?:iframe|video|audio|source)\b[^<]{0,900}?\ssrc\s*=\s*["']?(?:https:)?//([a-z0-9.-]+(?::[0-9]{1,5})?)`)

// Hosts are the websites content names, in order, each once.
func Hosts(content []byte) []string {
	found := element.FindAllSubmatch(content, -1)
	out := make([]string, 0, len(found))
	for _, m := range found {
		out = append(out, strings.TrimSuffix(strings.ToLower(string(m[1])), ":443"))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Objects reads a stored object.
type Objects interface {
	GetObject(ctx context.Context, bucket, key string) ([]byte, string, error)
}

// Service reads the assets and answers the figures.
type Service struct {
	DB      *sql.DB
	Objects Objects
}

// Use is what the assets show now.
type Use struct {
	Hosts []Host `json:"hosts"`
	// Assets is how many assets show at least one website.
	Assets int `json:"assets" example:"15"`
	// Unread is how many assets are still to be looked at: ask again.
	Unread int `json:"unread" example:"0"`
}

// Host is one website and how many assets show it.
type Host struct {
	Host   string `json:"host" example:"www.youtube-nocookie.com"`
	Assets int    `json:"assets" example:"12"`
}

// Read answers the figures as they are, and has the assets saved since read
// in the background.
func (s *Service) Read(ctx context.Context) (Use, error) {
	out := Use{Hosts: []Host{}}
	err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE cardinality(e.hosts) > 0), COUNT(*) FILTER (WHERE e.version IS DISTINCT FROM a.current_version)
		  FROM portal_assets a LEFT JOIN portal_asset_embeds e ON e.asset_id = a.id WHERE `+readable).Scan(&out.Assets, &out.Unread)
	if err != nil {
		return Use{}, fmt.Errorf("counting the assets that show websites: %w", err)
	}
	if out.Unread > 0 {
		go s.catchUp(context.WithoutCancel(ctx))
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT h, COUNT(*) FROM portal_asset_embeds e JOIN portal_assets a ON a.id = e.asset_id, unnest(e.hosts) h
		 WHERE `+readable+` GROUP BY h ORDER BY 2 DESC, 1 LIMIT 500`)
	if err != nil {
		return Use{}, fmt.Errorf("counting the websites assets show: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var h Host
		if err := rows.Scan(&h.Host, &h.Assets); err != nil {
			return Use{}, fmt.Errorf("reading a website assets show: %w", err)
		}
		out.Hosts = append(out.Hosts, h)
	}
	if err := rows.Err(); err != nil {
		return Use{}, fmt.Errorf("counting the websites assets show: %w", err)
	}
	return out, nil
}

func (s *Service) catchUp(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, passLimit)
	defer cancel()
	if err := s.Refresh(ctx); err != nil {
		slog.Warn("embed hosts: reading the assets stopped", "error", logsan.SanitizeForLog(err.Error()))
	}
}

// Refresh reads every asset saved since it was last read. One pass runs at a
// time in the deployment; another returns at once.
func (s *Service) Refresh(ctx context.Context) error {
	release, got, err := advisorylock.Try(ctx, s.DB, advisorylock.ID(lockKey))
	if err != nil {
		return fmt.Errorf("the lock of the embed hosts: %w", err)
	}
	if !got {
		return nil
	}
	defer release()
	after := ""
	for {
		found, err := s.unread(ctx, after)
		if err != nil || len(found) == 0 {
			return err
		}
		after = found[len(found)-1].id
		g, gctx := errgroup.WithContext(ctx)
		g.SetLimit(atOnce)
		for _, a := range found {
			g.Go(func() error { return s.look(gctx, a) })
		}
		if err := g.Wait(); err != nil {
			return fmt.Errorf("reading the assets: %w", err)
		}
	}
}

type asset struct {
	id, bucket, key string
	version         int
}

func (s *Service) unread(ctx context.Context, after string) ([]asset, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT a.id, a.s3_bucket, a.s3_key, a.current_version FROM portal_assets a LEFT JOIN portal_asset_embeds e ON e.asset_id = a.id
		 WHERE a.id > $1 AND e.version IS DISTINCT FROM a.current_version AND `+readable+` ORDER BY a.id LIMIT $2`, after, batch)
	if err != nil {
		return nil, fmt.Errorf("finding the assets to read: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []asset{}
	for rows.Next() {
		var a asset
		if err := rows.Scan(&a.id, &a.bucket, &a.key, &a.version); err != nil {
			return nil, fmt.Errorf("reading an asset's row: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finding the assets to read: %w", err)
	}
	return out, nil
}

// look reads one asset. One whose file cannot be read stays unread and stops
// no other.
func (s *Service) look(ctx context.Context, a asset) error {
	content, _, err := s.Objects.GetObject(ctx, a.bucket, a.key)
	if err != nil {
		slog.Debug("embed hosts: an asset could not be read", "asset", logsan.SanitizeForLog(a.id), "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	// The asset may be gone by now.
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO portal_asset_embeds (asset_id, version, hosts) SELECT id, $2, $3 FROM portal_assets WHERE id = $1
		ON CONFLICT (asset_id) DO UPDATE SET version = EXCLUDED.version, hosts = EXCLUDED.hosts`, a.id, a.version, pq.Array(Hosts(content)))
	if err != nil {
		return fmt.Errorf("keeping the websites of an asset: %w", err)
	}
	return nil
}
