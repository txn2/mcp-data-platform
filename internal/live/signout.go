package live

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// SignedOut ends the streams of a session on every replica. The cookie of a session
// is valid until its end wherever it was copied to, so a stream that is open would
// otherwise outlive the sign-out by that long.
func (h *Hub) SignedOut(session string) {
	if h == nil || session == "" {
		return
	}
	h.end(session)
	// Not the request's context: the browser may be gone before the others know.
	ctx, cancel := context.WithTimeout(context.Background(), judgeWithin)
	defer cancel()
	if err := h.tell(ctx, change{Ended: session}); err != nil {
		slog.Warn("live updates: a sign-out was not announced; streams on other replicas end with their session",
			"error", logsan.SanitizeForLog(err.Error()))
	}
}

// OnSignOut has next, the sign-out, end the streams of the session that session
// reads from its request.
func (h *Hub) OnSignOut(next http.HandlerFunc, session func(*http.Request) (name string, ends time.Time)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, _ := session(r)
		next(w, r)
		h.SignedOut(name)
	}
}
