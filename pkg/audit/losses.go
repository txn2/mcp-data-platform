package audit

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// lossLogInterval is the shortest time between two log lines about lost events.
// One line per event of a burst pushed the rest of the log out (#3700).
const lossLogInterval = 30 * time.Second

// losses counts the events a writer lost, each on the metric, and says how many
// in one log line per lossLogInterval. The first loss is logged at once.
type losses struct {
	metrics *observability.Metrics
	total   atomic.Int64

	mu      sync.Mutex
	pending map[string]int64 // by reason, since the last line
	last    Event
	lastErr error
	timer   *time.Timer // runs while an interval does
}

// add counts events as lost for reason; err is what the store said, if it was
// asked.
func (l *losses) add(events []Event, reason string, err error) {
	if len(events) == 0 {
		return
	}
	for range events {
		l.metrics.RecordAuditEventDropped(context.Background(), reason)
	}
	l.total.Add(int64(len(events)))

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending == nil {
		l.pending = map[string]int64{}
	}
	l.pending[reason] += int64(len(events))
	l.last, l.lastErr = events[len(events)-1], err
	if l.timer == nil {
		l.sayLocked()
		l.timer = time.AfterFunc(lossLogInterval, l.intervalOver)
	}
}

func (l *losses) intervalOver() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.pending) == 0 {
		l.timer = nil
		return
	}
	l.sayLocked()
	l.timer = time.AfterFunc(lossLogInterval, l.intervalOver)
}

// flush says what no line has said yet, for a writer that ends.
func (l *losses) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	if len(l.pending) > 0 {
		l.sayLocked()
	}
}

func (l *losses) sayLocked() {
	var n int64
	var attrs []any
	for _, reason := range []string{observability.AuditDropQueueFull, observability.AuditDropWriteFailed, observability.AuditDropTimeout} {
		if c := l.pending[reason]; c > 0 {
			n += c
			attrs = append(attrs, reason, c)
		}
	}
	attrs = append(attrs, "lost", n, "lost_total", l.total.Load(),
		"last_tool", logsan.SanitizeForLog(l.last.ToolName), "last_request_id", logsan.SanitizeForLog(l.last.RequestID))
	if l.lastErr != nil {
		attrs = append(attrs, "last_error", logsan.SanitizeForLog(l.lastErr.Error()))
	}
	slog.Error("audit: events lost", attrs...)
	l.pending, l.last, l.lastErr = nil, Event{}, nil
}
