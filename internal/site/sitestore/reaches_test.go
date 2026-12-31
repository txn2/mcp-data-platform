package sitestore

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReaches(t *testing.T) {
	s, mock := newMock(t)
	columns := []string{"owner", "internal", "by_email", "by_persona", "teams", "id", "name", "env", "level", "managing"}
	mock.ExpectQuery("JOIN site_environments").WillReturnRows(sqlmock.NewRows(columns).
		AddRow("jane@example.com", false, false, true, "{}", "site_a", "shop", "dev", "", "{}").AddRow("jane@example.com", true, false, false, "{}", "site_a", "shop", "prod", "", "{}").
		AddRow("jo@example.com", false, true, false, "{}", "site_b", "docs", "prod", "view", "{}"))
	got, err := s.Reaches(t.Context(), "MO@example.com", "analyst")
	require.NoError(t, err)
	assert.True(t, got["site_a"].Access["dev"].ByPersona)
	assert.True(t, got["site_a"].Access["prod"].InternalView)
	assert.Equal(t, "view", got["site_b"].Level)
	assert.Equal(t, []string{"docs", "jo@example.com"}, []string{got["site_b"].Name, got["site_b"].OwnerEmail})
	_, err = s.Reaches(t.Context(), "", "")
	assert.Error(t, err)
}
