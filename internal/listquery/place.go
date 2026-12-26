package listquery

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// Place is where one item stands in a list, for "3 of 62", previous and next
// on the item's own page.
type Place struct {
	Previous string `json:"previous,omitempty" example:"411"`
	Next     string `json:"next,omitempty" example:"397"`
	// Position is from 1, and 0 when the list does not hold the item.
	Position int `json:"position" example:"3"`
	Total    int `json:"total" example:"62"`
}

// maxPlaced is how far into a list the place of an item is looked for: the
// whole list up to there is put in order for one answer.
const maxPlaced = 5000

// Place finds an item in the list the request asks for, in its order. id is
// the item's column, as text. An item further down than maxPlaced has no
// position.
func (l SQL) Place(ctx context.Context, db *sql.DB, req Request, id, item string) (Place, error) {
	req.Page, req.PerPage = 1, maxPlaced
	list, err := l.Rows(req, "("+id+")::text AS id")
	if err != nil {
		return Place{}, err
	}
	rows, err := list.RunWith(db).QueryContext(ctx)
	if err != nil {
		return Place{}, fmt.Errorf("finding the place in the list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			return Place{}, fmt.Errorf("finding the place in the list: %w", err)
		}
		ids = append(ids, one)
	}
	if err := rows.Err(); err != nil {
		return Place{}, fmt.Errorf("finding the place in the list: %w", err)
	}
	return PlaceOf(ids, item), nil
}

// PlaceOf is an item's place among the ids of a list in its order.
func PlaceOf(ids []string, item string) Place {
	out := Place{Total: len(ids)}
	i := slices.Index(ids, item)
	if i < 0 {
		return out
	}
	out.Position = i + 1
	if before := ids[:i]; len(before) > 0 {
		out.Previous = before[len(before)-1]
	}
	if after := ids[i+1:]; len(after) > 0 {
		out.Next = after[0]
	}
	return out
}
