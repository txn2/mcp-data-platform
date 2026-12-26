//go:build integration

package oauthclientapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/oauthclient"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/oauth"
	oauthpostgres "github.com/txn2/mcp-data-platform/pkg/oauth/postgres"
)

func TestTheListSaysWhoIsSignedInThroughWhat_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	_, err := db.ExecContext(ctx, `INSERT INTO users (email, first_name, last_name, confirmed) VALUES
		('sam@example.com', 'Sam', 'Rivera', true), ('ben@example.com', 'Ben', 'Both', true)`)
	require.NoError(t, err)
	store := people.NewStore(db)
	svc := &people.Service{Store: store, Resolver: people.NewResolver(store), Hold: store.Hold}
	require.NoError(t, svc.Resolver.Reload(ctx))
	_, err = svc.AddAlias(ctx, "ben@example.com", "ben.other@example.com", "sam@example.com")
	require.NoError(t, err)

	server, clients, steps := oauthpostgres.New(db), oauthclient.New(db, []string{"store-tablet"}), undo.New(db)
	require.NoError(t, server.CreateClient(ctx, &oauth.Client{ID: "store-tablet", ClientID: "store-tablet", ClientSecret: "x", Name: "Store tablet", Active: true, CreatedAt: time.Now()}))
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Clients: clients, Enabled: true, People: svc, Author: func(*http.Request) string { return "sam@example.com" },
		Trail: adminchange.Trail{Steps: steps, DB: db},
	})
	call := func(method, path, body, version string, into any) int {
		r := httptest.NewRequest(method, route+path, strings.NewReader(body))
		if version != "" {
			r = r.WithContext(basedon.With(ctx, version))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		if into != nil {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
		}
		return rec.Code
	}

	var made oauthclient.Secret
	require.Equal(t, 201, call("POST", "", `{"name":"Gemini","redirect_uris":["https://gemini.example/cb"]}`, "", &made))
	for id, address := range map[string]string{"a": "ben@example.com", "b": "ben.other@example.com", "c": "ann@example.com"} {
		require.NoError(t, server.SaveRefreshToken(ctx, &oauth.RefreshToken{
			ID: id, Token: id, ClientID: made.ClientID, UserID: id, UserClaims: map[string]any{"email": address}, ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
		}))
	}
	var list List
	require.Equal(t, 200, call("GET", "/list?sort=-people", "", "", &list))
	require.Len(t, list.Clients, 2)
	assert.Equal(t, 2, list.Clients[0].People, "somebody with two addresses counts once")
	assert.NotNil(t, list.Clients[0].LastUsedAt)
	assert.Zero(t, list.Clients[1].People)
	for query, want := range map[string]int{
		"q=rivera": 1, "q=gemini.example": 1, "q=" + made.ClientID: 1, "f.source=configuration": 1, "f.last_used=never": 1, "f.last_used=7d": 1, "f.state=revoked": 0, "f.state=works": 2,
	} {
		require.Equal(t, 200, call("GET", "/list?"+query, "", "", &list), query)
		assert.Equal(t, want, list.Total, query)
	}
	require.Equal(t, 400, call("GET", "/list?f.secret=x", "", "", nil))
	var one One
	require.Equal(t, 200, call("GET", "/"+made.ClientID+"?sort=-name", "", "", &one))
	assert.Equal(t, 2, one.Place.Position)
	assert.Equal(t, "store-tablet", one.Place.Previous)
	require.Equal(t, 404, call("GET", "/gone", "", "", nil))

	var changed Changed
	next := `{"name":"Gemini web","redirect_uris":["https://gemini.example/cb","cursor://example/callback"]}`
	require.Equal(t, 200, call("PUT", "/"+made.ClientID, next, one.Version, &changed))
	assert.NotEqual(t, one.Version, changed.Version)
	assert.Equal(t, 409, call("PUT", "/"+made.ClientID, next, one.Version, nil), "changed since")
	require.NoError(t, undotest.Take(steps, changed.Undo.ID, "sam@example.com"))
	require.Equal(t, 200, call("GET", "/"+made.ClientID, "", "", &one))
	assert.Equal(t, "Gemini", one.Name)
	assert.Equal(t, made.Version, one.Version)

	require.Equal(t, 200, call("PUT", "/"+made.ClientID, next, one.Version, &changed))
	require.Equal(t, 200, call("DELETE", "/"+made.ClientID, "", "", nil))
	require.ErrorIs(t, undotest.Take(steps, changed.Undo.ID, "sam@example.com"), undo.ErrChanged, "a revoked client does not come back")
	require.Equal(t, 200, call("GET", "/list?f.state=revoked", "", "", &list))
	require.Len(t, list.Clients, 1)
	assert.Zero(t, list.Clients[0].People)
	assert.Equal(t, "sam@example.com", list.Clients[0].RevokedBy)
}
