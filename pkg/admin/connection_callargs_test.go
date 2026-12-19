package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs/argchange"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

type auditEvents struct{ events []middleware.AuditEvent }

func (a *auditEvents) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.events = append(a.events, ev)
	return nil
}

func saveConnection(h *Handler, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.WithValue(context.Background(), adminUserKey, &User{Email: "pat@example.com"}),
		http.MethodPut, "/api/v1/admin/connection-instances/"+target, strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// TestKeepCallArgumentsIsAuditedWhenASaveChangesIt holds #3183: a save that
// turns the setting off or on has its own audit row with who did it, and one
// that does not name it leaves it as it was.
func TestKeepCallArgumentsIsAuditedWhenASaveChangesIt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	log := &auditEvents{}
	stored := func(config map[string]any) *platform.ConnectionInstance {
		return &platform.ConnectionInstance{Kind: "api", Name: "translate", Config: config}
	}
	store := &mockConnectionStore{getErr: platform.ErrConnectionNotFound}
	h := NewHandler(Deps{
		Config: testConfig(), ConnectionStore: store, ConfigStore: &mockConfigStore{mode: "database"},
		CallArguments: &argchange.Log{DB: db, Audit: log},
	}, nil)

	w := saveConnection(h, "api/translate", `{"config":{"base_url":"https://api.example.com"}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, log.events, "a new connection keeps its call arguments")

	store.getErr, store.getResult = nil, stored(map[string]any{"base_url": "https://api.example.com"})
	mock.ExpectExec("INSERT INTO connection_call_argument_changes").
		WithArgs("translate", false, "pat@example.com", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	w = saveConnection(h, "api/translate", `{"config":{"base_url":"https://api.example.com","keep_call_arguments":false}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, log.events, 1)
	assert.Equal(t, "translate: Keep call arguments turned off", log.events[0].Purpose)
	assert.Equal(t, "pat@example.com", log.events[0].UserEmail)

	store.getResult = stored(map[string]any{"base_url": "https://api.example.com", "keep_call_arguments": false})
	w = saveConnection(h, "api/translate", `{"config":{"base_url":"https://api.example.com/v2"}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Len(t, log.events, 1)
	assert.Equal(t, false, store.setCalls[len(store.setCalls)-1].Config["keep_call_arguments"], "a save that does not name it keeps it off")

	// Another kind has no such setting.
	w = saveConnection(h, "trino/prod", `{"config":{"host":"trino.example.com","keep_call_arguments":false}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Len(t, log.events, 1)

	// Its secrets no longer open, after a change of the encryption key: the save
	// replaces them, and the setting it does not name stays off.
	store.getErr = errors.New("decrypting connection config: cipher: message authentication failed")
	setting := func() *sqlmock.ExpectedQuery {
		return mock.ExpectQuery("FROM connection_instances").WithArgs("translate", "keep_call_arguments")
	}
	setting().WillReturnRows(sqlmock.NewRows([]string{"setting"}).AddRow([]byte("false")))
	w = saveConnection(h, "api/translate", `{"config":{"base_url":"https://api.example.com","credential":"new"}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, false, store.setCalls[len(store.setCalls)-1].Config["keep_call_arguments"])
	assert.Len(t, log.events, 1)

	// What it was cannot be read, so the save does not happen.
	saves := len(store.setCalls)
	setting().WillReturnError(errors.New("db down"))
	w = saveConnection(h, "api/translate", `{"config":{"base_url":"https://api.example.com"}}`)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Len(t, store.setCalls, saves)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEffectiveConnectionsSayWhetherCallArgumentsAreKept(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	at := time.Date(2026, 12, 18, 14, 14, 0, 0, time.UTC)
	h := NewHandler(Deps{
		Config: testConfig(), ConfigStore: &mockConfigStore{mode: "database"}, CallArguments: &argchange.Log{DB: db},
		ConnectionStore: &mockConnectionStore{instances: []platform.ConnectionInstance{
			{Kind: "api", Name: "translate", Config: map[string]any{"keep_call_arguments": false}},
			{Kind: "api", Name: "crm", Config: map[string]any{}},
			{Kind: "s3", Name: "lake", Config: map[string]any{}},
		}},
	}, nil)
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody))
		return w
	}

	mock.ExpectQuery("FROM connection_call_argument_changes").WillReturnRows(
		sqlmock.NewRows([]string{"connection", "kept", "changed_by", "changed_at"}).AddRow("translate", false, "pat@example.com", at))
	w := get()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body []map[string]any
	require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
	got := map[string]any{}
	for _, c := range body {
		name, _ := c["name"].(string)
		got[name] = c["call_arguments"]
	}
	assert.Equal(t, map[string]any{
		"translate": map[string]any{"kept": false, "changes": []any{
			map[string]any{"kept": false, "by": "pat@example.com", "at": "2026-12-18T14:14:00Z"},
		}},
		"crm":  map[string]any{"kept": true, "changes": []any{}},
		"lake": nil,
	}, got)

	mock.ExpectQuery("FROM connection_call_argument_changes").WillReturnError(errors.New("down"))
	assert.Equal(t, http.StatusInternalServerError, get().Code)
}
