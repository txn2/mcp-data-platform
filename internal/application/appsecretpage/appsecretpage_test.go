package appsecretpage_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsecret"
	"github.com/txn2/mcp-data-platform/internal/application/appsecretpage"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

func served(t *testing.T, change func(*appsecretpage.Config)) func(query string) (int, map[string]any) {
	t.Helper()
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	cfg := appsecretpage.Config{
		Actor: func(*http.Request) *application.Actor { return &application.Actor{Email: "dana@example.com"} },
		Panel: func(_ context.Context, actor application.Actor, ref string) (appsecret.Panel, error) {
			assert.Equal(t, "dana@example.com shop", actor.Email+" "+ref)
			return appsecret.Panel{Prefix: "app/shop/", Version: "v1", Connections: []string{"supplier-api", "old-shop"}, Secrets: []secretstore.AppSecret{
				{Secret: "token", Person: "kim@example.com", SetAt: at.Add(time.Hour)}, {Secret: "account", SetAt: at}, {Secret: "token", Person: "Ana@example.com", SetAt: at},
			}}, nil
		},
		Names: func(_ context.Context, emails []string) (map[string]string, error) {
			assert.ElementsMatch(t, []string{"kim@example.com", "ana@example.com"}, emails)
			return map[string]string{"kim@example.com": "Kim Park"}, nil
		},
		Reaches: func(context.Context, application.Actor) []string { return []string{"supplier-api"} },
	}
	if change != nil {
		change(&cfg)
	}
	mux := http.NewServeMux()
	appsecretpage.Mount(mux, func(h http.Handler) http.Handler { return h }, cfg)
	return func(query string) (int, map[string]any) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/portal/applications/shop/secrets/"+query, http.NoBody))
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
}

func listOf(get func(string) (int, map[string]any)) func(string) (int, map[string]any) {
	return func(query string) (int, map[string]any) { return get("list?" + query) }
}

func secretsIn(out map[string]any) []string {
	items, _ := out["items"].([]any)
	names := make([]string, 0, len(items))
	for _, i := range items {
		row, _ := i.(map[string]any)
		names = append(names, fmt.Sprintf("%v/%v", row["secret"], row["person"]))
	}
	return names
}

func TestList(t *testing.T) {
	get := listOf(served(t, nil))
	code, out := get("")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"account/", "token/Ana@example.com", "token/kim@example.com"}, secretsIn(out))
	assert.Equal(t, []any{map[string]any{"name": "supplier-api", "available": true}, map[string]any{"name": "old-shop", "available": false}}, out["connections"])
	assert.Equal(t, "v1", out["version"])

	for query, want := range map[string][]string{
		"f.for=everyone":             {"account/"},
		"f.for=person&sort=-entered": {"token/kim@example.com", "token/Ana@example.com"},
		"q=park":                     {"token/kim@example.com"},
		"f.person=ana@example.com":   {"token/Ana@example.com"},
	} {
		_, out := get(query)
		assert.Equal(t, want, secretsIn(out), query)
	}
	code, _ = get("f.value=x")
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestList_Refused(t *testing.T) {
	code, _ := served(t, func(c *appsecretpage.Config) {
		c.Panel = func(context.Context, application.Actor, string) (appsecret.Panel, error) {
			return appsecret.Panel{}, appsecret.ErrNotAllowed
		}
	})("list")
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = served(t, func(c *appsecretpage.Config) { c.Actor = func(*http.Request) *application.Actor { return nil } })("list")
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = served(t, func(c *appsecretpage.Config) {
		c.Names = func(context.Context, []string) (map[string]string, error) { return nil, errors.New("down") }
	})("list")
	assert.Equal(t, http.StatusInternalServerError, code)
	code, _ = served(t, func(c *appsecretpage.Config) { c.Panel = nil })("list")
	assert.Equal(t, http.StatusNotFound, code)
}

// stored is one secret of each case: whom it is for and where it may be sent.
func stored(context.Context) ([]secretstore.Secret, error) {
	return []secretstore.Secret{
		{Name: "anyone", Kind: secretstore.KindValue, AllowConnections: []string{"supplier-api", "finance"}},
		{Name: "code", Kind: secretstore.KindTOTP, AllowConnections: []string{"supplier-api"}, AllowPersonas: []string{"buyer"}, Waiting: true},
		{Name: "not-reached", Kind: secretstore.KindValue, AllowConnections: []string{"finance"}},
		{Name: "of-others", Description: "marker", Kind: secretstore.KindValue, AllowConnections: []string{"supplier-api"}, AllowPersonas: []string{"seller"}},
	}, nil
}

// The names are those the rule of a request would allow the caller, and the
// counts say nothing of the others.
func TestUsable(t *testing.T) {
	as := func(admin bool) func(string) (int, map[string]any) {
		return served(t, func(c *appsecretpage.Config) {
			c.Stored = stored
			c.PersonaOf = func([]string) string { return "buyer" }
			c.Actor = func(*http.Request) *application.Actor {
				return &application.Actor{Email: "dana@example.com", Admin: admin}
			}
		})
	}
	code, out := as(false)("usable")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{
		map[string]any{"name": "anyone", "kind": "value", "placeholder": "{{secret:anyone}}", "connections": []any{"supplier-api"}, "waiting": false},
		map[string]any{"name": "code", "kind": "totp", "placeholder": "{{totp:code}}", "connections": []any{"supplier-api"}, "waiting": true},
	}, out["items"], "a connection the caller cannot use is not named either")
	assert.InDelta(t, 2, out["all"], 0)
	_, out = as(false)("usable?q=others")
	assert.InDelta(t, 0, out["total"], 0)
	_, out = as(true)("usable")
	assert.InDelta(t, 3, out["total"], 0, "an administrator may use every one, where it may be sent")
	code, _ = as(false)("usable?f.persona=seller")
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestUsable_Refused(t *testing.T) {
	for want, change := range map[int]func(*appsecretpage.Config){
		http.StatusForbidden: func(c *appsecretpage.Config) {
			c.Stored = func(context.Context) ([]secretstore.Secret, error) {
				t.Error("the secrets were read for somebody who does not manage the application")
				return nil, nil
			}
			c.Panel = func(context.Context, application.Actor, string) (appsecret.Panel, error) {
				return appsecret.Panel{}, appsecret.ErrNotAllowed
			}
		},
		http.StatusUnauthorized: func(c *appsecretpage.Config) {
			c.Stored, c.Actor = stored, func(*http.Request) *application.Actor { return nil }
		},
		http.StatusInternalServerError: func(c *appsecretpage.Config) {
			c.Stored = func(context.Context) ([]secretstore.Secret, error) { return nil, errors.New("down") }
		},
		http.StatusNotFound: func(*appsecretpage.Config) {}, // no store of secrets
	} {
		code, _ := served(t, change)("usable")
		assert.Equal(t, want, code)
	}
}
