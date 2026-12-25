package assetwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/resourceaudit"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalpurge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type written []middleware.AuditEvent

func (w *written) Log(_ context.Context, ev middleware.AuditEvent) error {
	*w = append(*w, ev)
	return nil
}

// A person who removes an asset in the portal is who its audit row is by.
func TestItemPurged_IsByThePersonSignedIn(t *testing.T) {
	log := &written{}
	ctx := access.ContextWithUser(context.Background(), &access.User{UserID: "sub-ann", Email: "ann@example.com"})
	itemPurged(resourceaudit.New(log, nil))(ctx, portalpurge.Item{Kind: portalpurge.KindAsset, ID: "a1"})
	require.Len(t, *log, 1)
	assert.Equal(t, "sub-ann", (*log)[0].UserID)
	assert.Equal(t, "ann@example.com", (*log)[0].UserEmail)
	itemPurged(nil)(ctx, portalpurge.Item{Kind: portalpurge.KindAsset, ID: "a1"}) // no audit log
}
