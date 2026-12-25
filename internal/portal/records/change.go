package records

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// The kinds of change that are taken back.
const (
	// KindOwn is a change by the person whose record it is.
	KindOwn = "record-own"
	// KindDecision is a decision of a review.
	KindDecision = "insight-decision"
)

var kinds = []string{KindOwn, KindDecision}

// routes are the routes that change records.
var routes = map[string]undo.Door{
	KindOwn:      undo.Route("PUT", "/api/v1/portal/memory/records/{id}"),
	KindDecision: undo.Route("POST", "/api/v1/portal/knowledge/insights/{id}/decision"),
}

// Changer changes records and keeps how each was.
type Changer struct {
	DB    *sql.DB
	Steps *undo.Steps
	Kind  string
	// May reports whether the person on ctx may still change the record.
	May func(ctx context.Context, by string, r *Record) bool
	// Undone runs after changes were taken back, with what Event names each.
	Undone func(ctx context.Context, events []string)
}

// kept is one record as it was, and the version that the change gave it.
type kept struct {
	Was     *Record `json:"was"`
	Version string  `json:"version"`
}

// Own changes a person's own records.
func Own(db *sql.DB, steps *undo.Steps) *Changer {
	c := &Changer{DB: db, Steps: steps, Kind: KindOwn, May: func(_ context.Context, by string, r *Record) bool { return by != "" && r.By == by }}
	c.Register()
	return c
}

// Event names one change of a record, for telling somebody about it and for
// taking that back.
func (r *Record) Event() string { return r.ID + "@" + r.Version() }

// Register makes the kind one that can be taken back.
func (c *Changer) Register() { c.Steps.Register(c.Kind, routes[c.Kind], c.may, c.restore) }

// Changed is what became of the records of one change.
type Changed struct {
	Applied []string
	Skipped []bulkroute.Skipped
	// Before are the changed records as they were, and After as they are.
	Before, After []*Record
	Undo          *undo.Ticket
}

// Change calls each with every one of the records, all in one transaction, and
// keeps one step that takes all of it back. each writes the record itself. A
// reason it answers leaves that record alone, and an error leaves all.
func (c *Changer) Change(ctx context.Context, by string, ids []string, each func(ctx context.Context, db sharedtx.DB, r *Record) (reason string, err error)) (*Changed, error) {
	out := &Changed{Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	err := sharedtx.Run(ctx, c.DB, func(ctx context.Context) error {
		db := sharedtx.Over(c.DB)
		found, err := Read(ctx, db, sq.Eq{columnID: ids}, true, true)
		if err != nil {
			return err
		}
		for _, id := range ids {
			var r *Record
			if i := slices.IndexFunc(found, func(r *Record) bool { return r.ID == id }); i >= 0 {
				r = found[i]
			}
			if err := out.one(id, r, func() (string, error) { return each(ctx, db, r) }); err != nil {
				return err
			}
		}
		return c.keep(ctx, db, by, out)
	})
	if err != nil {
		return nil, fmt.Errorf("changing records: %w", err)
	}
	return out, nil
}

// one changes a record, nil when it is not there, and keeps how it was or why
// it was left alone.
func (c *Changed) one(id string, r *Record, change func() (string, error)) error {
	if r == nil {
		c.Skipped = append(c.Skipped, bulkroute.Skipped{ID: id, Reason: bulkroute.ReasonHidden})
		return nil
	}
	was, err := r.copied()
	if err != nil {
		return err
	}
	reason, err := change()
	if err != nil {
		return err
	}
	if reason != "" {
		c.Skipped = append(c.Skipped, bulkroute.Skipped{ID: id, Reason: reason})
		return nil
	}
	c.Applied, c.Before = append(c.Applied, id), append(c.Before, was)
	return nil
}

func (r *Record) copied() (*Record, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("copying a record: %w", err)
	}
	out := &Record{}
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("copying a record: %w", err)
	}
	return out, nil
}

func (c *Changer) keep(ctx context.Context, db sharedtx.DB, by string, out *Changed) error {
	if len(out.Applied) == 0 {
		return nil
	}
	now, err := Read(ctx, db, sq.Eq{columnID: out.Applied}, true, false)
	if err != nil {
		return err
	}
	before := make([]kept, len(now))
	out.After = make([]*Record, len(now))
	for _, r := range now {
		i := slices.Index(out.Applied, r.ID)
		before[i], out.After[i] = kept{Was: out.Before[i], Version: r.Version()}, r
	}
	out.Undo, err = c.Steps.Keep(ctx, db, undo.Step{Kind: c.Kind, Subject: out.Applied[0], By: by, Before: before})
	return err
}

// may refuses a person who may change none of the records any more. The restore
// leaves the single ones they may not.
func (c *Changer) may(ctx context.Context, by, _ string, before json.RawMessage) error {
	var items []kept
	if err := json.Unmarshal(before, &items); err != nil {
		return fmt.Errorf("reading what was before: %w", err)
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.Was.ID
	}
	found, err := Read(ctx, sharedtx.Over(c.DB), sq.Eq{columnID: ids}, true, false)
	if err != nil {
		return err
	}
	if len(found) > 0 && !slices.ContainsFunc(found, func(r *Record) bool { return c.May(ctx, by, r) }) {
		return undo.ErrNotAllowed
	}
	return nil
}

// putBack writes each record as it was that nobody changed since and that the
// person may change, and answers the events that go with them.
func (c *Changer) putBack(ctx context.Context, by string, items []kept) ([]string, error) {
	byID := map[string]kept{}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		byID[it.Was.ID] = it
		ids = append(ids, it.Was.ID)
	}
	db := sharedtx.Over(c.DB)
	found, err := Read(ctx, db, sq.Eq{columnID: ids}, true, true)
	if err != nil {
		return nil, err
	}
	var back []string
	for _, r := range found {
		it := byID[r.ID]
		if it.Version != r.Version() || !c.May(ctx, by, r) {
			continue
		}
		if err := Save(ctx, db, it.Was); err != nil {
			return nil, err
		}
		back = append(back, r.Event())
	}
	return back, nil
}

// restore puts back each record that nobody changed since.
func (c *Changer) restore(ctx context.Context, by, _ string, before json.RawMessage) error {
	var items []kept
	if err := json.Unmarshal(before, &items); err != nil {
		return fmt.Errorf("reading what was before: %w", err)
	}
	var back []string
	err := sharedtx.Run(ctx, c.DB, func(ctx context.Context) (err error) {
		if back, err = c.putBack(ctx, by, items); err == nil && len(back) == 0 {
			return undo.ErrChanged
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("taking a change back: %w", err)
	}
	if c.Undone != nil {
		c.Undone(ctx, back)
	}
	return nil
}
