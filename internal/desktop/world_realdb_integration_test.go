//go:build integration

package desktop

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/desktop/desktoptest"
	"github.com/txn2/mcp-data-platform/internal/desktop/idptest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// clock is a time that a test moves.
type clock struct {
	mu   sync.Mutex
	plus time.Duration
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.plus)
}

func (c *clock) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.plus += d
}

// world is a platform of two replicas on one database, with an identity
// provider.
type world struct {
	t        *testing.T
	db       *sql.DB
	provider *idptest.Provider
	person   *idptest.Person
	clock    *clock
	replicas [2]*replica
	logs     *lockedBuffer
}

type replica struct {
	*httptest.Server
	svc  *Service
	auth *browsersession.Authenticator
	seen []string
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

const sessionTTL = 8 * time.Hour

func newWorld(t *testing.T, change ...func(*Config)) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), clock: &clock{}, logs: &lockedBuffer{}}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(w.logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })
	w.person = &idptest.Person{Subject: "kc-ana", Email: "Ana@example.com", First: "Ana", Last: "Silva", Roles: []string{"analyst"}}
	w.provider = idptest.New(t, w.person)
	key := bytes.Repeat([]byte("k"), 32)
	seal, err := fieldcrypt.NewFieldEncryptor(bytes.Repeat([]byte("e"), 32))
	require.NoError(t, err)

	// Both replicas have the address of the first as the public one.
	var public string
	for i := range w.replicas {
		r := &replica{}
		mux := http.NewServeMux()
		r.Server = httptest.NewServer(mux)
		t.Cleanup(r.Close)
		if i == 0 {
			public = r.URL
			w.provider.Register(public + "/portal/auth/callback")
		}
		cookie := browsersession.CookieConfig{Key: key, TTL: sessionTTL}
		flow, err := browsersession.NewFlow(t.Context(), browsersession.FlowConfig{
			Issuer: w.provider.URL, ClientID: idptest.ClientID, ClientSecret: idptest.ClientSecret,
			RedirectURI: public + "/portal/auth/callback", RoleClaim: "realm_access.roles", Cookie: cookie,
			OnLogin: func(email, _, _, _ string, roles []string, _ *bool) {
				r.seen = append(r.seen, email+" "+strings.Join(roles, ","))
			},
		})
		require.NoError(t, err)
		r.auth = browsersession.NewAuthenticator(cookie)
		cfg := Config{
			DB: w.db, Flow: flow, Auth: r.auth, Seal: fieldcrypt.NewRestFieldEncryptor(seal), Key: key, Enabled: true, PublicURL: public,
			Idle: 30 * 24 * time.Hour, Max: 90 * 24 * time.Hour, Now: w.clock.now,
		}
		for _, c := range change {
			c(&cfg)
		}
		r.svc = New(cfg)
		free := func(h http.HandlerFunc) http.HandlerFunc { return h }
		r.svc.Register(mux, free)
		mux.HandleFunc("/portal/auth/login", flow.LoginHandler)
		mux.HandleFunc("/portal/auth/callback", r.svc.Callback(flow.CallbackHandler, free))
		mux.HandleFunc("/portal/auth/logout", r.svc.Logout(flow.LogoutHandler))
		mux.HandleFunc("/portal/", func(http.ResponseWriter, *http.Request) {})
		mux.HandleFunc("/me", func(w http.ResponseWriter, req *http.Request) {
			info, _ := r.auth.AuthenticateHTTP(req)
			if info == nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(info.Email + " " + strings.Join(info.Roles, ",")))
		})
		w.replicas[i] = r
	}
	return w
}

// at is an address on one of the replicas.
func (w *world) at(i int, path string) string { return w.replicas[i%len(w.replicas)].URL + path }

// turns sends each request of a browser to the next replica.
func (w *world) turns() func(*url.URL) {
	n := 0
	provider, err := url.Parse(w.provider.URL)
	require.NoError(w.t, err)
	return func(u *url.URL) {
		if u.Host != provider.Host {
			u.Host = strings.TrimPrefix(w.replicas[n%2].URL, "http://")
			n++
		}
	}
}

// signedIn signs an app in through a browser, and answers its credential.
func (w *world) signedIn(browser, app *desktoptest.Client) string {
	w.t.Helper()
	attempt := desktoptest.NewAttempt("anas-laptop")
	res := app.Ask(http.MethodPost, w.at(0, "/portal/auth/desktop/session"), map[string]string{"code": w.code(browser, attempt), "verifier": attempt.Verifier})
	require.Equal(w.t, http.StatusOK, res.Status, res.Body)
	return credentialOf(w.t, res)
}

// code is what the app is opened with after a yes in the browser.
func (w *world) code(browser *desktoptest.Client, attempt desktoptest.Attempt) string {
	w.t.Helper()
	require.Equal(w.t, SignInPage, browser.Follow(w.at(0, attempt.Path()), w.turns()))
	q := w.question(browser)
	require.Equal(w.t, stateAsk, q.State, "%+v", q)
	res := browser.Ask(http.MethodPost, w.at(1, "/portal/auth/desktop/confirm"), answer{Token: q.Token})
	require.Equal(w.t, http.StatusOK, res.Status, res.Body)
	var opened Opened
	res.JSON(w.t, &opened)
	link, err := url.Parse(opened.Open)
	require.NoError(w.t, err)
	require.Equal(w.t, attempt.State, link.Query().Get("state"))
	return link.Query().Get("code")
}

func (w *world) question(browser *desktoptest.Client) Question {
	w.t.Helper()
	res := browser.Ask(http.MethodGet, w.at(1, "/portal/auth/desktop/request"), nil)
	require.Equal(w.t, http.StatusOK, res.Status, res.Body)
	var q Question
	res.JSON(w.t, &q)
	return q
}

func (w *world) renew(i int, app *desktoptest.Client, credential string) desktoptest.Answer {
	w.t.Helper()
	return app.Ask(http.MethodPost, w.at(i, "/portal/auth/desktop/renew"), Credentials{Credential: credential})
}

func (w *world) me(i int, c *desktoptest.Client) string {
	w.t.Helper()
	res := c.Ask(http.MethodGet, w.at(i, "/me"), nil)
	if res.Status != http.StatusOK {
		return ""
	}
	return res.Body
}

func (w *world) count(query string, args ...any) (n int) {
	w.t.Helper()
	require.NoError(w.t, w.db.QueryRowContext(context.Background(), query, args...).Scan(&n))
	return n
}

func credentialOf(t *testing.T, res desktoptest.Answer) string {
	t.Helper()
	var c Credentials
	res.JSON(t, &c)
	require.NotEmpty(t, c.Credential, res.Body)
	return c.Credential
}

// refusing makes every person one the platform does not admit.
func refusing(context.Context, *middleware.UserInfo) *middleware.UserInfo { return nil }

// recorded is an audit log that keeps its events.
type recorded struct{ events []middleware.AuditEvent }

func (r *recorded) Log(_ context.Context, ev middleware.AuditEvent) error {
	r.events = append(r.events, ev)
	return nil
}
