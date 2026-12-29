package assetlist

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
)

// CollectionName is a collection as search finds it by name (#3588).
type CollectionName struct {
	ID, Name, Description, OwnerEmail string
	UpdatedAt                         time.Time
}

// CollectionNames is every collection the caller can open, by the rule of the
// list of collections.
func (s *Store) CollectionNames(ctx context.Context, c Caller) ([]CollectionName, error) {
	return rowsOf(ctx, s.DB, c.collectionNames(), func(rows *sql.Rows, n *CollectionName) error {
		return rows.Scan(&n.ID, &n.Name, &n.Description, &n.OwnerEmail, &n.UpdatedAt)
	})
}

func (c Caller) collectionNames() sq.SelectBuilder {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("id", "name", "COALESCE(description, '')", "COALESCE(owner_email, '')", "updated_at").
		From("portal_collections").Where(c.collections())
}

// OpenedIn is the ids of the assets of a collection that the caller can open,
// in its order. The caller has been let into the collection.
func (s *Store) OpenedIn(ctx context.Context, c Caller, collection string) ([]string, error) {
	return rowsOf(ctx, s.DB, c.openedIn(collection), func(rows *sql.Rows, id *string) error { return rows.Scan(id) })
}

func (c Caller) openedIn(collection string) sq.SelectBuilder {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("ci.asset_id").
		From("portal_collection_sections cs").Join("portal_collection_items ci ON ci.section_id = cs.id").
		JoinClause(sq.Expr("JOIN portal_assets ON portal_assets.id = ci.asset_id AND ?", c.opened())).
		Where(sq.Eq{"cs.collection_id": collection}).OrderBy("cs.position", "ci.position")
}

func rowsOf[T any](ctx context.Context, db *sql.DB, q sq.SelectBuilder, scan func(*sql.Rows, *T) error) ([]T, error) {
	text, args, err := q.ToSql()
	if err != nil {
		return nil, wrappedCollections(err)
	}
	rows, err := db.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, wrappedCollections(err)
	}
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		var one T
		if err := scan(rows, &one); err != nil {
			return nil, fmt.Errorf("reading a collection: %w", err)
		}
		out = append(out, one)
	}
	return out, wrappedCollections(rows.Err())
}
