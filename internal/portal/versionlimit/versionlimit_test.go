package versionlimit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalnoop"
)

var (
	owner  = &access.User{UserID: "u-ann", Email: "ann@example.com"}
	editor = &access.User{UserID: "u-ed", Email: "ed@example.com"}
	viewer = &access.User{UserID: "u-vi", Email: "vi@example.com"}
)

// assets has a, at version 25, and one in Trash.
type assets struct{ portaldomain.AssetStore }

func (assets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	at := time.Now()
	switch id {
	case "a":
		return &portaldomain.Asset{ID: "a", OwnerID: owner.UserID, OwnerEmail: owner.Email, CurrentVersion: 25}, nil
	case "trashed":
		return &portaldomain.Asset{ID: "trashed", OwnerID: owner.UserID, OwnerEmail: owner.Email, DeletedAt: &at}, nil
	}
	return nil, errors.New("no rows")
}

type shares struct{ portaldomain.ShareStore }

func (shares) ListByAsset(context.Context, string) ([]portaldomain.Share, error) {
	return []portaldomain.Share{
		{SharedWithUserID: editor.UserID, Permission: portaldomain.PermissionEditor},
		{SharedWithUserID: viewer.UserID, Permission: portaldomain.PermissionViewer},
	}, nil
}

func ask(t *testing.T, expect func(sqlmock.Sqlmock), target string, user *access.User) *httptest.ResponseRecorder {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	expect(mock)
	platform := 10
	mux := http.NewServeMux()
	Mount(db, assets{}, &platform)(mux, access.New(access.Config{Assets: assets{}, Shares: shares{portalnoop.NewShareStore()}}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/assets/"+target, http.NoBody)
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	require.NoError(t, mock.ExpectationsWereMet())
	return w
}

func nothing(sqlmock.Sqlmock) {}

func TestPreview(t *testing.T) {
	// Version 26 is the next one: the versions up to 26 less the limit go.
	pruned := func(past, n int) func(sqlmock.Sqlmock) {
		return func(m sqlmock.Sqlmock) {
			m.ExpectQuery("SELECT COUNT").WithArgs("a", past).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(n))
		}
	}
	for name, tc := range map[string]struct {
		target string
		user   *access.User
		expect func(sqlmock.Sqlmock)
		want   Kept
	}{
		"the limit asked about": {"a/versions/keep-preview?keep=20", owner, pruned(6, 5), Kept{Keep: 20, Deletes: 5}},
		"the platform's own":    {"a/versions/keep-preview", editor, pruned(16, 12), Kept{Keep: 10, Deletes: 12}},
		"0 keeps every version": {"a/versions/keep-preview?keep=0", owner, nothing, Kept{}},
		"more than there are":   {"a/versions/keep-preview?keep=100", owner, nothing, Kept{Keep: 100}},
	} {
		t.Run(name, func(t *testing.T) {
			w := ask(t, tc.expect, tc.target, tc.user)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var got Kept
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPreviewRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		target string
		user   *access.User
		code   int
		says   string
	}{
		"nobody":           {"a/versions/keep-preview?keep=2", nil, http.StatusUnauthorized, "authentication required"},
		"a reader":         {"a/versions/keep-preview?keep=2", viewer, http.StatusNotFound, "not found"},
		"not there":        {"b/versions/keep-preview?keep=2", owner, http.StatusNotFound, "not found"},
		"in Trash":         {"trashed/versions/keep-preview?keep=2", owner, http.StatusNotFound, "not found"},
		"not a number":     {"a/versions/keep-preview?keep=ten", owner, http.StatusBadRequest, "Enter how many versions to keep, or 0 for all."},
		"a negative limit": {"a/versions/keep-preview?keep=-1", owner, http.StatusBadRequest, "Enter how many versions to keep, or 0 for all."},
	} {
		w := ask(t, nothing, tc.target, tc.user)
		assert.Equal(t, tc.code, w.Code, name)
		assert.Contains(t, w.Body.String(), tc.says, name)
	}
	w := ask(t, func(m sqlmock.Sqlmock) { m.ExpectQuery("SELECT COUNT").WillReturnError(errors.New("secret")) }, "a/versions/keep-preview?keep=2", owner)
	assert.Equal(t, http.StatusInternalServerError, w.Code, "a count that failed is not none")
	assert.NotContains(t, w.Body.String(), "secret")
}
