package platformfeedbackwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/platform/instructions"
)

// TestSealedValues: the values a post is checked against are those under the
// keys the encryption layer seals, nested maps' values included, and nothing
// else in a connection's configuration.
func TestSealedValues(t *testing.T) {
	sealed := fieldcrypt.SensitiveConfigKeyList()[0]
	nested := fieldcrypt.SensitiveNestedMapKeyList()[0]
	got := sealedValues(map[string]any{
		sealed: "s3cret-value", "host": "db.internal", "timeout": 30,
		nested: map[string]any{"Authorization": "Bearer tok-1", "empty": ""},
	})
	slices.Sort(got)
	assert.Equal(t, []string{"Bearer tok-1", "s3cret-value"}, got)
	assert.Equal(t, []string{"tok-2"}, sealedValues(map[string]any{nested: map[string]string{"X-Key": "tok-2", "none": ""}}))
	assert.Empty(t, sealedValues(map[string]any{"host": "db.internal"}))
}

// TestWiringWithoutADatabase: no database is no service, and binding or
// mounting nothing does nothing; a service mounts its routes behind the admin
// wrap.
func TestWiringWithoutADatabase(t *testing.T) {
	p := &platform.Platform{}
	assert.Nil(t, Service(p, nil))
	Bind(p, nil)
	mux := http.NewServeMux()
	Mount(mux, nil, func(h http.Handler) http.Handler { return h }, nil)
	Mount(mux, platformfeedback.New(platformfeedback.Deps{}), nil, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/settings/platform-feedback", http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code, "nothing mounted without a service and the admin API")

	wrapped := false
	Mount(mux, platformfeedback.New(platformfeedback.Deps{}), func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { wrapped = true; h.ServeHTTP(w, r) })
	}, func(*http.Request) string { return "admin@example.com" })
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/settings/platform-feedback", http.NoBody))
	assert.True(t, wrapped, "the routes are served behind the admin wrap")
	assert.Equal(t, http.StatusOK, rec.Code)
}

// TestBindInstallsThePromptGate: binding a service makes the feedback prompts
// and the session-start note follow its settings: given to a persona the
// settings let post, withheld from one they do not (#2885).
func TestBindInstallsThePromptGate(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = db.Close()
		feedbackprompt.SetGate(nil)
		instructions.SetCallerNote(nil)
	})
	raw, _ := json.Marshal(platformfeedback.Settings{Enabled: true, Personas: []string{"analyst"}})
	mock.ExpectQuery("FROM platform_settings").WillReturnRows(
		sqlmock.NewRows([]string{"value", "updated_by", "updated_at"}).AddRow(raw, "admin@example.com", time.Now()))
	svc := platformfeedback.New(platformfeedback.Deps{DB: db, Section: settingsjson.New[platformfeedback.Settings](db, platformfeedback.SectionName)})
	Bind(&platform.Platform{}, svc)

	ctx := context.Background()
	assert.True(t, feedbackprompt.Allowed(ctx, "analyst"))
	assert.False(t, feedbackprompt.Allowed(ctx, "viewer"))
	assert.Equal(t, instructions.TwoLoopsNote, instructions.CallerNote(ctx, &persona.Persona{Name: "analyst"}))
	assert.Empty(t, instructions.CallerNote(ctx, &persona.Persona{Name: "viewer"}))
	assert.NoError(t, mock.ExpectationsWereMet(), "the settings were read once for every check")
}

// TestReachesFeedback: a persona whose tool rules deny manage_feedback, or
// that the registry does not know, is told nothing; a combined name reaches
// it when one of its personas does; with no registry every persona does.
func TestReachesFeedback(t *testing.T) {
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "analyst", Tools: persona.ToolRules{Allow: []string{"*"}}}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "kiosk", Tools: persona.ToolRules{Allow: []string{"*"}, Deny: []string{"manage_*"}}}))
	assert.True(t, reachesFeedback(reg, "analyst"))
	assert.False(t, reachesFeedback(reg, "kiosk"))
	assert.False(t, reachesFeedback(reg, "ghost"))
	assert.True(t, reachesFeedback(reg, "kiosk"+persona.NameSeparator+"analyst"))
	assert.True(t, reachesFeedback(nil, "anyone"))
}
