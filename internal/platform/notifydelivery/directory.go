package notifydelivery

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// lookupTimeout bounds what an email looks up before it is written. One that
// cannot be answered is written without it.
const lookupTimeout = 5 * time.Second

// peopleSQL names each address that has an account, an address someone added
// to their account included.
const peopleSQL = `
SELECT q.address, trim(concat_ws(' ', NULLIF(u.first_name, ''), NULLIF(u.last_name, '')))
  FROM unnest($1::text[]) AS q(address)
  LEFT JOIN user_aliases a ON a.alias = q.address
  JOIN users u ON u.email = COALESCE(a.email, q.address)`

// goneSQL lists the items that are in Trash or no longer there. A kind it
// does not know is not listed.
const goneSQL = `
SELECT q.kind, q.id FROM unnest($1::text[], $2::text[]) AS q(kind, id)
 WHERE CASE q.kind
       WHEN 'asset' THEN NOT EXISTS (SELECT 1 FROM portal_assets i WHERE i.id = q.id AND i.deleted_at IS NULL)
       WHEN 'collection' THEN NOT EXISTS (SELECT 1 FROM portal_collections i WHERE i.id = q.id AND i.deleted_at IS NULL)
       WHEN 'knowledge_page' THEN NOT EXISTS (SELECT 1 FROM portal_knowledge_pages i WHERE i.id = q.id AND i.deleted_at IS NULL)
       WHEN 'topic' THEN NOT EXISTS (SELECT 1 FROM portal_threads i WHERE i.id = q.id AND i.deleted_at IS NULL)
       WHEN 'resource' THEN NOT EXISTS (SELECT 1 FROM resources i WHERE i.id = q.id AND i.deleted_at IS NULL)
       ELSE FALSE END`

// Directory reads what an email says beside the notification it is about: the
// names of the people in it, and which items were deleted since (#3538). It is
// read once for an email, when it is sent.
func Directory(db *sql.DB) notifyrender.Directory {
	return notifyrender.Directory{
		People: func(addresses []string) map[string]string {
			names := map[string]string{}
			if !lookup(db, "the names of people", func(address, name string) { names[address] = name }, peopleSQL, pq.Array(addresses)) {
				return nil
			}
			return names
		},
		Gone: func(items []notification.About) []notification.About {
			kinds, ids := make([]string, 0, len(items)), make([]string, 0, len(items))
			for _, i := range items {
				kinds, ids = append(kinds, i.Kind), append(ids, i.ID)
			}
			var gone []notification.About
			lookup(db, "which items were deleted", func(kind, id string) {
				gone = append(gone, notification.About{Kind: kind, ID: id})
			}, goneSQL, pq.Array(kinds), pq.Array(ids))
			return gone
		},
	}
}

// lookup reads pairs of texts, reporting whether all of them were read. The
// worker sends an email in the background, so nobody's request is behind it.
func lookup(db *sql.DB, what string, each func(a, b string), query string, args ...any) bool {
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	err := func() error {
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("asking: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var a, b string
			if err := rows.Scan(&a, &b); err != nil {
				return fmt.Errorf("reading a row: %w", err)
			}
			each(a, b)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("reading the rows: %w", err)
		}
		return nil
	}()
	if err != nil {
		slog.WarnContext(ctx, "notification: an email is written without "+what, logKeyError, logsan.SanitizeForLog(err.Error()))
	}
	return err == nil
}
