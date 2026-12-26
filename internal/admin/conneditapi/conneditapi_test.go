package conneditapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/connsave"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

type noToolkits struct{}

func (noToolkits) All() []registry.Toolkit { return nil }

type trail struct{ events []middleware.AuditEvent }

func (l *trail) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

// ask posts body to the route, or gets it without one, and reads the answer into out.
func ask(t *testing.T, cfg Config, path, body string, out any) (status int, text string) {
	t.Helper()
	cfg.Decode = func(_ http.ResponseWriter, r *http.Request, dst any) error {
		if json.NewDecoder(r.Body).Decode(dst) != nil {
			return errors.New("invalid request body")
		}
		return nil
	}
	cfg.Author = func(context.Context) string { return "dana@example.com" }
	cfg.Live = func() []connserved.Live { return []connserved.Live{{Kind: "trino", Name: "warehouse"}} }
	cfg.Redirect = func(*http.Request) string { return "https://portal.example.com/callback" }
	cfg.Save.Toolkits = noToolkits{}
	mux := http.NewServeMux()
	Register(mux, cfg)
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/admin/connection-instances/"+path, strings.NewReader(body)))
	if out != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), out), w.Body.String())
	}
	return w.Code, w.Body.String()
}

func TestWhetherANameIsFree(t *testing.T) {
	name := func(query string) (out NameAnswer) {
		status, _ := ask(t, Config{}, "name-available?"+query, "", &out)
		require.Equal(t, http.StatusOK, status)
		return out
	}
	assert.Equal(t, NameAnswer{Available: true}, name("kind=trino&name=lake"))
	taken := name("kind=trino&name=warehouse")
	assert.False(t, taken.Available)
	assert.Contains(t, taken.Reason, "already exists")
	assert.Contains(t, name("kind=trino&name=Big").Reason, "lowercase letters")
	status, _ := ask(t, Config{}, "name-available?kind=fax&name=lake", "", nil)
	assert.Equal(t, http.StatusBadRequest, status)
}

func TestTheEditorKnowsTheServers(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))
	var out Editor
	status, _ := ask(t, Config{DB: db}, "editor", "", &out)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, Editor{Servers: 3, RedirectURL: "https://portal.example.com/callback"}, out)
	mock.ExpectQuery("SELECT").WillReturnError(errors.New("host=db"))
	status, body := ask(t, Config{DB: db}, "editor", "", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.NotContains(t, body, "host=db")
}

