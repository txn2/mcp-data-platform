package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// heldShareStore keeps the shares of one collection.
type heldShareStore struct {
	mockCollectionShareStore
	held []Share
}

func (s *heldShareStore) ListByCollection(context.Context, string) ([]Share, error) {
	return append([]Share{}, s.held...), nil
}

func (s *heldShareStore) Insert(_ context.Context, share *Share) error {
	s.held = append(s.held, *share)
	return nil
}

func (s *heldShareStore) SetPermission(_ context.Context, id string, p SharePermission) error {
	for i := range s.held {
		if s.held[i].ID == id {
			s.held[i].Permission = p
		}
	}
	return nil
}

func (s *heldShareStore) GetByID(_ context.Context, id string) (*Share, error) {
	for i := range s.held {
		if s.held[i].ID == id {
			return &s.held[i], nil
		}
	}
	return nil, assert.AnError
}

func (s *heldShareStore) Revoke(_ context.Context, id string) error {
	for i := range s.held {
		s.held[i].Revoked = s.held[i].Revoked || s.held[i].ID == id
	}
	return nil
}

// Sharing a collection again with the same person changes the share they hold,
// and tells them only of a share that is new or lets them edit (#3187).
func TestShareCollectionAgain(t *testing.T) {
	shares, told := &heldShareStore{}, &recordingNotifier{}
	h := NewHandler(Deps{
		AssetStore: &mockAssetStore{}, ShareStore: shares, CollectionStore: &collHandlerMockCollStore{getColl: baseCollection()},
		PublicBaseURL: "https://example.com", Notifier: told,
		RateLimit: RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},
	}, testAuthMiddleware(testUser))
	send := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
		var out map[string]any
		require.NoError(t, json.NewDecoder(w.Body).Decode(&out))
		return w.Code, out
	}
	for _, step := range []struct {
		permission, outcome string
		code, told          int
		holds               SharePermission
	}{
		{`,"permission":"viewer"`, "created", http.StatusCreated, 1, PermissionViewer},
		{`,"permission":"viewer"`, "unchanged", http.StatusOK, 1, PermissionViewer},
		{`,"permission":"editor"`, "changed", http.StatusOK, 2, PermissionEditor},
		{``, "unchanged", http.StatusOK, 2, PermissionEditor},
		{`,"permission":"viewer"`, "changed", http.StatusOK, 2, PermissionViewer},
	} {
		code, out := send("POST", "/api/v1/portal/collections/coll-1/shares", `{"shared_with_email":"other@example.com"`+step.permission+`}`)
		assert.Equal(t, step.code, code, step)
		assert.Equal(t, step.outcome, out["outcome"], step)
		assert.Equal(t, step.told, told.shares, step)
		require.Len(t, shares.held, 1, step)
		assert.Equal(t, step.holds, shares.held[0].Permission, step)
	}

	// A second share with them is what is left when theirs ends.
	shares.held = append(shares.held, Share{ID: "p", CollectionID: "coll-1", SharedWithEmail: "other@example.com", Permission: PermissionViewer})
	code, out := send("DELETE", "/api/v1/portal/shares/"+shares.held[0].ID, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{"it is also shared with them separately"}, out["still_opens"])
	_, out = send("DELETE", "/api/v1/portal/shares/p", "")
	assert.Equal(t, []any{}, out["still_opens"])
}
