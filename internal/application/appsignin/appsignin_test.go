package appsignin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	owner    = "dana@example.com"
	admin    = "admin@example.com"
	stranger = "sam@example.com"
	prod     = "/api/v1/portal/applications/shop/environments/prod/"
	typed    = "typed-by-a-person"
)

var errLost = errors.New("connection lost")

type audit struct{ events []middleware.AuditEvent }

func (a *audit) Log(_ context.Context, e middleware.AuditEvent) error {
	a.events = append(a.events, e)
	return nil
}

// stored is the secrets a sign-in may use.
type stored struct{}

func (stored) UseValue(_ context.Context, name, _, _ string, _ bool) (string, error) {
	if name != "shop-sign-in" {
		return "", fmt.Errorf("secret %q does not exist", name)
	}
	return "stored-value", nil
}

type world struct {
	mux     *http.ServeMux
	mock    sqlmock.Sqlmock
	audit   *audit
	secrets []secretstore.Secret
	// service is a sign-in service, and sent the passwords it was given.
	service *httptest.Server
	sent    []string
	answer  string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	w := &world{mux: http.NewServeMux(), mock: mock, audit: &audit{}, answer: "invalid_grant"}
	w.service = httptest.NewServer(http.HandlerFunc(w.signInService))
	t.Cleanup(w.service.Close)
	shop := &application.Application{ID: "app_1", Name: "shop", OwnerEmail: owner, Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}}}
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, Config{
		DB: db, Audit: w.audit,
		Actor: func(r *http.Request) *application.Actor {
			who := r.Header.Get("Who")
			if who == "" {
				return nil
			}
			return &application.Actor{Email: who, Admin: who == admin, Roles: []string{"role-of-" + who}}
		},
		Find: func(_ context.Context, ref string) (*application.Application, error) {
			if ref != shop.Name {
				return nil, application.ErrNotFound
			}
			return shop, nil
		},
		Service: appidentity.New(appidentity.NewPostgresStore(db), stored{}, w.service.Client(), true),
		Origins: func(_ context.Context, _ *application.Application, env string) []string {
			return []string{"https://shop--" + env + ".pages.example.com"}
		},
		Secrets: func(context.Context) ([]secretstore.Secret, error) {
			if w.secrets == nil {
				return nil, errLost
			}
			return w.secrets, nil
		},
		PersonaOf: func([]string) string { return "analyst" },
	})
	return w
}

func (w *world) signInService(rw http.ResponseWriter, r *http.Request) {
	at := w.service.URL
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		_ = json.NewEncoder(rw).Encode(map[string]string{"issuer": at, "authorization_endpoint": at + "/auth", "token_endpoint": at + "/token", "jwks_uri": at + "/keys"})
	case "/keys":
		_, _ = rw.Write([]byte(`{"keys":[{"kid":"k1","kty":"RSA","use":"sig","n":"sXchTqTYk8ZQ8k0mV3zYk1o2n5JpVt0t0Q3QeJ7F7mE","e":"AQAB"}]}`))
	case "/token":
		_, password, _ := r.BasicAuth()
		_ = r.ParseForm()
		w.sent = append(w.sent, password+r.PostForm.Get("client_secret"))
		rw.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(rw).Encode(map[string]string{"error": w.answer})
	default:
		http.NotFound(rw, r)
	}
}

func (w *world) ask(t *testing.T, r *http.Request, who string, out any) (status int, text string) {
	t.Helper()
	if who != "" {
		r.Header.Set("Who", who)
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	if out != nil {
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), out))
	}
	return rec.Code, rec.Body.String()
}

func get(t *testing.T, path string) *http.Request {
	t.Helper()
	return httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
}

func post(t *testing.T, path, body string) *http.Request {
	t.Helper()
	return httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
}

// saved expects the read of the sign-in services the application has.
func (w *world) saved(issuers ...string) {
	rows := sqlmock.NewRows([]string{
		"application_id", "environment", "issuer", "client_id", "secret", "scopes", "sub", "email", "name", "roles",
		"verified", "session", "idle", "out", "by", "at",
	})
	for _, issuer := range issuers {
		rows.AddRow("app_1", "prod", issuer, "shop", "shop-sign-in", "{openid}", "sub", "email", "name", "", true, 3600, 600, "", owner, time.Now())
	}
	w.mock.ExpectQuery("FROM application_identity_providers").WithArgs("app_1").WillReturnRows(rows)
}

