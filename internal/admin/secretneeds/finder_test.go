package secretneeds

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/graphcache"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const (
	statesQuery   = "FROM connection_states"
	scriptsQuery  = "FROM scripts s JOIN LATERAL"
	appsQuery     = "FROM application_variables"
	botQuery      = "FROM bot_checks"
	nightlySource = `def main():
    platform.call("api_invoke_endpoint", {"connection": "shop", "method": "GET", "path": "/", "headers": {"A": "{{secret:shop-key}}"}})
`
)

var stateColumns = []string{
	"kind", "name", "state", "reason", "found_at", "answered_at", "tested_at", "test_ok", "test_refused", "test_detail", "test_error", "tested_by",
}

// finder reads a database that answers what the test says, in any order.
func finder(t *testing.T, conns []Connection) (Finder, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "analyst", DisplayName: "Analyst", Roles: []string{"dp_analyst"}}))
	return Finder{DB: db, Personas: reg, Connections: func(context.Context) ([]Connection, error) { return conns, nil }}, mock
}

func TestEverythingThatUsesASecret(t *testing.T) {
	refused, answered := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	f, mock := finder(t, []Connection{
		{Kind: "trino", Name: "ware house", FilledFor: "warehouse", Names: []string{"db-password"}},
		{Kind: "api", Name: "shop", FilledFor: "shop", Names: []string{"shop-key", "shop-key", "totp:shop-mfa", ""}},
	})
	mock.ExpectQuery(statesQuery).WillReturnRows(sqlmock.NewRows(stateColumns).
		AddRow("api", "shop", "auth_failed", "", refused, nil, nil, false, false, "", "", "").
		AddRow("trino", "ware house", "healthy", "", answered, answered, nil, true, false, "", "", ""))
	mock.ExpectQuery(scriptsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "source", "roles"}).
		AddRow("11", "Nightly orders", nightlySource, `{dp_analyst}`))
	mock.ExpectQuery(appsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "value", "sign_in"}).
		AddRow("a1", "storefront", "key={{secret:shop-key}}", false).
		AddRow("a1", "storefront", "{{secret:oidc-client}}", true))
	mock.ExpectQuery(botQuery).WillReturnRows(sqlmock.NewRows([]string{"name", "secret_name"}).AddRow("Contact form", "turnstile"))

	got, err := f.All(t.Context())
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	require.Len(t, got, 5, "an empty name is no secret")

	uses := got["shop-key"]
	kinds, hrefs := make([]string, 0, len(uses)), make([]string, 0, len(uses))
	for _, u := range uses {
		kinds, hrefs = append(kinds, u.Kind), append(hrefs, u.Href)
	}
	assert.Equal(t, []string{KindConnection, KindAutomation, KindApplication}, kinds, "a connection that names it twice is one use")
	assert.Equal(t, []string{"/portal/admin/connections/api/shop", "/portal/automations/11", "/portal/applications/storefront"}, hrefs)
	assert.Equal(t, "/portal/admin/connections/trino/ware%20house", got["db-password"][0].Href)
	assert.True(t, got["db-password"][0].Holds())
	assert.Equal(t, answered, got["db-password"][0].AnsweredAt())
	assert.False(t, got["shop-key"][0].Holds(), "an API reads its secret for every request")
	assert.True(t, got["shop-mfa"][0].AsksForCode())
	assert.Empty(t, got["turnstile"][0].Through(), "a bot check goes through no connection")

	key := secretstore.Secret{Name: "shop-key", Kind: secretstore.KindValue, AllowConnections: []string{"shop"}, AllowPersonas: []string{"finance"}}
	judged := Rules{Personas: f.Personas}.Judge(got["shop-key"], key, nil)
	assert.Equal(t, "acts as Analyst, which may not use it", judged[1].Cannot[0].Text, "the automation runs with its author's persona")
	key.AllowPersonas = nil
	judged = Rules{}.Judge(got["shop-key"], key, nil)
	assert.True(t, judged[0].Refused, "the service refused it")
	assert.Empty(t, judged[1].Cannot)

	signIn := secretstore.Secret{Name: "oidc-client", Kind: secretstore.KindValue}
	assert.Equal(t, "may not sign people in with it", Rules{}.Judge(got["oidc-client"], signIn, nil)[0].Cannot[0].Text)
	signIn.Kind, signIn.AllowConnections = secretstore.KindTOTP, []string{got["oidc-client"][0].Through()}
	assert.Equal(t, "cannot use codes", Rules{}.Judge(got["oidc-client"], signIn, nil)[0].Cannot[0].Text)
	mfa := secretstore.Secret{Name: "shop-mfa", Kind: secretstore.KindValue, AllowConnections: []string{"shop"}}
	script := Use{Kind: KindAutomation, code: true, through: []string{"shop"}}
	assert.Equal(t, "still uses the text for a code, so it has to use {{secret:shop-mfa}} now", Rules{}.Judge([]Use{script}, mfa, nil)[0].Cannot[0].Text)
	bot := secretstore.Secret{Name: "turnstile", AllowConnections: got["turnstile"][0].through, AllowPersonas: []string{"finance"}}
	assert.Equal(t, "serves every visitor, and this secret is only for some personas", Rules{}.Judge(got["turnstile"], bot, nil)[0].Cannot[0].Text)
}

