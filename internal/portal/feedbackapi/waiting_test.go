package feedbackapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// The feedback half of Waiting on you (#2907).

func waitingHandler(store *mockThreadStore, assets *mockAssetStore, general []string) *Handler {
	cfg := Config{Assets: assets, Shares: &mockShareStore{}, Threads: store, Collections: &mockCollectionStore{}}
	cfg.Access = access.New(access.Config{Assets: cfg.Assets, Collections: cfg.Collections, Shares: cfg.Shares, AdminRoles: []string{"admin"}})
	if general != nil {
		cfg.GeneralPeople = func(context.Context) []string { return general }
	}
	return New(cfg)
}

// asked is a request whose portal areas are a, as the access gate leaves them.
func asked(a persona.PortalAccess) *http.Request {
	return httptest.NewRequestWithContext(portalperm.WithAccess(context.Background(), a), http.MethodGet, waiting.Route, http.NoBody)
}

func sourceOf(t *testing.T, h *Handler, kind string) waiting.Source {
	t.Helper()
	for _, s := range h.WaitingSources() {
		if s.Kind() == kind {
			return s
		}
	}
	t.Fatalf("no %s source", kind)
	return nil
}

var (
	owner   = &access.User{UserID: "u1", Email: "u1@example.com"}
	created = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	lastMsg = created.Add(48 * time.Hour)
)

// TestWaitingResolution_IsTheNeedsResolutionList holds the feedback entries:
// the Worklist's filter, each entry naming its thread, its item, who wrote
// it and when it last moved, linked where the Inbox opens the thread.
func TestWaitingResolution_IsTheNeedsResolutionList(t *testing.T) {
	store := &mockThreadStore{listTotal: 1, listResult: []threads.ThreadWithMeta{{
		ID: "thr_1", TargetType: portaldomain.TargetTypeAsset, AssetID: "asset_owned", AuthorEmail: "lee@example.com",
		RequiresResolution: true, CreatedAt: created,
		LastEventAt: lastMsg, FirstMessage: "The totals are off by one.",
	}}}
	assets := &mockAssetStore{
		listRes:  []portaldomain.Asset{{ID: "asset_owned", OwnerID: "u1"}},
		getAsset: &portaldomain.Asset{ID: "asset_owned", Name: "Q3 revenue"},
	}
	h := waitingHandler(store, assets, nil)

	got, err := entriesOf(sourceOf(t, h, waiting.KindFeedback).Waiting(asked(persona.FullPortalAccess()), owner, waiting.DefaultLimit))
	require.NoError(t, err)
	require.Len(t, got, 1)
	e := got[0]
	assert.Equal(t, waiting.KindFeedback, e.Kind)
	assert.Equal(t, "thr_1", e.ID)
	assert.Equal(t, "The totals are off by one.", e.Title, "a thread without a title is listed by its first message")
	assert.Equal(t, "lee@example.com", e.AskedBy)
	assert.Equal(t, &waiting.About{Type: portaldomain.TargetTypeAsset, ID: "asset_owned", Title: "Q3 revenue"}, e.About)
	assert.True(t, e.Since.Equal(lastMsg), "waits since its latest message")
	assert.Equal(t, "/portal/feedback#thread-thr_1", e.Link)

	f := store.lastListFilter
	assert.Equal(t, []string{"asset_owned"}, f.TargetAssetIDs)
	assert.Equal(t, threads.ThreadStatusOpen, f.Status)
	require.NotNil(t, f.RequiresResolution)
	assert.True(t, *f.RequiresResolution)
	assert.Equal(t, threads.MaxThreadLimit, f.Limit)
}