func TestNoRoutesWithoutSignIn(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Config{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, get(t, prod+"sign-in"))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestWhoReadsTheSignIn(t *testing.T) {
	w := newWorld(t)
	for _, path := range []string{"sign-in", "sessions/list"} {
		status, _ := w.ask(t, get(t, prod+path), "", nil)
		assert.Equal(t, http.StatusUnauthorized, status, path)
		status, _ = w.ask(t, get(t, prod+path), stranger, nil)
		assert.Equal(t, http.StatusForbidden, status, path)
		status, _ = w.ask(t, get(t, "/api/v1/portal/applications/gone/environments/prod/"+path), owner, nil)
		assert.Equal(t, http.StatusNotFound, status, path)
		status, text := w.ask(t, get(t, "/api/v1/portal/applications/shop/environments/test/"+path), owner, nil)
		assert.Equal(t, http.StatusNotFound, status, path)
		assert.Contains(t, text, "no environment test")
	}
}

func (w *world) signInReads() {
	w.saved("https://login.example.com")
	w.mock.ExpectQuery("GROUP BY environment").WillReturnRows(sqlmock.NewRows([]string{"env", "n"}).AddRow("dev", 9).AddRow("prod", 41))
	w.mock.ExpectQuery("FROM approval_requests").WithArgs("app_1", "prod").
		WillReturnRows(sqlmock.NewRows([]string{"id", "by", "at"}).AddRow("apr_1", owner, time.Now()))
}

func TestSignIn(t *testing.T) {
	w := newWorld(t)
	use := []string{appidentity.SecretUse}
	w.secrets = []secretstore.Secret{
		{Name: "open", AllowConnections: use},
		{Name: "analysts", AllowConnections: use, AllowPersonas: []string{"analyst"}},
		{Name: "others", AllowConnections: use, AllowPersonas: []string{"finance"}},
		{Name: "for-erp", AllowConnections: []string{"erp"}},
		{Name: "waiting", AllowConnections: use, Waiting: true},
		{Name: "code", AllowConnections: use, Kind: secretstore.KindTOTP},
	}
	w.signInReads()
	var got signIn
	w.ask(t, get(t, prod+"sign-in"), owner, &got)
	assert.Equal(t, []string{"https://shop--prod.pages.example.com" + appidentity.PathCallback}, got.Callbacks)
	assert.Equal(t, []string{"open", "analysts"}, got.Secrets, "only what a save would accept from this person")
	assert.Equal(t, 41, got.SignedIn)
	assert.Equal(t, "apr_1", got.Approval.ID)
	assert.False(t, got.MayCheck)
	assert.NotEqual(t, appidentity.VersionOf(nil), got.Version)

	w.signInReads()
	w.ask(t, get(t, prod+"sign-in"), admin, &got)
	assert.Equal(t, []string{"open", "analysts", "others"}, got.Secrets)
	assert.True(t, got.MayCheck)
	w.signInReads()
	r := get(t, prod+"sign-in")
	w.ask(t, r.WithContext(selfcall.MarkTool(r.Context())), admin, &got)
	assert.False(t, got.MayCheck, "an assistant does not send a typed address anywhere")
}

func TestSignInThatCannotBeRead(t *testing.T) {
	for name, expect := range map[string]func(*world){
		"secrets":  func(w *world) { w.secrets = nil },
		"services": func(w *world) { w.mock.ExpectQuery("identity_providers").WillReturnError(errLost) },
		"sessions": func(w *world) {
			w.saved()
			w.mock.ExpectQuery("GROUP BY environment").WillReturnError(errLost)
		},
		"approvals": func(w *world) {
			w.saved()
			w.mock.ExpectQuery("GROUP BY environment").WillReturnRows(sqlmock.NewRows([]string{"env", "n"}))
			w.mock.ExpectQuery("FROM approval_requests").WillReturnError(errLost)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.secrets = []secretstore.Secret{}
			expect(w)
			status, _ := w.ask(t, get(t, prod+"sign-in"), owner, nil)
			assert.Equal(t, http.StatusInternalServerError, status)
		})
	}
}

// A check sends a request to an address somebody typed, so only a person who
// is an administrator makes one.
func TestWhoChecks(t *testing.T) {
	w := newWorld(t)
	body := `{"issuer":"` + w.service.URL + `","client_id":"shop","typed_secret":"` + typed + `"}`
	for _, path := range []string{"sign-in/check-address", "sign-in/test"} {
		status, _ := w.ask(t, post(t, prod+path, body), stranger, nil)
		assert.Equal(t, http.StatusForbidden, status)
		status, text := w.ask(t, post(t, prod+path, body), owner, nil)
		assert.Equal(t, http.StatusForbidden, status)
		assert.Contains(t, text, "Only administrators can test")
		r := post(t, prod+path, body)
		status, text = w.ask(t, r.WithContext(selfcall.MarkTool(r.Context())), admin, nil)
		assert.Equal(t, http.StatusForbidden, status)
		assert.Contains(t, text, "can be tested only in the portal")
		status, _ = w.ask(t, post(t, prod+path, `{"issuer":`), admin, nil)
		assert.Equal(t, http.StatusBadRequest, status)
	}
	assert.Empty(t, w.sent)
	assert.Empty(t, w.audit.events)
}

