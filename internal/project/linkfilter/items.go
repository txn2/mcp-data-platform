package linkfilter

import (
	"context"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// ByReader reads the items of a kind the caller on ctx can open, by the rule
// each item's own page applies; one they cannot open is not in the answer.
type ByReader func(ctx context.Context, kind string, ids []string) (map[string]project.Item, error)

// One process-wide source, installed at startup.
var byReader atomic.Pointer[ByReader]

// InstallItems sets where items are read for a reader; nil removes it.
func InstallItems(s ByReader) {
	install(&byReader, s, s == nil)
}

// Items is the items of kind among ids the caller on ctx can open, none on a
// deployment without projects.
func Items(ctx context.Context, kind string, ids []string) (map[string]project.Item, error) {
	s := byReader.Load()
	if s == nil || len(ids) == 0 {
		return map[string]project.Item{}, nil
	}
	return (*s)(ctx, kind, ids)
}
