package settingsections

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

type limits struct {
	Days int  `json:"days"`
	Show bool `json:"show"`
}

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

type alerts struct{ told []notification.Payload }

func (*alerts) Check(_ context.Context, r notification.Routing) error {
	if len(r.Channels) > 0 && r.Channels[0] == "off" {
		return &notifyalert.RefusedError{Msg: "The channel off is turned off, so nothing would reach it."}
	}
	if len(r.Channels) > 0 && r.Channels[0] == "broken" {
		return errors.New("password=hunter2 refused")
	}
	return nil
}

func (*alerts) Told(_ context.Context, r notification.Routing) []notifyalert.Told {
	out := make([]notifyalert.Told, 0, len(r.People))
	for _, p := range r.People {
		out = append(out, notifyalert.Told{Email: p, Named: true, Personas: []string{}})
	}
	return out
}

func (a *alerts) Tell(_ context.Context, r notification.Routing, p notification.Payload) int {
	a.told = append(a.told, p)
	return len(r.People)
}

type fixture struct {
	t     *testing.T
	mux   *http.ServeMux
	db    sqlmock.Sqlmock
	log   *auditLog
	sent  *alerts
	saved notification.Routing
}

// admin lets a request with the key through, as the admin routes' own wrap does.
func admin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "admin" {
			httpjson.WriteError(w, http.StatusForbidden, "admin access required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	f := &fixture{t: t, mux: http.NewServeMux(), db: mock, log: &auditLog{}, sent: &alerts{}}
	f.mux.Handle("GET /own/requests", admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteJSON(w, http.StatusOK, limits{Days: 30})
	})))
	f.mux.Handle("GET /own/runs", admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteJSON(w, http.StatusOK, map[string]any{"recipients": f.saved, "warnings": []string{}})
	})))
	f.mux.HandleFunc("GET /own/broken", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	Mount(f.mux, Deps{
		DB: db, Routes: f.mux, Wrap: admin, Actor: func(*http.Request) string { return "dana@example.com" },
		Trail: adminchange.Trail{Audit: f.log}, Alerts: f.sent,
		Channel: func(_ context.Context, name string) error {
			if name == "store-ops" {
				return errors.New(`channel "store-ops": channel_not_found`)
			}
			return nil
		},
		Sections: []Section{
			{
				ID: "access-requests", Name: "Access requests", Key: "access_requests", Path: "/own/requests",
				Usual: limits{Days: 14, Show: true}, Builtin: limits{Days: 14},
				Facts:     func(context.Context) (any, error) { return map[string]int{"waiting": 7}, nil },
				Attention: func(context.Context) (string, error) { return "", errors.New("down") },
			},
			{ID: "channels", Name: "Channels", Key: "channel/", Attention: func(context.Context) (string, error) { return "store-ops did not deliver", nil }},
			{ID: "references", Name: "Link format", Fixed: true, Facts: func(context.Context) (any, error) { return nil, errors.New("down") }},
			{ID: "broken", Name: "Broken", Key: "broken", Path: "/own/broken"},
			{ID: "run-failures", Name: "Failed runs", Key: "script_run_alert", Path: "/own/runs", Alert: true},
		},
	})
	return f
}

func (f *fixture) versions(entries ...[3]string) {
	rows := sqlmock.NewRows([]string{"kind", "key", "id", "changed_by", "changed_at"})
	for i, e := range entries {
		rows.AddRow(configlog.KindSetting, e[0], e[1], e[2], time.Date(2026, 12, 9, 14, 20+i, 0, 0, time.UTC))
	}
	f.db.ExpectQuery("FROM config_changelog").WillReturnRows(rows)
}

func (f *fixture) do(method, target, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(f.t.Context(), method, target, strings.NewReader(body))
	r.Header.Set("X-API-Key", "admin")
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w
}