func TestCheckAddress(t *testing.T) {
	w := newWorld(t)
	var got checked
	w.ask(t, post(t, prod+"sign-in/check-address", `{"issuer":"`+w.service.URL+`/","typed_secret":"`+typed+`"}`), admin, &got)
	assert.Equal(t, appidentity.CheckFound, got.Outcome)
	assert.NotEmpty(t, got.Host)
	assert.Empty(t, got.Detail)
	assert.Empty(t, w.sent, "looking for a service sends no secret")

	w.ask(t, post(t, prod+"sign-in/check-address", `{"issuer":"`+w.service.URL+`/elsewhere"}`), admin, &got)
	assert.Equal(t, appidentity.CheckNoAnswer, got.Outcome)
	assert.Contains(t, got.Detail, "No sign-in service responded")
	status, _ := w.ask(t, post(t, prod+"sign-in/check-address", `{"issuer":"not an address"}`), admin, nil)
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	require.Len(t, w.audit.events, 3)
	assert.False(t, w.audit.events[2].Success)
}

func TestTestOfAClient(t *testing.T) {
	w := newWorld(t)
	test := func(more string) checked {
		var got checked
		w.ask(t, post(t, prod+"sign-in/test", `{"issuer":"`+w.service.URL+`","client_id":"shop",`+more+`}`), admin, &got)
		return got
	}
	withTyped := `"typed_secret":"` + typed + `"`
	assert.Equal(t, checked{Outcome: appidentity.CheckWorks}, test(withTyped), "a client that is accepted is refused only the code")
	assert.Equal(t, []string{typed}, w.sent)
	w.answer = "invalid_client"
	assert.Contains(t, test(withTyped).Detail, "rejected the client secret")
	w.answer = "server_error"
	assert.Equal(t, appidentity.CheckUnclear, test(withTyped).Outcome)
	for _, e := range w.audit.events {
		assert.NotContains(t, fmt.Sprintf("%+v", e), typed, "a typed secret is kept nowhere")
	}

	w.sent = nil
	w.saved("https://login.example.com")
	got := test(`"client_secret":"shop-sign-in"`)
	assert.Equal(t, appidentity.CheckNotSaved, got.Outcome)
	assert.Empty(t, w.sent, "a stored secret does not go to an address that was only typed")
	w.saved(w.service.URL)
	w.answer = "invalid_grant"
	assert.Equal(t, appidentity.CheckWorks, test(`"client_secret":"shop-sign-in"`).Outcome)
	assert.Equal(t, []string{"stored-value"}, w.sent)
}

var personRow = []string{"id", "name", "email", "subject", "issuer", "created", "seen", "ends"}

func TestSessions(t *testing.T) {
	w := newWorld(t)
	at := time.Now()
	w.mock.ExpectQuery(`^SELECT s\.public_id.*ended_at IS NULL.*ORDER BY lower`).
		WillReturnRows(sqlmock.NewRows(personRow).AddRow("as_1", " Kim Park ", "kim@example.com", "8f2c", "https://login.example.com", at, at, at.Add(time.Hour)))
	w.mock.ExpectQuery(`^SELECT count\(\*\) FROM`).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(1))
	w.mock.ExpectQuery(`GROUPING SETS`).WillReturnRows(sqlmock.NewRows([]string{"part", "value", "n"}).AddRow(-1, "", 1))
	var got people
	w.ask(t, get(t, prod+"sessions/list?sort=name&q=kim"), owner, &got)
	require.Len(t, got.Items, 1)
	assert.Equal(t, "Kim Park", got.Items[0].Name)
	assert.Equal(t, 1, got.Total)

	status, _ := w.ask(t, get(t, prod+"sessions/list?sort=color"), owner, nil)
	assert.Equal(t, http.StatusBadRequest, status)
	w.mock.ExpectQuery(`^SELECT s\.public_id`).WillReturnError(errLost)
	status, _ = w.ask(t, get(t, prod+"sessions/list"), owner, nil)
	assert.Equal(t, http.StatusInternalServerError, status)
	w.mock.ExpectQuery(`^SELECT s\.public_id`).WillReturnRows(sqlmock.NewRows(personRow).AddRow("as_1", "", "", "", "", at, at, at).RowError(0, errLost))
	status, _ = w.ask(t, get(t, prod+"sessions/list"), owner, nil)
	assert.Equal(t, http.StatusInternalServerError, status, "half a list is not the list")
}