func TestATryIsAnsweredAndRecorded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/in" {
			_, _ = io.WriteString(w, `{"token":"session-token-1"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer right-key" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	log := &trail{}
	cfg := Config{Trail: adminchange.Trail{Audit: log}}
	config := func(key string) string {
		return `{"kind":"api","name":"shop","config":{"base_url":"` + srv.URL + `/v1?key=hush","auth_mode":"bearer","credential":"` + key + `","old_key":1}}`
	}
	var out connsave.Outcome
	status, _ := ask(t, cfg, "check", strings.Replace(config("right-key"), "?key=hush", "", 1), &out)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, connsave.Works, out.State, out.Error)
	assert.Contains(t, strings.Join(out.Warnings, " "), "old_key", "what a save would say is said")
	status, _ = ask(t, cfg, "check", strings.Replace(config("wrong-key"), "?key=hush", "", 1), &out)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, connsave.Refused, out.State)
	assert.Equal(t, http.StatusBadRequest, first(ask(t, cfg, "check", `{"kind":"api","name":"shop","config":{}}`, nil)), "what a save refuses")

	var signIn SignInAnswer
	status, body := ask(t, cfg, "try-sign-in", `{"kind":"api","name":"shop","config":{"base_url":"`+srv.URL+`","auth_mode":"session_login","session_login_url":"`+srv.URL+`/in?key=hush",
		"session_login_body":"{}"}}`, &signIn)
	require.Equal(t, http.StatusOK, status, body)
	require.Len(t, signIn.Places, 1, body)
	assert.Equal(t, "body:token", signIn.Places[0].Source)
	assert.NotContains(t, body, "session-token-1")
	assert.Equal(t, http.StatusBadRequest, first(ask(t, cfg, "try-sign-in", `{"kind":"trino","name":"lake","config":{}}`, nil)))

	require.Len(t, log.events, 5, "each try, the refused ones too")
	said, err := json.Marshal(map[string]any{"events": log.events})
	require.NoError(t, err)
	for _, secret := range []string{"right-key", "wrong-key", "hush", "session-token-1"} {
		assert.NotContains(t, string(said), secret)
	}
	assert.Equal(t, "dana@example.com", log.events[0].UserID)
	assert.Equal(t, strings.TrimPrefix(srv.URL, "http://")+"/v1", log.events[0].Parameters["address"])
	assert.Equal(t, "refused", log.events[1].Parameters["state"])
}

func first(status int, _ string) int { return status }

func TestSettingsOfNoKindAreNotTried(t *testing.T) {
	log := &trail{}
	for _, path := range []string{"check", "try-sign-in"} {
		for _, body := range []string{`{"kind":"fax"}`, `{`} {
			assert.Equal(t, http.StatusBadRequest, first(ask(t, Config{Trail: adminchange.Trail{Audit: log}}, path, body, nil)), path+body)
		}
	}
	assert.Empty(t, log.events)
}

func TestAnUnexpectedFailureIsNotRepeated(t *testing.T) {
	w := httptest.NewRecorder()
	refused(w, errors.New("password=hush"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "hush")
}

// certificateUntil is a certificate of name that ends on the day.
func certificateUntil(t *testing.T, name string, end time.Time) string {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	of := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotBefore: end.AddDate(-1, 0, 0), NotAfter: end}
	der, err := x509.CreateCertificate(rand.Reader, of, of, &private.PublicKey, private)
	require.NoError(t, err)
	return block("CERTIFICATE", der)
}

func block(kind string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
}

func TestWhatAFileIs(t *testing.T) {
	read := func(kind, text string) (out FileFacts, body string) {
		in, err := json.Marshal(File{Kind: kind, Text: text})
		require.NoError(t, err)
		status, body := ask(t, Config{}, "read-file", string(in), &out)
		require.Equal(t, http.StatusOK, status)
		return out, body
	}
	late, early := time.Date(2030, 5, 1, 0, 0, 0, 0, time.UTC), time.Date(2028, 5, 1, 0, 0, 0, 0, time.UTC)
	chain, _ := read("certificate", certificateUntil(t, "portal", late)+block("PRIVATE KEY", []byte("x"))+certificateUntil(t, "ca", early))
	require.True(t, chain.OK, chain.Reason)
	assert.Equal(t, "CN=portal", chain.Subject, "the one that is sent")
	assert.Equal(t, 2, chain.Certificates)
	assert.True(t, chain.NotAfter.Equal(early), "it works until the first of them ends")

	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	ecDER, err := x509.MarshalECPrivateKey(ec)
	require.NoError(t, err)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(ec)
	require.NoError(t, err)
	old, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	for name, text := range map[string]string{"PKCS8": block("PRIVATE KEY", pkcs8), "EC": block("EC PRIVATE KEY", ecDER), "RSA": block("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(old))} {
		got, body := read("key", text)
		assert.True(t, got.OK, name+got.Reason)
		assert.NotContains(t, body, "BEGIN", name)
	}
	for _, tc := range [][3]string{
		{"certificate", "hello", "not a certificate"},
		{"certificate", block("CERTIFICATE", []byte("x")), "is not valid"},
		{"key", certificateUntil(t, "portal", late), "not a private key"},
		{"key", block("ENCRYPTED PRIVATE KEY", pkcs8), "protected with a password"},
		{"key", block("PRIVATE KEY", []byte("x")), "is not valid"},
		{"google_key", "{}", ""},
	} {
		got, _ := read(tc[0], tc[1])
		assert.False(t, got.OK)
		assert.NotEmpty(t, got.Reason)
		assert.Contains(t, got.Reason, tc[2])
	}
	secret, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "shop-1", "client_email": "reader@shop-1.example.com", "private_key_id": "k1",
		"private_key": block("PRIVATE KEY", mustPKCS8(t, old)), "token_uri": "https://oauth2.googleapis.com/token",
	})
	require.NoError(t, err)
	got, body := read("google_key", string(secret))
	require.True(t, got.OK, got.Reason)
	assert.Contains(t, body, "reader@shop-1.example.com")
	assert.NotContains(t, body, "PRIVATE KEY")

	for _, body := range []string{`{"kind":"photo","text":"x"}`, `{`} {
		assert.Equal(t, http.StatusBadRequest, first(ask(t, Config{}, "read-file", body, nil)))
	}
}

func mustPKCS8(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return der
}

func TestTheCatalogsAConnectionCanUse(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	row := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"id", "name", "version", "n", "fits"}) }
	mock.ExpectQuery("FROM api_catalogs").WithArgs(false, "api.example.com").WillReturnRows(row().AddRow("shop", "Shop", "1", 4, true))
	var out CatalogChoices
	status, _ := ask(t, Config{DB: db}, "catalog-choices?kind=api&address=https://user:pw@API.example.com:8443/v1", "", &out)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []CatalogChoice{{ID: "shop", Name: "Shop", Version: "1", Operations: 4, Fits: true}}, out.Items)
	mock.ExpectQuery("FROM api_catalogs").WithArgs(true, "").WillReturnError(errors.New("host=db"))
	status, body := ask(t, Config{DB: db}, "catalog-choices?kind=graphql", "", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.NotContains(t, body, "host=db")
	require.NoError(t, mock.ExpectationsWereMet())

	_, body = ask(t, Config{}, "catalog-choices?kind=api", "", nil)
	assert.JSONEq(t, `{"items":[]}`, body, "a deployment without a database has none")
	assert.Equal(t, http.StatusBadRequest, first(ask(t, Config{}, "catalog-choices?kind=s3", "", nil)))
}
