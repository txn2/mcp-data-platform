package bulkroute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Back is how one item's change is taken back: the calls that put it back, and
// what the item is now that it is changed. An item that is something else by
// then was changed since, and is left alone.
type Back struct {
	ID    string `json:"id"`
	Calls []Call `json:"calls"`
	Now   string `json:"now,omitempty"`
}

// Undoer takes a bulk action back, item by item, through the routes that carry
// out one change, as whoever asks.
type Undoer struct {
	Steps *undo.Steps
	DB    undo.Execer
	// Kind names the steps, and Path is the route that makes them with a POST.
	Kind, Path string
	// Routes serves the calls.
	Routes http.Handler
	// Now reads what each item is, in the words Back.Now was written in.
	Now func(ctx context.Context, ids []string) (map[string]string, error)
}

// Register makes the kind one that can be taken back.
func (u Undoer) Register() {
	u.Steps.Register(u.Kind, undo.Route(http.MethodPost, u.Path), eachAsks, u.restore)
}

// eachAsks is who may take a bulk change back: whoever asks by a request. The
// restore sends it to each item's own route, which lets them or not.
func eachAsks(ctx context.Context, _, _ string, _ json.RawMessage) error {
	if _, ok := undo.Request(ctx); !ok {
		return undo.ErrNotAllowed
	}
	return nil
}

// Keep stores how the items are put back and answers the ticket, nil when
// there is nothing to put back. The change is made by then, so a step that
// cannot be kept leaves it standing without an undo.
func (u Undoer) Keep(ctx context.Context, by string, items []Back) *undo.Ticket {
	if len(items) == 0 {
		return nil
	}
	ids := idsOf(items)
	now, err := u.Now(ctx, ids)
	if err == nil {
		for i := range items {
			items[i].Now = now[items[i].ID]
		}
		var t *undo.Ticket
		if t, err = u.Steps.Keep(ctx, u.DB, undo.Step{Kind: u.Kind, Subject: ids[0], By: by, Before: items}); err == nil {
			return t
		}
	}
	slog.WarnContext(ctx, "a bulk change cannot be undone", "kind", u.Kind, "error", logsan.SanitizeForLog(err.Error()))
	return nil
}

func idsOf(items []Back) []string {
	ids := make([]string, len(items))
	for i, b := range items {
		ids[i] = b.ID
	}
	return ids
}

func (u Undoer) restore(ctx context.Context, _, _ string, before json.RawMessage) error {
	r, ok := undo.Request(ctx)
	if !ok {
		return errors.New("a bulk change is taken back by a request")
	}
	var items []Back
	if err := json.Unmarshal(before, &items); err != nil {
		return fmt.Errorf("reading what was before: %w", err)
	}
	now, err := u.Now(ctx, idsOf(items))
	if err != nil {
		return err
	}
	asked := unchanged(items, now)
	shut, kept, again := sorted(asked, takeBack(r, u.Routes, asked))
	left := len(items) - len(asked) + shut + kept
	switch {
	case shut > 0 && shut == len(asked):
		return undo.ErrNotAllowed // nothing changed, and they may be let in again
	case len(again) > 0:
		return u.unfinished(ctx, again, left)
	case left == len(items):
		return undo.ErrChanged
	case left > 0:
		return &undo.PartError{Left: left}
	}
	return nil
}

// unchanged is the items that are now what they were after the bulk change.
func unchanged(items []Back, now map[string]string) []*Back {
	out := make([]*Back, 0, len(items))
	for i := range items {
		if now[items[i].ID] == items[i].Now {
			out = append(out, &items[i])
		}
	}
	return out
}

// sorted is how many items are closed to whoever asks, how many were refused,
// and the ones that failed.
func sorted(items []*Back, became []outcome) (shut, kept int, again []Back) {
	for i, how := range became {
		switch how {
		case closed:
			shut++
		case refused:
			kept++
		case failed:
			again = append(again, *items[i])
		}
	}
	return shut, kept, again
}

// unfinished is the answer when items failed for a reason that passes. The
// step stays, for those items and the calls they still need.
func (u Undoer) unfinished(ctx context.Context, again []Back, left int) error {
	if now, err := u.Now(ctx, idsOf(again)); err == nil {
		for i := range again {
			again[i].Now = now[again[i].ID]
		}
	}
	return &undo.PartError{Left: left + len(again), Again: true, Rest: again}
}

// outcome is what became of one item that was to be put back.
type outcome int

const (
	putBack outcome = iota
	// refused is for an item its own route did not let go back.
	refused
	// closed is for an item that is as it was, and that whoever asks may not
	// open or change any more.
	closed
	// failed is for an item whose route had a fault, which can pass.
	failed
)

// shutBy reports whether a route that answers status keeps whoever asks out. One
// that finds nothing does, when the item is known to be there as it was.
func (b *Back) shutBy(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusNotFound && b.Now != ""
}

// takeBack puts items back at the same time, the calls of each in their order.
// Those that were made are taken off an item that failed.
func takeBack(r *http.Request, routes http.Handler, items []*Back) []outcome {
	out := make([]outcome, len(items))
	var wg sync.WaitGroup
	free := make(chan struct{}, workers)
	for i, b := range items {
		free <- struct{}{}
		wg.Go(func() {
			defer func() { <-free }()
			for first := true; len(b.Calls) > 0 && out[i] == putBack; first = false {
				status, answer := serve(r, routes, b.Calls[0])
				switch {
				case status >= http.StatusInternalServerError:
					out[i] = failed
				case first && b.shutBy(status):
					out[i] = closed
				case Reason(status, answer) != "":
					out[i] = refused
				default:
					b.Calls = b.Calls[1:]
				}
			}
		})
	}
	wg.Wait()
	return out
}
