package apprhttp

import (
	"fmt"
	"net/http"
	"unicode"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
)

// WaitingSource is the approval requests the person can decide, for the
// Inbox's Waiting on you (#2907): the pending requests the list route answers
// them, kept to those approval.MayDecide lets them decide. A request that
// names a person is theirs to open and decide whatever their portal areas, so
// this source asks for none.
func WaitingSource(cfg Config) waiting.Source {
	return waiting.From(waiting.KindApproval, func(r *http.Request, _ *access.User) ([]waiting.Entry, error) {
		if cfg.Service == nil || cfg.Actor == nil {
			return nil, nil
		}
		a := cfg.Actor(r)
		if a == nil || a.Email == "" {
			return nil, nil
		}
		actor := *a
		rs, err := cfg.Service.Every(r.Context(), actor, approval.Filter{Status: approval.StatusPending})
		if err != nil {
			return nil, fmt.Errorf("listing approval requests: %w", err)
		}
		out := make([]waiting.Entry, 0, len(rs))
		for i := range rs {
			req := rs[i]
			// What the person may decide, on a page their areas open: an
			// external person is refused every approvals route.
			if !approval.MayDecide(actor, &req) || !portalperm.Admits(r.Context(), http.MethodGet, Prefix+"/"+req.ID) {
				continue
			}
			out = append(out, waiting.Entry{
				Kind: waiting.KindApproval, ID: req.ID, Title: sentence(approval.Describe(&req)),
				AskedBy: req.RequesterEmail, Since: req.CreatedAt, Link: "/portal/approvals/" + req.ID, Record: req,
			})
		}
		return out, nil
	})
}

// sentence is a phrase with its first letter capitalized.
func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