// TestWaitingResolution_NothingToActOnIsNotAnUnscopedQuery holds the
// Worklist's guard: a person who owns and edits nothing and is not on the
// General list is not handed every thread.
func TestWaitingResolution_NothingToActOnIsNotAnUnscopedQuery(t *testing.T) {
	store := &mockThreadStore{listTotal: 1, listResult: []threads.ThreadWithMeta{{ID: "someone_elses"}}}
	h := waitingHandler(store, &mockAssetStore{}, nil)
	got, err := entriesOf(sourceOf(t, h, waiting.KindFeedback).Waiting(asked(persona.FullPortalAccess()), owner, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, threads.ThreadFilter{}, store.lastListFilter, "the store was not asked")

	// On the General list, General threads are theirs to handle.
	h = waitingHandler(store, &mockAssetStore{}, []string{" U1@example.com "})
	_, err = sourceOf(t, h, waiting.KindFeedback).Waiting(asked(persona.FullPortalAccess()), owner, waiting.DefaultLimit)
	require.NoError(t, err)
	assert.True(t, store.lastListFilter.IncludeStandalone)
}

// TestWaitingValidation_IsTheAwaitingValidationList holds the validation
// entries: the person's threads a validation request waits on, waiting since
// the request.
func TestWaitingValidation_IsTheAwaitingValidationList(t *testing.T) {
	asked2 := created.Add(72 * time.Hour)
	store := &mockThreadStore{listTotal: 1, listResult: []threads.ThreadWithMeta{{
		ID: "thr_2", Title: "Totals", TargetType: portaldomain.TargetTypeAsset, AssetID: "a1", AuthorEmail: "u1@example.com",
		ValidationState: threads.ValidationStatePending, CreatedAt: created, UpdatedAt: asked2,
		LastEventAt: lastMsg,
	}}}
	h := waitingHandler(store, &mockAssetStore{}, nil)
	got, err := entriesOf(sourceOf(t, h, waiting.KindValidation).Waiting(asked(persona.FullPortalAccess()), owner, waiting.DefaultLimit))
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Totals", got[0].Title)
	assert.True(t, got[0].Since.Equal(asked2), "waits since the request")
	assert.Empty(t, got[0].AskedBy, "the thread's author is the reader, not the person asking")
	assert.Equal(t, "u1", store.lastListFilter.AuthorID)
	assert.Equal(t, threads.ValidationStatePending, store.lastListFilter.ValidationState)
}

// TestWaitingSources_FollowTheFeedbackArea holds the area rule: a persona
// without the Feedback area is shown no thread, and the store is not asked.
func TestWaitingSources_FollowTheFeedbackArea(t *testing.T) {
	off := false
	noFeedback := persona.FullPortalAccess()
	noFeedback.Feedback = &off
	store := &mockThreadStore{}
	h := waitingHandler(store, &mockAssetStore{listRes: []portaldomain.Asset{{ID: "a1", OwnerID: "u1"}}}, nil)
	for _, kind := range []string{waiting.KindFeedback, waiting.KindValidation} {
		got, err := entriesOf(sourceOf(t, h, kind).Waiting(asked(noFeedback), owner, waiting.DefaultLimit))
		require.NoError(t, err)
		assert.Empty(t, got, kind)
	}
	// A request the gate never admitted admits nothing either.
	got, err := entriesOf(sourceOf(t, h, waiting.KindValidation).Waiting(httptest.NewRequestWithContext(t.Context(), http.MethodGet, waiting.Route, http.NoBody), owner, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, threads.ThreadFilter{}, store.lastListFilter)
}

// TestWaitingSources_Failures reports a store that cannot be read, and a
// deployment without threads adds no source.
func TestWaitingSources_Failures(t *testing.T) {
	h := waitingHandler(&mockThreadStore{listErr: assert.AnError}, &mockAssetStore{}, nil)
	_, err := sourceOf(t, h, waiting.KindValidation).Waiting(asked(persona.FullPortalAccess()), owner, waiting.DefaultLimit)
	require.Error(t, err)

	h = waitingHandler(&mockThreadStore{}, &mockAssetStore{listErr: assert.AnError}, nil)
	_, err = sourceOf(t, h, waiting.KindFeedback).Waiting(asked(persona.FullPortalAccess()), owner, waiting.DefaultLimit)
	require.Error(t, err)

	assert.Nil(t, New(Config{}).WaitingSources())
}

func TestFirstSet(t *testing.T) {
	assert.True(t, firstSet().IsZero())
	assert.True(t, firstSet(time.Time{}, created).Equal(created))
}

// TestFeedbackActivity_KnowledgePagesFollowTheirArea holds Recent's rule for
// knowledge-page threads (#2908): listed for a persona that opens knowledge
// pages, by the check the pages use, and never for one that does not. The topics
// of projects are listed for everyone but a person of an external persona
// (#3597).
func TestFeedbackActivity_PagesAndTopicsFollowTheirArea(t *testing.T) {
	recent := func(a persona.PortalAccess) *mockThreadStore {
		store := &mockThreadStore{}
		cfg := Config{
			Threads: store, Assets: &mockAssetStore{}, Shares: &mockShareStore{}, Collections: &mockCollectionStore{},
			Prompts: newMockPromptStore(), KnowledgePages: &mockKnowledgePageStore{},
		}
		h := newTestServer(cfg, owner)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/feedback/activity", http.NoBody)
		r = r.WithContext(portalperm.WithAccess(r.Context(), a))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		return store
	}
	all := recent(persona.FullPortalAccess()).lastListFilter
	assert.True(t, all.IncludeKnowledgePages)
	assert.True(t, all.IncludeProjects)

	noPages := persona.FullPortalAccess()
	noPages.Knowledge = persona.PortalNone
	assert.False(t, recent(noPages).lastListFilter.IncludeKnowledgePages)
	assert.True(t, recent(noPages).lastListFilter.IncludeProjects)

	external := persona.FullPortalAccess()
	external.External = true
	assert.Equal(t, threads.ThreadFilter{}, recent(external).lastListFilter, "nothing to list: the store was not asked")
}

// entriesOf is what a source lists, once its number was checked against it.
func entriesOf(found waiting.Found, err error) ([]waiting.Entry, error) {
	if err == nil && found.Total != len(found.Entries) {
		return nil, fmt.Errorf("a source lists %d entries and counts %d", len(found.Entries), found.Total)
	}
	return found.Entries, err
}
