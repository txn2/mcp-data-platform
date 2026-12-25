package epcollect

import (
	"context"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
)

// again is how long NoteLater keeps trying.
const again = time.Hour

// NoteLater notes how a sending ended as soon as that works, trying after each
// every.
func NoteLater(ctx context.Context, every time.Duration, note func(context.Context) error) {
	ctx, cancel := context.WithTimeout(ctx, again)
	defer cancel()
	bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameFormSending, Every: every, Body: func(ctx context.Context) error {
		if err := note(ctx); err != nil {
			return err
		}
		return bgloop.ErrStop
	}})
}