func TestWhatUsesASecretIsAllOrNothing(t *testing.T) {
	answers := map[string]*sqlmock.Rows{
		statesQuery: sqlmock.NewRows(stateColumns), scriptsQuery: sqlmock.NewRows([]string{"id", "name", "source", "roles"}),
		appsQuery: sqlmock.NewRows([]string{"id", "name", "value", "sign_in"}), botQuery: sqlmock.NewRows([]string{"name", "secret_name"}),
	}
	for failing := range answers {
		f, mock := finder(t, nil)
		for query, rows := range answers {
			if query == failing {
				mock.ExpectQuery(query).WillReturnError(errors.New("down"))
				continue
			}
			mock.ExpectQuery(query).WillReturnRows(rows)
		}
		_, err := f.All(t.Context())
		assert.Error(t, err, "a use that is not known would read as a secret nobody uses: "+failing)
	}
	f, _ := finder(t, nil)
	f.Connections = func(context.Context) ([]Connection, error) { return nil, errors.New("no connections") }
	_, err := f.connections(t.Context())
	assert.Error(t, err)
}

func TestAnAnswerThatCannotBeRead(t *testing.T) {
	f, mock := finder(t, nil)
	short := []string{"only"}
	for _, read := range []struct {
		query string
		of    func(context.Context) (Uses, error)
	}{{scriptsQuery, f.automations}, {appsQuery, f.applications}, {botQuery, f.botChecks}} {
		mock.ExpectQuery(read.query).WillReturnRows(sqlmock.NewRows(short).AddRow("x"))
		_, err := read.of(t.Context())
		assert.ErrorContains(t, err, "reading what names a secret", read.query)
		mock.ExpectQuery(read.query).WillReturnRows(sqlmock.NewRows(short).AddRow("x").RowError(0, errors.New("cut off")))
		_, err = read.of(t.Context())
		assert.ErrorContains(t, err, "cut off", read.query)
	}
}

func TestAStepThatWorksItsConnectionOut(t *testing.T) {
	got := Uses{}
	one := Use{Kind: KindAutomation, ID: "1", Name: "Nightly"}
	got.source(asksOf(nightlySource), one)
	got.source(asksOf(`def main():
    for c in ["shop", "crm"]:
        platform.call("api_invoke_endpoint", {"connection": c, "method": "GET", "path": "/", "headers": {"A": "{{secret:shop-key}}"}})
`), one)
	require.Len(t, got["shop-key"], 1)
	assert.Empty(t, got["shop-key"][0].Through(), "it may go anywhere, so nothing is said of one connection")
}

// What a source asks for is kept by its text, so a source that changed is read
// again and the same one is not.
func TestWhatASourceAsksForIsKeptByItsText(t *testing.T) {
	first := asksOf(nightlySource)
	assert.Equal(t, asks{names: []string{"shop-key"}, through: []string{"shop"}}, first)
	assert.Equal(t, first, asksOf(nightlySource))
	changed := strings.ReplaceAll(nightlySource, "shop-key", "till-key")
	assert.Equal(t, []string{"till-key"}, asksOf(changed).names)
	_, kept := inSources.Get(graphcache.KeyOf(changed, nil))
	assert.True(t, kept)
}

// What is read ahead is what the page asks for, so the page reads no source.
func TestReadAheadKeepsWhatThePageAsksFor(t *testing.T) {
	columns := []string{"id", "name", "source", "roles"}
	// What is read is kept for the whole process, so each run has its own source.
	early := strings.ReplaceAll(nightlySource, "shop-key", "read-ahead-"+rand.Text())
	_, kept := inSources.Get(graphcache.KeyOf(early, nil))
	require.False(t, kept)
	f, mock := finder(t, nil)
	mock.ExpectQuery(scriptsQuery).WillReturnRows(sqlmock.NewRows(columns).AddRow("1", "Early", early, `{}`))
	require.NoError(t, f.ReadAhead(t.Context()))
	_, kept = inSources.Get(graphcache.KeyOf(early, nil))
	assert.True(t, kept)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.Error(t, f.ReadAhead(ctx), "a platform that is stopping stops reading")
}
