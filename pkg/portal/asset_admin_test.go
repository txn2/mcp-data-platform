package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An administrator opens an asset nobody shared with them at every address that
// reads one, and a person without a share is refused at every one (#3626). The
// single asset and its provenance had their own reading of who may, and refused
// what managing the asset allowed.
func TestAssetAddresses_AdministratorWithoutAShare(t *testing.T) {
	admin := &User{UserID: "u-admin", Email: "admin@example.com", Roles: []string{"dp_admin"}}
	person := &User{UserID: "u-other", Email: "other@example.com", Roles: []string{"analyst"}}
	for _, address := range []string{
		"", "/content", "/thumbnail", "/versions", "/versions/1/content", "/provenance", "/content-url",
	} {
		t.Run("asset"+address, func(t *testing.T) {
			for user, want := range map[*User]int{admin: http.StatusOK, person: http.StatusForbidden} {
				deps := Deps{
					AssetStore: &mockAssetStore{getAsset: &Asset{
						ID: "a1", OwnerID: "u1", OwnerEmail: "dana@example.com", Name: "Stock", ContentType: "text/csv",
						S3Bucket: "b", S3Key: "k", ThumbnailS3Key: "thumb", CurrentVersion: 2,
					}},
					ShareStore:   &mockShareStore{},
					VersionStore: &mockVersionStore{getVersion: &AssetVersion{AssetID: "a1", Version: 1, ContentType: "text/csv", S3Bucket: "b", S3Key: "k1"}},
					S3Client:     &mockS3Client{getData: []byte("sku\n"), getCT: "text/csv"},
					S3Bucket:     "b",
					AdminRoles:   []string{"dp_admin"},
					RateLimit:    RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},

					ContentURLKey: []byte("0123456789abcdef0123456789abcdef"),
				}
				w := httptest.NewRecorder()
				NewHandler(deps, testAuthMiddleware(user)).ServeHTTP(w,
					httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/portal/assets/a1"+address, http.NoBody))
				assert.Equal(t, want, w.Code, "%s: %s", user.Email, w.Body.String())
			}
		})
	}
}

// The answer does not call an administrator the owner, and names no share they
// do not have.
func TestGetAsset_SaysHowAnAdministratorOpensIt(t *testing.T) {
	h := NewHandler(Deps{
		AssetStore: &mockAssetStore{getAsset: &Asset{ID: "a1", OwnerID: "u1", Name: "Stock"}},
		ShareStore: &mockShareStore{}, AdminRoles: []string{"dp_admin"},
	}, testAuthMiddleware(&User{UserID: "u-admin", Roles: []string{"dp_admin"}}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/portal/assets/a1", http.NoBody))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, false, got["is_owner"])
	assert.NotContains(t, got, "share_permission")
}
