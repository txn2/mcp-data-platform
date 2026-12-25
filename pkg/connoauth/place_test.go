package connoauth

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/authevents"
)

func TestWhereASignInMayBeUsed(t *testing.T) {
	home := Config{TokenURL: "https://id.example.com/token", SentTo: []string{"http://api.example.com/v1", "files.example.com"}, CABundlePEM: "one"}
	place := home.Place()
	assert.NotContains(t, place, "one", "the certificates are kept as a fingerprint")
	for name, tc := range map[string]struct {
		change func(*Config)
		holds  bool
	}{
		"nothing":                 {func(*Config) {}, true},
		"another path":            {func(c *Config) { c.SentTo[0] = "http://API.example.com:80/v2"; c.TokenURL += "/v2" }, true},
		"https":                   {func(c *Config) { c.SentTo[0] = "https://api.example.com" }, true},
		"a host less":             {func(c *Config) { c.SentTo = c.SentTo[:1] }, true},
		"no certificates":         {func(c *Config) { c.CABundlePEM = "" }, true},
		"another host":            {func(c *Config) { c.SentTo[0] = "http://other.example.com/v1" }, false},
		"a host more":             {func(c *Config) { c.SentTo = append(c.SentTo, "b.example.com") }, false},
		"another token endpoint":  {func(c *Config) { c.TokenURL = "https://other.example.com/token" }, false},
		"an open token endpoint":  {func(c *Config) { c.TokenURL = "http://id.example.com/token" }, false},
		"other certificates":      {func(c *Config) { c.CABundlePEM = "two" }, false},
		"another sign-in service": {func(c *Config) { c.Registration = &Registration{Issuer: "https://id.other.example"} }, false},
	} {
		now := home
		now.SentTo = append([]string{}, home.SentTo...)
		tc.change(&now)
		assert.Equal(t, tc.holds, now.Holds(place), name)
	}
	assert.True(t, home.Holds(""), "one stored before places were kept")
	assert.False(t, home.Holds("{"))
}

// A sign-in is neither sent nor renewed for another place than it was made for.
func TestASignInIsForItsPlaceAlone(t *testing.T) {
	idp := newFakeIDP(t, func(w http.ResponseWriter, _ *http.Request) {
		writeTokenJSON(w, map[string]any{"access_token": "at2", "refresh_token": "rt2", "expires_in": 3600})
	})
	ctx, store, key := context.Background(), NewMemoryStore(), Key{Kind: KindAPI, Name: "shop"}
	at := func(api string) Config {
		return Config{TokenURL: idp.tokenURL(), ClientID: "c", ClientSecret: "s", SentTo: []string{api}}
	}
	home, moved := NewSource(store, key, at("https://api.example.com")), NewSource(store, key, at("https://api.other.example"))
	require.NoError(t, store.Set(ctx, PersistedToken{Key: key, AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour), Place: home.cfg.Place()}))

	_, err := moved.Token(ctx)
	require.ErrorIs(t, err, ErrNeedsReauth)
	require.ErrorIs(t, moved.Reacquire(ctx), ErrNeedsReauth)
	assert.True(t, moved.Status(ctx).NeedsReauth)
	assert.False(t, moved.Status(ctx).TokenAcquired)
	assert.Zero(t, idp.calls.Load())

	token, err := home.Token(ctx)
	require.NoError(t, err)
	assert.Equal(t, "at", token)
	require.NoError(t, home.Reacquire(ctx))

	// One of an earlier release is given its place by its next renewal.
	require.NoError(t, store.Set(ctx, PersistedToken{Key: key, AccessToken: "at", RefreshToken: "rt"}))
	require.NoError(t, home.Reacquire(ctx))
	_, err = moved.Token(ctx)
	require.ErrorIs(t, err, ErrNeedsReauth)
}

// What the token endpoint answers after the sign-in ended is not kept, and
// takes nothing from one that was made meanwhile.
func TestARenewalDoesNotBringASignInBack(t *testing.T) {
	ctx, key := context.Background(), Key{Kind: KindAPI, Name: "shop"}
	newer := PersistedToken{Key: key, AccessToken: "newer", RefreshToken: "newer", ExpiresAt: time.Now().Add(time.Hour), AuthenticatedAt: time.Now().Add(time.Minute)}
	for name, tc := range map[string]struct {
		status    int
		meanwhile func(Store) error
		left      string
	}{
		"ended":                       {http.StatusOK, func(s Store) error { return s.Delete(ctx, key) }, ""},
		"made again":                  {http.StatusOK, func(s Store) error { return s.Set(ctx, newer) }, "newer"},
		"made again, the old refused": {http.StatusUnauthorized, func(s Store) error { return s.Set(ctx, newer) }, "newer"},
	} {
		store, events := NewMemoryStore(), authevents.NewMemoryStore()
		idp := newFakeIDP(t, func(w http.ResponseWriter, _ *http.Request) {
			assert.NoError(t, tc.meanwhile(store))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"access_token":"late","refresh_token":"late","expires_in":3600}`))
		})
		src := NewSource(store, key, Config{TokenURL: idp.tokenURL(), ClientID: "c", ClientSecret: "s"}).WithEvents(authevents.NewWriter(events, nil))
		require.NoError(t, store.Set(ctx, PersistedToken{Key: key, AccessToken: "at", RefreshToken: "rt", AuthenticatedAt: time.Now()}))
		_, err := src.Token(ctx)
		require.ErrorIs(t, err, ErrNeedsReauth, name)
		row, err := store.Get(ctx, key)
		if tc.left == "" {
			require.ErrorIs(t, err, ErrTokenNotFound, name)
		} else {
			require.NoError(t, err, name)
			assert.Equal(t, tc.left, row.AccessToken, name)
		}
		seen, err := events.List(ctx, authevents.Filter{Kind: key.Kind, Name: key.Name, Limit: 5})
		require.NoError(t, err)
		assert.Empty(t, seen, "%s: nothing was refused, deleted or lost", name)
	}
}

// The refresher ends a sign-in whose connection has another address by now.
func TestTheRefresherEndsALeftOver(t *testing.T) {
	ctx, key := context.Background(), Key{Kind: KindMCP, Name: "shop"}
	store, events := NewMemoryStore(), authevents.NewMemoryStore()
	was := Config{TokenURL: "https://id.example.com/token", SentTo: []string{"https://chat.example.com"}}
	now := Config{TokenURL: was.TokenURL, SentTo: []string{"https://chat.other.example"}}
	require.NoError(t, store.Set(ctx, PersistedToken{Key: key, AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour), Place: was.Place()}))
	rows, err := store.List(ctx)
	require.NoError(t, err)
	r := &Refresher{store: store, configs: oneConfig(now), events: authevents.NewWriter(events, nil), now: time.Now}
	assert.Empty(t, r.processRow(ctx, rows[0]))
	_, err = store.Get(ctx, key)
	require.ErrorIs(t, err, ErrTokenNotFound)
	seen, err := events.List(ctx, authevents.Filter{Kind: key.Kind, Name: key.Name, Limit: 5})
	require.NoError(t, err)
	require.Len(t, seen, 1)
	assert.Equal(t, authevents.TypeTokenDeletedAdmin, seen[0].Type)
}

type oneConfig Config

func (c oneConfig) ResolveConfig(context.Context, Key) (Config, error) { return Config(c), nil }
func (oneConfig) MaxLifetime(context.Context, Key) time.Duration       { return 0 }
