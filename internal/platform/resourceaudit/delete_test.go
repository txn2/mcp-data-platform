package resourceaudit

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func deleteFixture() (*resource.Resource, resource.Claims) {
	return &resource.Resource{
		ID: "res-1", DisplayName: "Export", Scope: resource.ScopeUser, ScopeID: "sub-1", URI: "mcp://user/sub-1/exports/a.csv",
	}, resource.Claims{Sub: "sub-1", Email: "me@example.com"}
}

// One delete is one resource_delete event naming the file and who deleted it
// (#3081).
func TestRecordDeleteNamesTheFileAndWhoDeletedIt(t *testing.T) {
	res, by := deleteFixture()
	logger := &captureLogger{}
	New(logger, &captureTracker{}).RecordDelete(context.Background(), res, by)

	require.Len(t, logger.events, 1)
	ev := logger.events[0]
	assert.Equal(t, string(audit.EventTypeResourceDelete), ev.EventKind)
	assert.Equal(t, "resource_delete", ev.ToolName)
	assert.Equal(t, "sub-1", ev.UserID)
	assert.Equal(t, "me@example.com", ev.UserEmail)
	assert.True(t, ev.Success && ev.Authorized)
	assert.Equal(t, map[string]any{
		paramResourceID: "res-1", paramDisplayName: "Export", paramScope: "user", paramScopeID: "sub-1",
		paramResourceURI: "mcp://user/sub-1/exports/a.csv",
	}, ev.Parameters)
}

// A lost audit row never fails a delete that happened, and a nil recorder is
// safe.
func TestRecordDeleteSwallowsAFailedWrite(t *testing.T) {
	res, by := deleteFixture()
	logger := &captureLogger{err: errors.New("audit store down")}
	New(logger, &captureTracker{}).RecordDelete(context.Background(), res, by)
	assert.Len(t, logger.events, 1)
	var rec *Recorder
	rec.RecordDelete(context.Background(), res, by)
	New(logger, &captureTracker{}).RecordDelete(context.Background(), nil, by)
	assert.Len(t, logger.events, 1, "no file, no event")
}

// TestRecordFolderMove: one event names both libraries, the folder and how many
// files went (#3570).
func TestRecordFolderMove(t *testing.T) {
	ev := resource.FolderMoveEvent{
		From: resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "sub-1"}, FromPath: "drafts/guide",
		To: resource.ScopeFilter{Scope: resource.ScopePersona, ScopeID: "marketing"}, ToPath: "guide",
		Files: 340, UserID: "sub-1", UserEmail: "me@example.com",
	}
	logger := &captureLogger{}
	New(logger, nil).RecordFolderMove(context.Background(), ev)
	require.Len(t, logger.events, 1)
	got := logger.events[0]
	assert.Equal(t, "resource_folder_move", got.ToolName)
	assert.Equal(t, string(audit.EventTypeResourceMove), got.EventKind)
	assert.Equal(t, "me@example.com", got.UserEmail)
	assert.True(t, got.Success && got.Authorized)
	assert.Equal(t, map[string]any{
		"from_scope": "user", "from_scope_id": "sub-1", "from_path": "drafts/guide",
		"to_scope": "persona", "to_scope_id": "marketing", "to_path": "guide", "files": 340,
	}, got.Parameters)

	logger.err = errors.New("audit store down")
	New(logger, nil).RecordFolderMove(context.Background(), ev)
	var none *Recorder
	none.RecordFolderMove(context.Background(), ev)
	assert.Len(t, logger.events, 2)
}
