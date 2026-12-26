package appidentity

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// guarded is a client that goes to no address inside the network, as the
// deployed one.
func guarded(t *testing.T) *http.Client {
	t.Helper()
	g, err := egressguard.New(nil)
	require.NoError(t, err)
	return &http.Client{Transport: g.Transport()}
}

// asked counts the requests that reach a server that is no sign-in service.
func asked(t *testing.T) (issuer string, requests *int) {
	t.Helper()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n++
		http.NotFound(w, nil)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &n
}

func TestCheckIssuer(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	at, outcome, err := h.svc.CheckIssuer(ctx, " "+h.idp.srv.URL+"/ ")
	require.NoError(t, err)
	assert.Equal(t, CheckFound, outcome)
	assert.Equal(t, strings.TrimPrefix(h.idp.srv.URL, "http://"), at)

	other, _ := asked(t)
	at, outcome, err = h.svc.CheckIssuer(ctx, other)
	require.NoError(t, err)
	assert.Equal(t, CheckNoAnswer, outcome)
	assert.Empty(t, at)

	for _, issuer := range []string{"", "ftp://files.example.com", "https://u:p@auth.example.com", "https://auth.example.com/" + strings.Repeat("a", maxField)} {
		_, outcome, err = h.svc.CheckIssuer(ctx, issuer)
		assert.ErrorContains(t, err, "issuer:", issuer)
		assert.Empty(t, outcome)
	}
}

// An address inside the network is told as one, and nothing is asked there.
func TestChecks_GoNowhereInsideTheNetwork(t *testing.T) {
	issuer, requests := asked(t)
	svc := New(newMemStore(), fakeSecrets{}, guarded(t), true)

	at, outcome, err := svc.CheckIssuer(context.Background(), issuer)
	require.NoError(t, err)
	assert.Equal(t, CheckPrivate, outcome)
	assert.Empty(t, at)

	outcome, err = svc.CheckClient(context.Background(), owner, Trial{ApplicationID: appID, Issuer: issuer, ClientID: "c", Typed: "typed-secret"})
	require.NoError(t, err)
	assert.Equal(t, CheckPrivate, outcome)
	assert.Zero(t, *requests)
}

// What a sign-in service answers to a code nobody was given says whether it
// takes the client.
func TestCheckClient_SaysWhatTheServiceSaysOfTheClient(t *testing.T) {
	for answer, want := range map[string]string{
		"": CheckWorks, "invalid_client": CheckRefused, "unauthorized_client": CheckRefused, "temporarily_unavailable": CheckUnclear,
	} {
		h := newHarness(t)
		h.idp.tokenErr = answer
		got, err := h.svc.CheckClient(context.Background(), owner, Trial{ApplicationID: appID, Issuer: h.idp.srv.URL, ClientID: "partner-dev", ClientSecret: "partner-oidc"})
		require.NoError(t, err)
		assert.Equal(t, want, got, answer)
		require.Len(t, h.idp.exchange, 1)
		assert.NotEqual(t, h.idp.code, h.idp.exchange[0].Get("code"))
		assert.Empty(t, h.store.sessions, "a test signs nobody in")
	}
}

// A stored secret goes to no service but one the application has saved.
func TestCheckClient_AStoredSecretStaysWithItsService(t *testing.T) {
	h, stranger := newHarness(t), newFakeProvider(t)
	trial := Trial{ApplicationID: appID, Issuer: stranger.srv.URL, ClientID: "partner-dev", ClientSecret: "partner-oidc"}

	got, err := h.svc.CheckClient(context.Background(), owner, trial)
	require.NoError(t, err)
	assert.Equal(t, CheckNotSaved, got)
	assert.Empty(t, stranger.exchange)

	trial.Issuer, trial.ApplicationID = h.idp.srv.URL, "app_other"
	got, err = h.svc.CheckClient(context.Background(), owner, trial)
	require.NoError(t, err)
	assert.Equal(t, CheckNotSaved, got, "saved by another application is not saved by this one")
	assert.Empty(t, h.idp.exchange)

	// A secret the person types is theirs to send, and is not stored.
	trial.Issuer, trial.ClientSecret, trial.Typed = stranger.srv.URL, "", stranger.secret
	got, err = h.svc.CheckClient(context.Background(), owner, trial)
	require.NoError(t, err)
	assert.Equal(t, CheckWorks, got)
	assert.Len(t, stranger.exchange, 1)
	assert.NotContains(t, h.store.providers, key("app_other", ""))
}

func TestCheckClient_Refusals(t *testing.T) {
	h := newHarness(t)
	good := Provider{ApplicationID: appID, Issuer: h.idp.srv.URL, ClientID: "partner-dev", ClientSecret: "partner-oidc"}
	check := func(change func(*Trial)) error {
		p := Trial{Provider: good}
		change(&p)
		_, err := h.svc.CheckClient(context.Background(), application.Actor{Email: "owner@example.com"}, p)
		return err
	}
	assert.ErrorContains(t, check(func(p *Trial) { p.ClientID = "" }), "client_id")
	assert.ErrorContains(t, check(func(p *Trial) { p.ClientSecret = "" }), "client_secret")
	long := strings.Repeat("s", maxField+1)
	err := check(func(p *Trial) { p.Typed = long })
	require.ErrorContains(t, err, "typed_secret")
	assert.NotContains(t, err.Error(), long, "a typed secret is in no answer")

	h.svc.Secrets = fakeSecrets{refuse: errors.New("the persona may not use this secret")}
	assert.ErrorContains(t, check(func(*Trial) {}), "client_secret: the persona may not use this secret")
	assert.Empty(t, h.idp.exchange, "nothing is asked of the service")
}

// A service that is gone when its client is tried is told as no answer.
func TestCheckClient_NoAnswer(t *testing.T) {
	h := newHarness(t)
	trial := Trial{ApplicationID: appID, Issuer: h.idp.srv.URL, ClientID: "partner-dev", ClientSecret: "partner-oidc"}
	_, outcome, err := h.svc.CheckIssuer(context.Background(), trial.Issuer)
	require.NoError(t, err)
	require.Equal(t, CheckFound, outcome)
	h.idp.srv.Close()
	got, err := h.svc.CheckClient(context.Background(), owner, trial)
	require.NoError(t, err)
	assert.Equal(t, CheckNoAnswer, got)
}
