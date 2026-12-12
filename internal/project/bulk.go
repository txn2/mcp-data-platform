package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// MaxBulkItems is the most items one link or unlink call names (#3002).
const MaxBulkItems = 200

// LinkItem is one item a bulk link or unlink names: its kind and the item
// in any form the kind takes (Lookup).
type LinkItem struct {
	Kind string `json:"kind"`
	Item string `json:"item"`
}

// SkippedItem is an item a bulk call did not apply, and why.
type SkippedItem struct {
	LinkItem
	Reason string `json:"reason"`
}

// BulkResult is what one bulk link or unlink did: each item applied, by
// the id it is linked under, and each skipped with its reason, the shape
// manage_asset answers for asset_ids.
type BulkResult struct {
	Requested int           `json:"requested"`
	Applied   []LinkItem    `json:"applied"`
	Skipped   []SkippedItem `json:"skipped"`
}

// Lookup names an item by its id from the other forms its kind takes
// (#3002): an automation by its script's name or plexara:script:<id>
// reference. An Items that implements it is asked before an item is
// opened; a refusal it returns is the caller's to read.
type Lookup interface {
	LookupID(ctx context.Context, actor Actor, kind, item string) (string, error)
}

// LinkMany links (or, with unlink, unlinks) each item, each checked and
// applied as its own call would be. The whole call is refused when it
// names nothing or more than MaxBulkItems, or the actor may not change the
// project's links; an item that is refused is skipped with the reason and
// the others are applied.
func (s *Service) LinkMany(ctx context.Context, actor Actor, id string, items []LinkItem, unlink bool) (*BulkResult, error) {
	if len(items) == 0 {
		return nil, refused("items names no item")
	}
	if len(items) > MaxBulkItems {
		return nil, refused(fmt.Sprintf("items names %d items; one call takes at most %d", len(items), MaxBulkItems))
	}
	what := "linking an item"
	if unlink {
		what = "unlinking an item"
	}
	if _, err := s.need(ctx, actor, id, RoleMember, what); err != nil {
		return nil, err
	}
	out := &BulkResult{Requested: len(items), Applied: []LinkItem{}, Skipped: []SkippedItem{}}
	for _, it := range items {
		var (
			applied string
			err     error
		)
		if unlink {
			applied, err = s.unlinkOne(ctx, actor, id, it.Kind, it.Item)
		} else {
			applied, err = s.linkOne(ctx, actor, id, it.Kind, it.Item)
		}
		if err != nil {
			out.Skipped = append(out.Skipped, SkippedItem{LinkItem: it, Reason: reasonOf(err)})
			continue
		}
		out.Applied = append(out.Applied, LinkItem{Kind: it.Kind, Item: applied})
	}
	return out, nil
}

// reasonOf is why one item of a bulk call was skipped.
func reasonOf(err error) string {
	if r, ok := errors.AsType[*RefusedError](err); ok {
		return r.Msg
	}
	if errors.Is(err, ErrNotAllowed) {
		return err.Error()
	}
	return "could not be saved: " + err.Error()
}

// itemID is the id an item is linked under: the item itself, or what the
// kind's Lookup names it by.
func (s *Service) itemID(ctx context.Context, actor Actor, kind, item string) (string, error) {
	item = strings.TrimSpace(item)
	if l, ok := s.Items.(Lookup); ok && item != "" {
		return l.LookupID(ctx, actor, kind, item) //nolint:wrapcheck // the lookup's refusal is the caller's to read
	}
	return item, nil
}
