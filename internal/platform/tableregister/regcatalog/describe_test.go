package regcatalog

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
)

type byNameFake struct {
	reg *tableregister.Registration
	err error
}

func (f byNameFake) ByName(context.Context, string, string, string, string) (*tableregister.Registration, error) {
	return f.reg, f.err
}

// TestDescribedSource is #3140's lookup: a resource or asset registration
// names its file's reference; a webhook table, no registration and a failed
// read name none.
func TestDescribedSource(t *testing.T) {
	ctx := context.Background()
	look := func(f byNameFake) string { return DescribedSource(f)(ctx, "acme", "scratch", "tables", "t") }
	assert.Equal(t, "mcp:resource:r1", look(byNameFake{reg: &tableregister.Registration{SourceKind: tableregister.KindResource, SourceID: "r1"}}))
	assert.Equal(t, "mcp:asset:a1", look(byNameFake{reg: &tableregister.Registration{SourceKind: tableregister.KindAsset, SourceID: "a1"}}))
	assert.Empty(t, look(byNameFake{reg: &tableregister.Registration{SourceKind: tableregister.KindWebhook, SourceID: "w1"}}))
	assert.Empty(t, look(byNameFake{}))
	assert.Empty(t, look(byNameFake{err: errors.New("down")}))
}
