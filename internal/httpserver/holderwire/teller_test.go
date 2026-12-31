package holderwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
)

// sent is a bridge that keeps what it was asked to send and to drop.
type sent struct {
	handed, reminded []notifydelivery.AccessNotice
	dropped          []string
}

func (s *sent) NotifyRequestHanded(_ context.Context, a notifydelivery.AccessNotice) bool {
	s.handed = append(s.handed, a)
	return true
}

func (s *sent) NotifyRequestReminder(_ context.Context, a notifydelivery.AccessNotice) bool {
	s.reminded = append(s.reminded, a)
	return false
}

func (s *sent) WithdrawRequestHanded(_ context.Context, requestID string) {
	s.dropped = append(s.dropped, requestID)
}

// TestTeller: each notice goes out as its own kind, with who handed the request
// over and what they wrote, and the hand-over's is dropped by the request.
func TestTeller(t *testing.T) {
	ctx, b := context.Background(), &sent{}
	tell := teller{b}
	n := holder.Notice{To: "bea@example.com", By: "ann@example.com", ID: "apr_1", Title: "Release 7", Path: "/approvals/apr_1", Note: "You know this site."}
	assert.True(t, tell.Handed(ctx, n))
	assert.False(t, tell.Reminder(ctx, holder.Notice{To: "bea@example.com", ID: "apr_1"}))
	tell.Unhanded(ctx, "apr_1")
	assert.Equal(t, []notifydelivery.AccessNotice{{To: "bea@example.com", Actor: "ann@example.com", ItemID: "apr_1", ItemTitle: "Release 7", Message: "You know this site.", Link: "/approvals/apr_1"}}, b.handed)
	assert.Equal(t, []notifydelivery.AccessNotice{{To: "bea@example.com", ItemID: "apr_1"}}, b.reminded)
	assert.Equal(t, []string{"apr_1"}, b.dropped)
}
