package feedbackapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

type mockChangesetReader struct {
	changesets []knowledge.Changeset
	err        error
	gotFilter  knowledge.ChangesetFilter
}

func (m *mockChangesetReader) ListChangesets(_ context.Context, f knowledge.ChangesetFilter) ([]knowledge.Changeset, int, error) {
	m.gotFilter = f
	return m.changesets, len(m.changesets), m.err
}

func chainHandler(store *mockThreadStore, reader ChangesetReader, user *access.User) http.Handler {
	return newTestServer(Config{
		Assets:     ownedAsset("u1"),
		Shares:     &mockShareStore{},
		Threads:    store,
		Changesets: reader,
	}, user)
}

func assetThreadStore(insightID string) *mockThreadStore {
	return &mockThreadStore{getResult: &threads.Thread{
		ID: "t1", TargetType: portaldomain.TargetTypeAsset, AssetID: "asset_1", InsightID: insightID,
	}}
}

func TestGetThreadChain(t *testing.T) {
	user := &access.User{UserID: "u1", Email: "u1@example.com"}

	t.Run("returns the thread -> insight -> changeset chain", func(t *testing.T) {
		reader := &mockChangesetReader{changesets: []knowledge.Changeset{
			{ID: "cs_1", TargetURN: "urn:li:dataset:x", ChangeType: "update_description"},
		}}
		h := chainHandler(assetThreadStore("ins_1"), reader, user)
		w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/threads/t1/chain", nil)
		require.Equal(t, http.StatusOK, w.Code)

		var resp threadChainResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "ins_1", resp.InsightID)
		require.Len(t, resp.Changesets, 1)
		assert.Equal(t, "cs_1", resp.Changesets[0].ID)
		assert.Equal(t, "urn:li:dataset:x", resp.Changesets[0].TargetURN)
		// The reader is queried by the thread's insight id (the JSONB containment).
		assert.Equal(t, "ins_1", reader.gotFilter.SourceInsightID)
	})

	t.Run("a changeset of several targets has one entry per place", func(t *testing.T) {
		reader := &mockChangesetReader{changesets: []knowledge.Changeset{{
			ID: "cs_1", TargetURN: "multiple targets", ChangeType: "multiple",
			Targets: []knowledge.ChangesetTarget{
				{TargetURN: "mcp:tag:pii", ChangeType: "update_description"}, {TargetURN: "kp:refunds", ChangeType: "update_page"},
			},
		}}}
		h := chainHandler(assetThreadStore("ins_1"), reader, user)
		w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/threads/t1/chain", nil)
		var resp threadChainResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Len(t, resp.Changesets, 2)
		assert.Equal(t, "mcp:tag:pii", resp.Changesets[0].TargetURN)
		assert.Equal(t, "cs_1", resp.Changesets[1].ID)
		assert.Equal(t, "update_page", resp.Changesets[1].ChangeType)
	})

	t.Run("thread with no insight id returns empty chain and skips the reader", func(t *testing.T) {
		reader := &mockChangesetReader{}
		h := chainHandler(assetThreadStore(""), reader, user)
		w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/threads/t1/chain", nil)
		require.Equal(t, http.StatusOK, w.Code)

		var resp threadChainResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Empty(t, resp.Changesets)
		assert.Equal(t, "", reader.gotFilter.SourceInsightID) // reader never called
	})

	t.Run("nil changeset reader returns empty chain", func(t *testing.T) {
		h := chainHandler(assetThreadStore("ins_1"), nil, user)
		w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/threads/t1/chain", nil)
		require.Equal(t, http.StatusOK, w.Code)

		var resp threadChainResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Empty(t, resp.Changesets)
	})

	t.Run("changeset reader error returns 500", func(t *testing.T) {
		reader := &mockChangesetReader{err: errors.New("boom")}
		h := chainHandler(assetThreadStore("ins_1"), reader, user)
		w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/threads/t1/chain", nil)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("non-owner is denied", func(t *testing.T) {
		stranger := &access.User{UserID: "u2", Email: "u2@example.com"}
		h := chainHandler(assetThreadStore("ins_1"), &mockChangesetReader{}, stranger)
		w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/threads/t1/chain", nil)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}
