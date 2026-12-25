package guestwire

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/unsubhttp"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
)

const signingKey = "0123456789abcdef0123456789abcdef"

// testPlatform has browser sessions and a public base URL, the two inputs the
// guest links and the unsubscribe link need, unless change takes one away.
func testPlatform(t *testing.T, change func(*platform.Config)) *platform.Platform {
	t.Helper()
	cfg := &platform.Config{}
	cfg.Auth.BrowserSession.Enabled = true
	cfg.Auth.BrowserSession.SigningKey = base64.StdEncoding.EncodeToString([]byte(signingKey))
	cfg.Portal.PublicBaseURL = "https://platform.example.com"
	if change != nil {
		change(cfg)
	}
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

type plainText struct{}

func (plainText) Encrypt(s string) (string, error) { return s, nil }
func (plainText) Decrypt(s string) (string, error) { return s, nil }

func testHandle(t *testing.T) *notifydelivery.Handle {
	t.Helper()
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	h, err := notifydelivery.New(notifydelivery.Config{DB: db, Encryptor: plainText{}})
	require.NoError(t, err)
	t.Cleanup(h.Stop)
	return h
}

func TestSigningKey(t *testing.T) {
	assert.Nil(t, SigningKey(nil))
	assert.Nil(t, SigningKey(testPlatform(t, func(c *platform.Config) { c.Auth.BrowserSession.Enabled = false })))
	assert.Nil(t, SigningKey(testPlatform(t, func(c *platform.Config) { c.Auth.BrowserSession.SigningKey = "%%% not base64" })))
	assert.Equal(t, signingKey, string(SigningKey(testPlatform(t, nil))))
}

type shares struct {
	share *portaldomain.Share
	err   error
}

func (f shares) GetByToken(context.Context, string) (*portaldomain.Share, error) {
	return f.share, f.err
}

func TestResolver(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	info, ok := resolver(shares{share: &portaldomain.Share{
		ID: "sh1", Token: "tok1", AssetID: "a1", CreatedBy: "lena@example.com", SharedWithEmail: "bob@example.com",
		AccessMode: portaldomain.AccessModeRestricted, ExpiresAt: &past, Revoked: true,
	}})(context.Background(), "tok1")
	require.True(t, ok)
	assert.Equal(t, shareguest.ShareInfo{
		ID: "sh1", Token: "tok1", AssetID: "a1", SharedBy: "lena@example.com", RecipientEmail: "bob@example.com",
		Revoked: true, Expired: true, ExpiresAt: &past,
	}, info)
	info, _ = resolver(shares{share: &portaldomain.Share{AccessMode: portaldomain.AccessModePublic}})(context.Background(), "t")
	assert.True(t, info.Public)
	_, ok = resolver(shares{err: errors.New("db down")})(context.Background(), "t")
	assert.False(t, ok)
	_, ok = resolver(shares{})(context.Background(), "t")
	assert.False(t, ok)
}

func TestService_LinksNeedADatabaseAndAMailer(t *testing.T) {
	p := testPlatform(t, nil)
	assert.False(t, Service(p, Deps{Shares: shares{}}).LinksAvailable())
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	assert.True(t, Service(p, Deps{Shares: shares{}, Notify: testHandle(t), DB: db}).LinksAvailable())
}

func TestUnsubscribeURL(t *testing.T) {
	p := testPlatform(t, nil)
	link := UnsubscribeURL(p)("bob@example.com", notification.CategoryComment)
	tok, ok := strings.CutPrefix(link, "https://platform.example.com/portal/notifications/unsubscribe?tok=")
	require.True(t, ok, link)
	tok, ok = strings.CutSuffix(tok, "&c="+notification.CategoryComment)
	require.True(t, ok, link)
	email, ok := unsubhttp.VerifyUnsubToken(shareguest.DeriveKey(SigningKey(p), unsubscribeKeyLabel), tok)
	assert.True(t, ok)
	assert.Equal(t, "bob@example.com", email)
	assert.NotContains(t, UnsubscribeURL(p)("bob@example.com", ""), "&c=", "an email of several kinds names none")
	assert.Nil(t, UnsubscribeURL(testPlatform(t, func(c *platform.Config) { c.Auth.BrowserSession.Enabled = false })))
	assert.Nil(t, UnsubscribeURL(testPlatform(t, func(c *platform.Config) { c.Portal.PublicBaseURL = "" })))
}

func TestMountUnsubscribe(t *testing.T) {
	get := func(mux *http.ServeMux, method string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), method, unsubscribePath+"?tok=garbage", strings.NewReader("List-Unsubscribe=One-Click"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(w, r)
		return w
	}
	mux := http.NewServeMux()
	MountUnsubscribe(mux, testPlatform(t, nil), testHandle(t), "Northwind Data")
	w := get(mux, http.MethodGet)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "This link is not complete - Northwind Data")
	w = get(mux, http.MethodPost)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.NotContains(t, w.Body.String(), "<html", "one click has no page")

	for name, mount := range map[string]func(*http.ServeMux){
		"no key": func(m *http.ServeMux) {
			MountUnsubscribe(m, testPlatform(t, func(c *platform.Config) { c.Auth.BrowserSession.Enabled = false }), testHandle(t), "")
		},
		"no emails": func(m *http.ServeMux) { MountUnsubscribe(m, testPlatform(t, nil), nil, "") },
	} {
		mux := http.NewServeMux()
		mount(mux)
		assert.Equal(t, http.StatusNotFound, get(mux, http.MethodGet).Code, name)
	}
}

