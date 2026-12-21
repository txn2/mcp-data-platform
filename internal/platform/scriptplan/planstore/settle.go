package planstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// sweepEvery is how often a replica looks for what nothing else moved on: a
// decision whose replica stopped before settling it, a request past its time,
// and a plan whose run ended without saying so.
const sweepEvery = 30 * time.Second

// Settle moves every run waiting on a decided request on
// (approval.WaitingRuns).
func (k *Keeper) Settle(ctx context.Context, requestID string) {
	if k == nil {
		return
	}
	if _, err := k.store.Settle(ctx, requestID); err != nil {
		slog.WarnContext(ctx, "scripts: moving the runs waiting on a request failed; the next sweep tries again",
			"request_id", logsan.SanitizeForLog(requestID), "error", logsan.SanitizeForLog(err.Error()))
	}
}

// Start begins the sweep.
func (k *Keeper) Start(ctx context.Context) {
	if k == nil || k.stop != nil {
		return
	}
	k.stop, k.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(k.done)
		bgloop.Run(context.WithoutCancel(ctx), bgloop.Loop{
			Name: bgloop.NameScriptPlans, Every: k.every, Stop: k.stop, Body: k.Sweep,
		})
	}()
}

// Stop ends the sweep and waits for one under way.
func (k *Keeper) Stop() {
	if k == nil || k.stop == nil {
		return
	}
	close(k.stop)
	<-k.done
	k.stop = nil
}

// Sweep is one look over every request runs wait on, and every plan. Each part
// is safe on every replica at once.
func (k *Keeper) Sweep(ctx context.Context) error {
	k.approvals.Expire(ctx)
	settled, settleErr := k.store.Unsettled(ctx)
	for _, id := range settled {
		k.Settle(ctx, id)
	}
	abandoned, abandonErr := k.store.Abandoned(ctx)
	for _, id := range abandoned {
		if err := k.approvals.Abandon(ctx, id, "", "The run that asked is no longer waiting."); err != nil {
			slog.WarnContext(ctx, "scripts: withdrawing a request no run waits on failed", "error", logsan.SanitizeForLog(err.Error()))
		}
	}
	over, sweepErr := k.store.Sweep(ctx)
	for _, e := range over {
		k.Conclude(ctx, e.RequestID, approval.PlanResult{RunID: e.RunID, Sent: min(e.Sent, e.Calls), Of: e.Calls, Error: e.Err})
	}
	if err := errors.Join(settleErr, abandonErr, sweepErr); err != nil {
		return fmt.Errorf("settling plans: %w", err)
	}
	return nil
}
