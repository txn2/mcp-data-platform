package portal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// savingCollStore is a collection store that writes a whole edit, recording
// every write it is asked for.
type savingCollStore struct {
	collHandlerMockCollStore
	saveErr error
	saved   []portaldomain.CollectionEdit
	texts   int
}

func (s *savingCollStore) Save(_ context.Context, _ string, edit portaldomain.CollectionEdit) error {
	s.saved = append(s.saved, edit)
	return s.saveErr
}

func (s *savingCollStore) Update(_ context.Context, _, _, _ string) error {
	s.texts++
	return nil
}

func putCollection(t *testing.T, store CollectionStore, assets *mockAssetStore, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewHandler(Deps{
		AssetStore: assets, ShareStore: &mockCollectionShareStore{}, CollectionStore: store,
		RateLimit: RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},
	}, testAuthMiddleware(testUser))
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/portal/collections/coll-1", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// TestUpdateCollectionSavesEveryPartAtOnce: the collection editor's save is
// one request and one store write (#3552), so no part is stored without the
// others.
func TestUpdateCollectionSavesEveryPartAtOnce(t *testing.T) {
	owned := &mockAssetStore{getAsset: &Asset{ID: "a1", OwnerID: testUser.UserID}}
	const whole = `{"name":"Board pack","description":"d","config":{"thumbnail_size":"small"},"sections":[{"title":"First","items":[{"asset_id":"a1"}]}]}`

	t.Run("one write holds every part", func(t *testing.T) {
		store := &savingCollStore{getColl: baseCollection()}
		require.Equal(t, http.StatusOK, putCollection(t, store, owned, whole).Code)
		require.Len(t, store.saved, 1)
		assert.Equal(t, "Board pack", store.saved[0].Name)
		assert.Equal(t, "small", store.saved[0].Config.ThumbnailSize)
		require.Len(t, store.saved[0].Sections, 1)
		assert.Equal(t, "a1", store.saved[0].Sections[0].Items[0].AssetID)
		assert.Zero(t, store.texts)
		assert.False(t, store.setSectionsCalled)
	})

	t.Run("empty sections remove every section", func(t *testing.T) {
		store := &savingCollStore{getColl: baseCollection()}
		require.Equal(t, http.StatusOK, putCollection(t, store, owned, `{"sections":[]}`).Code)
		require.Len(t, store.saved, 1)
		assert.NotNil(t, store.saved[0].Sections)
		assert.Empty(t, store.saved[0].Sections)
		assert.Nil(t, store.saved[0].Config)
		assert.Equal(t, "My Collection", store.saved[0].Name)
	})

	t.Run("name alone is the text write", func(t *testing.T) {
		store := &savingCollStore{getColl: baseCollection()}
		require.Equal(t, http.StatusOK, putCollection(t, store, owned, `{"name":"Renamed"}`).Code)
		assert.Equal(t, 1, store.texts)
		assert.Empty(t, store.saved)
	})

	refused := []struct {
		name   string
		assets *mockAssetStore
		body   string
		status int
	}{
		{"a section title past the limit", owned, `{"name":"New","sections":[{"title":"` + strings.Repeat("x", 300) + `","items":[]}]}`, http.StatusBadRequest},
		{"an asset the caller cannot open", &mockAssetStore{getErr: errors.New("none")}, whole, http.StatusNotFound},
	}
	for _, tc := range refused {
		t.Run(tc.name+" writes nothing", func(t *testing.T) {
			store := &savingCollStore{getColl: baseCollection()}
			assert.Equal(t, tc.status, putCollection(t, store, tc.assets, tc.body).Code)
			assert.Empty(t, store.saved)
			assert.Zero(t, store.texts)
		})
	}

	t.Run("a failed write is an error", func(t *testing.T) {
		store := &savingCollStore{saveErr: errors.New("down"), getColl: baseCollection()}
		assert.Equal(t, http.StatusInternalServerError, putCollection(t, store, owned, whole).Code)
	})

	t.Run("a store that cannot save it whole writes no part", func(t *testing.T) {
		store := &collHandlerMockCollStore{getColl: baseCollection()}
		assert.Equal(t, http.StatusInternalServerError, putCollection(t, store, owned, whole).Code)
		assert.False(t, store.setSectionsCalled)
	})
}

// unreadableCollStore answers the read a save starts from and fails the one
// that follows the write.
type unreadableCollStore struct {
	savingCollStore
	reads int
}

func (s *unreadableCollStore) Get(ctx context.Context, id string) (*Collection, error) {
	s.reads++
	if s.reads > 1 {
		return nil, errors.New("db down")
	}
	return s.savingCollStore.Get(ctx, id)
}

func TestUpdateCollectionReportsAFailedReadBack(t *testing.T) {
	store := &unreadableCollStore{getColl: baseCollection()}
	w := putCollection(t, store, &mockAssetStore{}, `{"config":{"thumbnail_size":"small"}}`)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "failed to fetch updated collection")
	assert.Len(t, store.saved, 1)
}