type assets struct{ name string }

func (a assets) Get(context.Context, string) (*portaldomain.Asset, error) {
	if a.name == "" {
		return nil, errors.New("gone")
	}
	return &portaldomain.Asset{Name: a.name}, nil
}

type collections struct{}

func (collections) Get(context.Context, string) (*portaldomain.Collection, error) {
	return &portaldomain.Collection{Name: "Monday reports"}, nil
}

// TestItem names what an email's link opens, and only its kind when it cannot
// be read.
func TestItem(t *testing.T) {
	d := Deps{Assets: assets{"Weekly sales"}, Collections: collections{}}
	kind, name := d.item(context.Background(), shareguest.ShareInfo{AssetID: "a"})
	assert.Equal(t, "asset Weekly sales", kind+" "+name)
	kind, name = d.item(context.Background(), shareguest.ShareInfo{CollectionID: "c"})
	assert.Equal(t, "collection Monday reports", kind+" "+name)
	kind, name = Deps{Assets: assets{}}.item(context.Background(), shareguest.ShareInfo{AssetID: "a"})
	assert.Equal(t, "asset ", kind+" "+name)
}

// TestAsking_SaysWhyNot: someone who opens the item already is sent there.
func TestAsking_HasAccess(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	a := asking{accessreq.Deps{
		Store: accessreq.NewStore(db),
		Resolve: func(context.Context, string, string) (accessreq.Target, error) {
			return accessreq.Target{Name: "Weekly sales", OwnerEmail: "lena@example.com"}, nil
		},
		CanOpen: func(_ context.Context, u *access.User, kind, id string) bool {
			return u.UserID == "u1" && kind == "collection" && id == "c1"
		},
	}}
	err = a.Ask(context.Background(), shareguest.ShareInfo{CollectionID: "c1"}, &shareguest.Person{UserID: "u1"}, "")
	assert.ErrorIs(t, err, shareguest.ErrHasAccess)
	a.d.Resolve = func(context.Context, string, string) (accessreq.Target, error) {
		return accessreq.Target{}, accessreq.ErrNotFound
	}
	err = a.Ask(context.Background(), shareguest.ShareInfo{AssetID: "a2"}, &shareguest.Person{UserID: "u2"}, "")
	assert.ErrorIs(t, err, shareguest.ErrGone)
	_, ok := a.Pending(context.Background(), shareguest.ShareInfo{AssetID: "a1"}, &shareguest.Person{UserID: "u2"})
	assert.False(t, ok, "a request that cannot be read is not offered as pending")
}
