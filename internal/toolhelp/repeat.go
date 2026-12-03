package toolhelp

import (
	"context"
	"database/sql"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
)

// RepeatMiddleware is the layer that tells an agent how to report what the
// platform could not do for it (#2820), and, since #2885, when: the first time
// a capability does not exist, on any refusal after the session's first, and
// when a session's calls show a pattern worth an improvement post or a
// knowledge capture. internal/feedbackprompt holds the rules; this layer keeps
// its place in the chain, outer to the error contract whose normalized
// refusal it reads.
// Each session's record is kept in db when there is one, shared by every
// replica, and in memory otherwise (feedbackprompt.Shared).
func RepeatMiddleware(session func(ctx context.Context) string, db *sql.DB) mcp.Middleware {
	return feedbackprompt.Middleware(feedbackprompt.Options{Session: session, Store: feedbackprompt.Shared(db)})
}
