package sitecapture

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// fakePeople answers as appidentity does for the user, application and
// environment it holds an account of.
type fakePeople struct {
	user, app, env string
	signedIn       bool
	removed        []string
	err            error
}

func (p *fakePeople) holds(user, app, env string) error {
	if p.err != nil {
		return p.err
	}
	if user != p.user || app != p.app || env != p.env {
		return appidentity.ErrNotConfirmed
	}
	return nil
}

func (p *fakePeople) CapturePerson(_ context.Context, user, app, env string) (*appidentity.Person, error) {
	if err := p.holds(user, app, env); err != nil {
		return nil, err
	}
	if !p.signedIn {
		return nil, appidentity.ErrNoSession
	}
	return &appidentity.Person{Issuer: "https://idp.example", Subject: "dana", Email: "dana@partner.example"}, nil
}

func (p *fakePeople) CaptureAccount(_ context.Context, user, app, env string) (*appidentity.CaptureAccount, error) {
	if err := p.holds(user, app, env); err != nil {
		return nil, err
	}
	return &appidentity.CaptureAccount{Issuer: "https://idp.example", Subject: "dana", Email: "dana@partner.example", ConfirmedAt: time.Unix(1, 0), SignedIn: p.signedIn}, nil
}

func (p *fakePeople) RemoveCaptureAccount(_ context.Context, user, app, env string) (bool, error) {
	p.removed = append(p.removed, user+"/"+app+"/"+env)
	return true, p.err
}

func (*fakes) Address(_ context.Context, st *site.Site, env string) string {
	if env == site.EnvProd {
		return ""
	}
	return "https://" + st.Name + "--" + env + ".pages.example"
}

const confirmAt = "https://news--dev.pages.example/_auth/app/capture"

func appFakes() (*fakes, *Service, *fakePeople) {
	f, s := newFakes()
	f.route.ApplicationAccess, f.route.Private = true, true
	f.route.PartOf, f.route.PartOfID, f.route.PartOfEnvironment = "partner", "app_1", "dev"
	p := &fakePeople{user: "sub-pat", app: "app_1", env: "dev", signedIn: true}
	s.People = p
	return f, s, p
}

// TestCapture_AnApplicationsEnvironmentIsDrawnAsTheConfirmedAccount holds
// #3006: the page is drawn as the account the person asking confirmed, as no
// platform user whatever they manage, and the capture's answer names nobody.
func TestCapture_AnApplicationsEnvironmentIsDrawnAsTheConfirmedAccount(t *testing.T) {
	f, s, _ := appFakes()
	var drawnAs, elsewhere *appidentity.Person
	f.during = func(ctx context.Context) {
		drawnAs, elsewhere = appidentity.Captured(ctx, "app_1", "dev"), appidentity.Captured(ctx, "app_1", "prod")
	}
	got, err := s.Capture(as("sub-pat"), pat, Request{Site: "news"})
	require.NoError(t, err)
	require.NotNil(t, drawnAs)
	assert.Equal(t, "dana", drawnAs.Subject)
	assert.Nil(t, elsewhere)
	assert.Nil(t, f.viewers[0], "no platform user is named on the page")
	assert.Equal(t, []string{}, got.Notes)
}

// TestCapture_AnApplicationsEnvironmentRefuses: nobody's account but the
// caller's own, confirmed and signed in now, draws the page, and each refusal
// says where to sign in. Nothing is drawn.
func TestCapture_AnApplicationsEnvironmentRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*fakes, *Service, *fakePeople)
		user string
		env  string
		want string
	}{
		"another person":       {user: "sub-jo", want: "you have not confirmed one. Sign in and confirm it in a browser at " + confirmAt + " and capture again."},
		"signed out":           {set: func(_ *fakes, _ *Service, p *fakePeople) { p.signedIn = false }, want: "is not signed in there now. Sign in in a browser at " + confirmAt},
		"no address":           {env: site.EnvProd, user: "sub-jo", want: "The environment has no address to sign in at."},
		"no application":       {set: func(f *fakes, _ *Service, _ *fakePeople) { f.route.PartOfID = "" }, want: "not part of an application environment"},
		"no sign-in to ask of": {set: func(_ *fakes, s *Service, _ *fakePeople) { s.People = nil }, want: "not part of an application environment"},
	} {
		t.Run(name, func(t *testing.T) {
			f, s, p := appFakes()
			if c.set != nil {
				c.set(f, s, p)
			}
			user := c.user
			if user == "" {
				user = "sub-pat"
			}
			_, err := s.Capture(as(user), pat, Request{Site: "news", Environment: c.env})
			msg := refusal(t, err)
			assert.Contains(t, msg, c.want)
			assert.Contains(t, msg, "application")
			assert.Empty(t, f.drawn)
		})
	}
	_, s, p := appFakes()
	p.err = errors.New("down")
	_, err := s.Capture(as("sub-pat"), pat, Request{Site: "news"})
	require.ErrorContains(t, err, "reading the application account")
	_, err = s.Capture(context.Background(), pat, Request{Site: "news"})
	require.Error(t, err, "a caller with no identity has no account")
}

func TestAccount_IsTheCallersOwn(t *testing.T) {
	f, s, p := appFakes()
	got, err := s.Account(as("sub-pat"), pat, "news", "dev")
	require.NoError(t, err)
	at := time.Unix(1, 0)
	assert.Equal(t, &Account{Needed: true, Confirmed: true, Email: "dana@partner.example", Issuer: "https://idp.example", ConfirmedAt: &at, SignedIn: true, Address: confirmAt}, got)
	got, err = s.Account(as("sub-jo"), pat, "news", "dev")
	require.NoError(t, err)
	assert.Equal(t, &Account{Needed: true, Address: confirmAt}, got)

	require.NoError(t, s.RemoveAccount(as("sub-jo"), pat, "news", "dev"))
	assert.Equal(t, []string{"sub-jo/app_1/dev"}, p.removed, "a person removes their own alone")

	p.err = errors.New("down")
	_, err = s.Account(as("sub-pat"), pat, "news", "dev")
	require.ErrorContains(t, err, "down")
	require.ErrorContains(t, s.RemoveAccount(as("sub-pat"), pat, "news", "dev"), "down")

	f.route.ApplicationAccess = false
	got, err = s.Account(as("sub-pat"), pat, "news", "dev")
	require.NoError(t, err)
	assert.Equal(t, &Account{}, got)
	require.NoError(t, s.RemoveAccount(as("sub-pat"), pat, "news", "dev"))
	f.tree = ""
	_, err = s.Account(as("sub-pat"), pat, "news", "dev")
	require.ErrorIs(t, err, site.ErrNotFound)
	require.ErrorIs(t, s.RemoveAccount(as("sub-pat"), pat, "news", "dev"), site.ErrNotFound)
	f.tree, f.err["route"] = site.TreeSource, errors.New("down")
	_, err = s.Account(as("sub-pat"), pat, "news", "dev")
	require.ErrorContains(t, err, "reading the environment")
}
