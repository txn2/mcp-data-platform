// Package lastuse keeps when something was last used without a write for each
// use: the first use is written, and the next one after a minute (#3486).
package lastuse

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const (
	every   = time.Minute
	timeout = 10 * time.Second
	// maxNames bounds the memory: past it, the names not used lately go.
	maxNames = 4096
)

// Noter remembers when each name was last written.
type Noter struct {
	mu sync.Mutex
	at map[string]time.Time
}

// Note runs write beside the caller, who never waits for it, unless name was
// written within the minute. A failed write is logged and tried at the next use.
func (n *Noter) Note(ctx context.Context, name string, write func(ctx context.Context) error) {
	if !n.due(name, time.Now()) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		if err := write(ctx); err != nil {
			n.forget(name)
			slog.WarnContext(ctx, "recording a last use failed", "error", logsan.SanitizeForLog(err.Error()))
		}
	}()
}

func (n *Noter) due(name string, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if last, ok := n.at[name]; ok && now.Sub(last) < every {
		return false
	}
	if n.at == nil {
		n.at = map[string]time.Time{}
	}
	if len(n.at) >= maxNames {
		for k, t := range n.at {
			if now.Sub(t) >= every {
				delete(n.at, k)
			}
		}
	}
	n.at[name] = now
	return true
}

func (n *Noter) forget(name string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.at, name)
}
