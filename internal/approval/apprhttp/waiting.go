package apprhttp

import (
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprlist"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
)

// WaitingSource is the approval requests that wait on the person by name, and
// the queues whose requests they may decide, for the Inbox's Waiting for you
// (#2907, #3600). One that waits on somebody else is in neither: the Approvals
// page lists it for whoever may decide it. A request that names a person is
// theirs to open and decide whatever their portal areas, so this source asks
// for none.
func WaitingSource(cfg Config) waiting.Source {
	return waiting.From(waiting.KindApproval, func(r *http.Request, _ *access.User, most int) (waiting.Found, error) {
		if cfg.Service == nil || cfg.Actor == nil || cfg.Lists == nil {
			return waiting.Found{}, nil
		}
		a := cfg.Actor(r)
		if a == nil || a.Email == "" {
			return waiting.Found{}, nil
		}
		actor := *a
		// What the person may decide, on a page their areas open: an external
		// person is refused every approvals route.
		if !portalperm.Admits(r.Context(), http.MethodGet, Prefix+"/{id}") {
			return waiting.Found{}, nil
		}
		found, err := cfg.waits(r.Context(), actor, most)
		if err != nil {
			return waiting.Found{}, fmt.Errorf("listing approval requests: %w", err)
		}
		out := waiting.Found{Entries: entries(found.Pages), Total: found.Total}
		for _, q := range found.Queues {
			out.Queues = append(out.Queues, waiting.Queue{Name: q.Name, Total: q.Total, Entries: entries(q.Pages)})
		}
		return out, nil
	})
}

// entries are requests as the Inbox lists them.
func entries(pages []apprlist.Page) []waiting.Entry {
	out := make([]waiting.Entry, 0, len(pages))
	for i := range pages {
		p := &pages[i]
		out = append(out, waiting.Entry{
			Kind: waiting.KindApproval, ID: p.ID, Title: p.Asks, AskedBy: p.RequestedBy, Since: p.CreatedAt, Link: "/portal/approvals/" + p.ID,
			WaitsOn: p.WaitsOn, Record: WaitingRecord{Request: *p.Request, Asks: p.Asks, Type: p.Type, Facts: p.Facts, Words: p.Words},
		})
	}
	return out
}

// WaitingRecord is a request as the Inbox shows it (#3306): the record its own
// route answers, with what is asked and what a yes and a no do.
type WaitingRecord struct {
	approval.Request
	Asks  string         `json:"asks"`
	Type  string         `json:"type"`
	Facts apprlist.Facts `json:"facts"`
	Words apprlist.Words `json:"words"`
}
