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

// WaitingSource is the approval requests the person can decide, for the
// Inbox's Waiting on you (#2907): what the first part of the Approvals page
// lists. A request that names a person is theirs to open and decide whatever
// their portal areas, so this source asks for none.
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
		pages, total, err := cfg.waits(r.Context(), actor, most)
		if err != nil {
			return waiting.Found{}, fmt.Errorf("listing approval requests: %w", err)
		}
		out := make([]waiting.Entry, 0, len(pages))
		for i := range pages {
			p := &pages[i]
			out = append(out, waiting.Entry{
				Kind: waiting.KindApproval, ID: p.ID, Title: p.Asks, AskedBy: p.RequestedBy, Since: p.CreatedAt, Link: "/portal/approvals/" + p.ID,
				Record: WaitingRecord{Request: *p.Request, Asks: p.Asks, Type: p.Type, Facts: p.Facts, Words: p.Words},
			})
		}
		return waiting.Found{Entries: out, Total: total}, nil
	})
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
