package resourceaudit

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func TestRecordItemPurgeNamesTheItemAndWhoRemovedIt(t *testing.T) {
	logger := &captureLogger{}
	rec := New(logger, nil)
	rec.RecordItemPurge(context.Background(), Item{Kind: "asset", ID: "a1", Name: "Sales", Owner: "ann@example.com"},
		resource.Claims{Sub: "sub-ann", Email: "ann@example.com"})
	// A script's call carries its own identity.
	pc := middleware.NewPlatformContext("req-1")
	pc.UserID, pc.UserEmail, pc.Source = "script:tidy", "ben@example.com", middleware.SourceScript
	rec.RecordItemPurge(middleware.WithPlatformContext(context.Background(), pc),
		Item{Kind: "collection", ID: "c1", Name: "Pack", Owner: "ben@example.com"}, resource.Claims{})

	require.Len(t, logger.events, 2)
	asset, coll := logger.events[0], logger.events[1]
	assert.Equal(t, []any{"asset_purge", "sub-ann", "ann@example.com", middleware.SourceAdmin, "resource_delete"},
		[]any{asset.ToolName, asset.UserID, asset.UserEmail, asset.Source, asset.EventKind})
	assert.Equal(t, map[string]any{"asset_id": "a1", "name": "Sales", "owner": "ann@example.com"}, asset.Parameters)
	assert.True(t, asset.Success && asset.Authorized && !asset.Timestamp.IsZero())
	assert.Equal(t, []any{"collection_purge", "script:tidy", "ben@example.com", middleware.SourceScript},
		[]any{coll.ToolName, coll.UserID, coll.UserEmail, coll.Source})
	assert.Equal(t, map[string]any{"collection_id": "c1", "name": "Pack", "owner": "ben@example.com"}, coll.Parameters)
}

func TestRecordCleanupSaysHowMany(t *testing.T) {
	logger := &captureLogger{}
	rec := New(logger, nil)
	rec.RecordCleanup(context.Background(), map[string]int{"assets": 0, "collections": 0})
	assert.Empty(t, logger.events, "nothing removed, nothing written")
	rec.RecordCleanup(context.Background(), map[string]int{"assets": 3, "collections": 1, "views": 0})
	require.Len(t, logger.events, 1)
	assert.Equal(t, []any{"trash_cleanup", "platform", map[string]any{"assets": 3, "collections": 1}},
		[]any{logger.events[0].ToolName, logger.events[0].UserID, logger.events[0].Parameters})

	logger.err = errors.New("audit store down")
	rec.RecordCleanup(context.Background(), map[string]int{"files": 1})
	assert.Len(t, logger.events, 2, "a failed write is not returned")
	var off *Recorder
	off.RecordCleanup(context.Background(), map[string]int{"files": 1})
	off.RecordItemPurge(context.Background(), Item{Kind: "asset"}, resource.Claims{})
}
