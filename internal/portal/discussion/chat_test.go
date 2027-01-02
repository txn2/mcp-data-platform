package discussion

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// The files of General are in the Global library, and those of a project's chat in the
// project's, each in the folder of the chats.
func TestWhereTheFilesOfAChatAre(t *testing.T) {
	general, err := New(Config{}).find(t.Context(), PlaceOfChat("general"))
	require.NoError(t, err, "General is no row, so nothing is read for it")
	project := &page{project: "p1", chat: true}
	for _, c := range []struct {
		of     *page
		scope  resource.Scope
		id     string
		folder string
	}{{general, resource.ScopeGlobal, "", "chat"}, {project, resource.ScopeProject, "p1", "discussions/chat"}} {
		scope, id := c.of.library()
		assert.Equal(t, c.scope, scope)
		assert.Equal(t, c.id, id)
		assert.Equal(t, c.folder, c.of.folder())
		assert.True(t, ofAChat(&resource.Resource{Scope: scope, Path: c.of.folder()}))
	}
	assert.False(t, ofAChat(&resource.Resource{Scope: resource.ScopeGlobal, Path: "discussions/chat"}))
	assert.False(t, ofAChat(&resource.Resource{Scope: resource.ScopeProject, ScopeID: "p1", Path: "chat"}))
	kind, id := project.target()
	assert.Equal(t, aboutProject, kind)
	assert.Equal(t, "p1", id)
}

// General is open to whom the portal shows chats, and is not there for anybody else.
func TestWhoOpensGeneral(t *testing.T) {
	s := New(Config{})
	_, err := s.opened(t.Context(), placeOfGeneral)
	require.ErrorIs(t, err, errGone)
	pg, err := s.opened(portalperm.WithAccess(t.Context(), persona.PortalAccess{}), placeOfGeneral)
	require.NoError(t, err)
	assert.Equal(t, "General", pg.title)
}

// A file nobody posted is deleted for the person who uploaded it, into that chat.
func TestAFileIsDiscardedByWhoUploadedIt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // a mock
	s := New(Config{DB: db})
	for chat, project := range map[string]string{"general": "", "p1": "p1"} {
		mock.ExpectQuery("FROM portal_thread_uploads").WithArgs("r1", project, "kim@example.com").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
		gone, err := s.Discard(t.Context(), chat, "r1", "kim@example.com")
		require.NoError(t, err)
		assert.False(t, gone, "it is somebody else's")
	}
	mock.ExpectQuery("FROM portal_thread_uploads").WillReturnError(errors.New("no database"))
	_, err = s.Discard(t.Context(), "general", "r1", "kim@example.com")
	require.ErrorContains(t, err, "reading a file nobody posted")
	require.NoError(t, mock.ExpectationsWereMet())
}

// A deployment that keeps no Resources has no files of a chat.
func TestWithNoResourcesAChatHasNoFiles(t *testing.T) {
	s := New(Config{})
	require.NoError(t, s.Erase(t.Context(), "r1"))
	_, _, err := s.Content(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody), "mcp:resource:r1")
	refused, ok := errors.AsType[*threads.RefusedError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, http.StatusServiceUnavailable, refused.Status)
}
