package epsubmit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// ErrNoEvent is a window that holds no event any more.
var ErrNoEvent = errors.New("no event")

// maxEvent is the size of an event that is shown, in characters.
const maxEvent = 64 << 10

// Event is an event as code gets it in run.event.
type Event struct {
	Event map[string]any `json:"event"`
	// Encrypted are the answers of a form that are left out here. Code gets
	// them encrypted.
	Encrypted []string `json:"encrypted"`
	// TooLarge is an event whose contents are too large to show.
	TooLarge bool `json:"too_large"`
}

// LastEvent is the newest event src holds of the window that started at start
// (#3412). Only that window is read.
func (r *Reader) LastEvent(ctx context.Context, src *whsource.Source, start time.Time) (Event, error) {
	tg, err := r.Tables.TargetFor(src.Connection)
	if err != nil {
		return Event{}, &UnreachableError{Connection: src.Connection, Err: err}
	}
	day, hour, minute := whlayout.PartitionValues(start)
	rows, err := r.Query(ctx, src.Connection, fmt.Sprintf(
		`SELECT event_id, event_type, "key", received_at, length(payload) AS size, substr(payload, 1, %d) AS payload FROM %s.%s.%s WHERE "dt" = %s AND "hour" = %s AND "minute" = %s ORDER BY received_at DESC LIMIT 1`,
		maxEvent, quoteIdent(tg.Catalog), quoteIdent(tg.Schema), quoteIdent(src.TableName()), quoteText(day), quoteText(hour), quoteText(minute)))
	switch {
	case err != nil:
		return Event{}, &UnreachableError{Connection: src.Connection, Err: err}
	case len(rows) == 0:
		return Event{}, ErrNoEvent
	}
	row, out := rows[0], Event{Encrypted: []string{}}
	var payload any
	if out.TooLarge = whole(row["size"]) > maxEvent; !out.TooLarge {
		if err := json.Unmarshal([]byte(text(row["payload"])), &payload); err != nil {
			return Event{}, fmt.Errorf("reading an event of %s: %w", src.Name, err)
		}
	}
	if form, ok := payload.(map[string]any); ok && src.IsForm() {
		out.Encrypted = hideEncrypted(form)
	}
	out.Event = map[string]any{
		scriptevents.KeyID: text(row["event_id"]), scriptevents.KeyType: text(row["event_type"]), scriptevents.KeyKey: text(row["key"]),
		scriptevents.KeyReceivedAt: timeOf(row["received_at"]).UTC().Format(time.RFC3339Nano), scriptevents.KeySource: src.Name,
		scriptevents.KeyPayload: payload,
	}
	return out, nil
}

// hideEncrypted takes the encrypted answers out of a submission, and answers
// their names.
func hideEncrypted(payload map[string]any) []string {
	hidden := []string{}
	values, sensitive := epcollect.PayloadValues(payload)
	for _, name := range sensitive {
		if _, there := values[name]; there {
			values[name] = nil
			hidden = append(hidden, name)
		}
	}
	return hidden
}