func TestASectionSaysWhereItsValuesComeFrom(t *testing.T) {
	f := setup(t)
	f.versions([3]string{"access_requests", "412", "jordan@example.com"})
	f.db.ExpectQuery("FROM platform_settings").WithArgs("access_requests").WillReturnRows(sqlmock.NewRows([]string{"key"}).AddRow("days"))
	w := f.do(http.MethodGet, path+"/access-requests", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"id":"access-requests","name":"Access requests","version":"412","changed_by":"jordan@example.com",
		"changed_at":"2026-12-09T14:20:00Z","can_save":true,"settings":{"days":30,"show":false},
		"sources":{"days":"settings","show":"config"},
		"usual":{"days":{"value":14,"source":"default"},"show":{"value":true,"source":"config"}},"facts":{"waiting":7}}`, w.Body.String())
}

func TestAListHasAVersionForEachEntry(t *testing.T) {
	f := setup(t)
	f.versions([3]string{"channel/alerts", "7", "a@example.com"}, [3]string{"channel/store-ops", "9", "b@example.com"}, [3]string{"smtp", "11", "c@example.com"})
	w := f.do(http.MethodGet, path+"/channels", "")
	require.Equal(t, http.StatusOK, w.Code)
	var got View
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Len(t, got.Versions, 2)
	assert.Equal(t, "9", got.Versions["store-ops"].Version)
	assert.Equal(t, "b@example.com", got.ChangedBy)
	assert.Equal(t, configlog.NeverChanged, got.Version)
}

func TestTheListSaysWhatNeedsAttention(t *testing.T) {
	f := setup(t)
	f.versions()
	w := f.do(http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, w.Code)
	var got List
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.Sections, 5)
	assert.Equal(t, 1, got.NeedAttention)
	assert.Empty(t, got.Sections[0].Attention, "a state that could not be read is left out")
	assert.Equal(t, "store-ops did not deliver", got.Sections[1].Attention)
	assert.False(t, got.Sections[2].CanSave)
	assert.Equal(t, whyFixed, got.Sections[2].WhyNot)
	assert.Equal(t, configlog.NeverChanged, got.Sections[0].Version)
}

// One section says the same of itself as the list does (#3502).
func TestASectionSaysWhatNeedsAttention(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, Deps{Routes: mux, Wrap: admin, Sections: []Section{
		{ID: "email", Name: "Email", Attention: func(context.Context) (string, error) { return "The last 4 emails could not be sent", nil }},
		{ID: "maps", Name: "Maps", Attention: func(context.Context) (string, error) { return "", errors.New("down") }},
	}})
	ask := func(section string) View {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path+"/"+section, http.NoBody)
		r.Header.Set("X-API-Key", "admin")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		var got View
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		return got
	}
	assert.Equal(t, "The last 4 emails could not be sent", ask("email").Attention)
	assert.Empty(t, ask("maps").Attention, "the settings are answered without a state that could not be read")
}

func TestWithoutADatabaseNothingCanBeSaved(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, Deps{Routes: mux, Wrap: admin, Sections: []Section{
		{ID: "email", Name: "Email", Key: "smtp", Path: "/not/mounted"},
		{ID: "maps", Name: "Maps", Key: "maps", Path: "/not/mounted", Usual: limits{Days: 3}, Builtin: limits{}},
	}})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path+"/email", http.NoBody)
	r.Header.Set("X-API-Key", "admin")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Settings cannot be changed because this platform has no database")
	assert.Contains(t, w.Body.String(), `"can_save":false`)
	r.URL.Path = path + "/maps"
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	assert.Contains(t, w.Body.String(), `"settings":{"days":3,"show":false}`, "what the configuration file says is in force")
}

// TestASectionOfAFeatureThePlatformRunsWithout: there is no route for it.
func TestASectionOfAFeatureThePlatformRunsWithout(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("FROM config_changelog").WillReturnRows(sqlmock.NewRows([]string{"kind", "key", "id", "changed_by", "changed_at"}))
	mock.ExpectQuery("FROM platform_settings").WillReturnRows(sqlmock.NewRows([]string{"key"}))
	mux := http.NewServeMux()
	Mount(mux, Deps{DB: db, Routes: mux, Wrap: admin, Serves: func(string) bool { return false }, Sections: []Section{
		{ID: "sites", Name: "Sites", Key: "sites", Path: "/not/mounted", Usual: limits{Days: 3}, Builtin: limits{}},
	}})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path+"/sites", http.NoBody)
	r.Header.Set("X-API-Key", "admin")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), whyOff)
	assert.Contains(t, w.Body.String(), `"can_save":false`)
	assert.Contains(t, w.Body.String(), `"settings":{"days":3,"show":false}`)
}

func TestAMemberGetsNoSection(t *testing.T) {
	f := setup(t)
	for _, c := range [][2]string{{http.MethodGet, path}, {http.MethodGet, path + "/channels"}, {http.MethodPost, path + "/run-failures/test"}} {
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), c[0], c[1], http.NoBody))
		assert.Equal(t, http.StatusForbidden, w.Code, c[1])
	}
	assert.Empty(t, f.sent.told)
}

func TestWhatCannotBeRead(t *testing.T) {
	f := setup(t)
	assert.Equal(t, http.StatusNotFound, f.do(http.MethodGet, path+"/external-accounts", "").Code)
	f.versions()
	w := f.do(http.MethodGet, path+"/references", "")
	assert.Contains(t, w.Body.String(), `"facts_failed":true`, "the settings are answered without the figures")
	f.versions()
	f.db.ExpectQuery("FROM platform_settings").WillReturnRows(sqlmock.NewRows([]string{"key"}))
	assert.Equal(t, http.StatusInternalServerError, f.do(http.MethodGet, path+"/broken", "").Code)
	f.db.ExpectQuery("FROM config_changelog").WillReturnError(errors.New("down"))
	assert.Equal(t, http.StatusInternalServerError, f.do(http.MethodGet, path, "").Code)
}

func TestATestSaysWhoWasTold(t *testing.T) {
	f := setup(t)
	f.saved = notification.Routing{People: []string{"alex@example.com", "noah@example.com"}, Channels: []string{"store-ops", "alerts"}}
	w := f.do(http.MethodPost, path+"/run-failures/test", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got TestResult
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Len(t, got.People, 2)
	assert.Equal(t, 1, got.ChannelsSent)
	assert.Equal(t, []ChannelTest{{Name: "store-ops", Reason: "channel_not_found"}, {Name: "alerts", Sent: true}}, got.Channels)
	require.Len(t, f.sent.told, 1)
	assert.Equal(t, "Test: Failed runs", f.sent.told[0].Document.Title)
	assert.Equal(t, notification.DocumentTest, f.sent.told[0].Document.Type)
	require.Len(t, f.log.events, 1)
	assert.Equal(t, "dana@example.com", f.log.events[0].UserEmail)
	assert.False(t, f.log.events[0].Success, "a channel refused it")
}

func TestATestOfRecipientsNotSavedYet(t *testing.T) {
	f := setup(t)
	w := f.do(http.MethodPost, path+"/run-failures/test", `{"recipients":{"people":["priya@example.com"]}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "priya@example.com")
	for body, c := range map[string]struct {
		status int
		says   string
	}{
		`{`: {http.StatusBadRequest, "not valid JSON"}, `{"recipients":{"people":["nobody"]}}`: {http.StatusBadRequest, "nobody"},
		`{"recipients":{"channels":["off"]}}`:    {http.StatusBadRequest, "The channel off is turned off"},
		`{"recipients":{"channels":["broken"]}}`: {http.StatusInternalServerError, "No test was sent."},
		`{}`:                                     {http.StatusBadRequest, "This alert has no recipients"},
	} {
		w := f.do(http.MethodPost, path+"/run-failures/test", body)
		assert.Equal(t, c.status, w.Code, body)
		assert.Contains(t, w.Body.String(), c.says)
		assert.NotContains(t, w.Body.String(), "hunter2")
	}
	assert.Equal(t, http.StatusNotFound, f.do(http.MethodPost, path+"/channels/test", "").Code)
	assert.Len(t, f.sent.told, 1)
}

// Logs are kept among the groups of attributes, and are a section of their own
// (#3712): a change of one is not told of the other.
func TestASectionInsideAnotherIsItsOwn(t *testing.T) {
	groups, logs := Section{Key: "attribute_group/", Except: "attribute_group/log/"}, Section{Key: "attribute_group/log/"}
	assert.True(t, groups.holds("attribute_group/client"))
	assert.False(t, groups.holds("attribute_group/log/time"))
	assert.True(t, logs.holds("attribute_group/log/time"))
	assert.False(t, logs.holds("attribute_group/client"))
	assert.False(t, (&Section{}).holds("maps"))
}
