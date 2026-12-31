package notices

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// maxWaitingNotices bounds how many waiting requests one briefing names.
const maxWaitingNotices = 10

// WaitingSource is the requests that wait on a caller by name (#3710), at most
// most of them, newest first, and how many there are. What waits on a group is
// not among them.
type WaitingSource func(ctx context.Context, pc *middleware.PlatformContext, most int) (list []WaitingNotice, total int, err error)

// WaitingNotice is one request that waits on the person the agent works for.
type WaitingNotice struct {
	// Kind is approval or access_request.
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title"`
	// AskedBy is who asked.
	AskedBy string `json:"asked_by,omitempty"`
	// Why is why it is theirs: named, asked, owner, taken or handed.
	Why string `json:"why"`
	// Since is when it was asked, RFC3339.
	Since string `json:"since"`
	// Link is where the person decides it, signed in.
	Link string `json:"link"`
}

// SetWaiting sets where the requests are read, before the first session is
// served. A nil Handle keeps none.
func (h *Handle) SetWaiting(src WaitingSource) {
	if h != nil {
		h.waiting = src
	}
}

// waitingOn is the requests that wait on the caller now. Unlike feedback and
// shares they are not bounded by the watermark: one that still waits is told to
// the next session as well.
func (h *Handle) waitingOn(ctx context.Context, pc *middleware.PlatformContext) ([]WaitingNotice, int, error) {
	if h.waiting == nil {
		return nil, 0, nil
	}
	list, total, err := h.waiting(ctx, pc, maxWaitingNotices)
	if err != nil {
		return nil, 0, fmt.Errorf("listing the requests that wait on the caller: %w", err)
	}
	return list, total, nil
}

// Waiting returns the requests that wait on the caller and how many there are,
// none for a nil digest.
func (d *Digest) Waiting() (list []WaitingNotice, total int) {
	if d == nil {
		return nil, 0
	}
	return d.WaitingOn, d.WaitingOnTotal
}
