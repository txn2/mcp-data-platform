package sitecapture

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// AppPeople is which of an application environment's people a platform user
// confirmed they are, and whether that account is signed in there now:
// appidentity.Service.
type AppPeople interface {
	CapturePerson(ctx context.Context, userID, appID, env string) (*appidentity.Person, error)
	CaptureAccount(ctx context.Context, userID, appID, env string) (*appidentity.CaptureAccount, error)
	RemoveCaptureAccount(ctx context.Context, userID, appID, env string) (bool, error)
}

// addresser says where an environment answers: sitesvc.Service.
type addresser interface {
	Address(ctx context.Context, st *site.Site, environment string) string
}

// Account is the application account the caller's captures of an environment
// are drawn as (#3006).
type Account struct {
	// Needed is true for an environment that signs people in through its
	// application. The rest says nothing on any other.
	Needed bool `json:"needed"`
	// Confirmed is true once the caller confirmed their account, and Email,
	// Name and Issuer are that account's.
	Confirmed   bool       `json:"confirmed"`
	Email       string     `json:"email" example:"pat@example.com"`
	Name        string     `json:"name" example:"Pat Lee"`
	Issuer      string     `json:"issuer" example:"https://login.example.com"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	// SignedIn is true while the account is signed in on the environment,
	// which a capture needs.
	SignedIn bool `json:"signed_in"`
	// Address is where to sign in and confirm, "" when the environment has no
	// address.
	Address string `json:"address" example:"https://orders--dev.pages.example.com/_auth/app/capture"`
}

// userOf is the platform user ctx carries, "" for nobody.
func userOf(ctx context.Context) string {
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		return pc.UserID
	}
	return ""
}

// confirmAddress is where a person signs in to the environment and confirms
// the account, "" for an environment with no address.
func (s *Service) confirmAddress(ctx context.Context, st *site.Site, env string) string {
	at, ok := s.sites.(addresser)
	if !ok {
		return ""
	}
	base := at.Address(ctx, st, env)
	if base == "" {
		return ""
	}
	return strings.TrimSuffix(base, "/") + appidentity.PathCapture
}

// signedIn gives ctx the application's person the caller confirmed they are,
// for an environment that signs people in through its application, and draws
// the page as no platform user, as the environment's address shows it. The
// person is handed on in the process alone: neither the renderer nor anything
// recorded is given a session. Any other environment leaves ctx as it is.
func (s *Service) signedIn(ctx context.Context, as *seen, route *site.Route) (context.Context, error) {
	if !route.ApplicationAccess {
		return ctx, nil
	}
	as.viewer, route.Private = nil, true
	if s.People == nil || route.PartOfID == "" || route.PartOfEnvironment == "" {
		return ctx, refused("%s opens to its application's people, and the site is not part of an application environment that signs anyone in, so there is nobody to capture it as.", as.env)
	}
	person, err := s.People.CapturePerson(ctx, userOf(ctx), route.PartOfID, route.PartOfEnvironment)
	switch {
	case errors.Is(err, appidentity.ErrNotConfirmed):
		return ctx, refused("%s signs people in through its application, so it is captured as your account there, and you have not confirmed one. %s", as.env, s.signInAt(ctx, as, "Sign in and confirm it"))
	case errors.Is(err, appidentity.ErrNoSession):
		return ctx, refused("%s signs people in through its application, and the account you confirmed is not signed in there now. %s", as.env, s.signInAt(ctx, as, "Sign in"))
	case err != nil:
		return ctx, fmt.Errorf("reading the application account: %w", err)
	}
	return appidentity.WithCapture(ctx, route.PartOfID, route.PartOfEnvironment, person), nil
}

// signInAt says where a person does what.
func (s *Service) signInAt(ctx context.Context, as *seen, what string) string {
	if at := s.confirmAddress(ctx, as.site, as.env); at != "" {
		return what + " in a browser at " + at + " and capture again."
	}
	return "The environment has no address to sign in at."
}

// appRoute is the environment the caller asks about and what it serves; a
// nil route is an environment that does not sign people in through its
// application.
func (s *Service) appRoute(ctx context.Context, actor sitesvc.Actor, ref, env string) (seen, *site.Route, error) {
	as, err := s.admit(ctx, actor, Request{Site: ref, Environment: env})
	if err != nil {
		return seen{}, nil, err
	}
	route, err := s.routes.RouteEnv(ctx, as.site.Name, as.env)
	if err != nil {
		return seen{}, nil, fmt.Errorf("reading the environment: %w", err)
	}
	if s.People == nil || !route.ApplicationAccess || route.PartOfID == "" || route.PartOfEnvironment == "" {
		return as, nil, nil
	}
	return as, route, nil
}

// Account is the application account the caller's captures of an environment
// are drawn as. It is the caller's own alone: nobody reads another person's.
func (s *Service) Account(ctx context.Context, actor sitesvc.Actor, ref, env string) (*Account, error) {
	as, route, err := s.appRoute(ctx, actor, ref, env)
	if err != nil {
		return nil, err
	}
	if route == nil {
		return &Account{}, nil
	}
	out := &Account{Needed: true, Address: s.confirmAddress(ctx, as.site, as.env)}
	a, err := s.People.CaptureAccount(ctx, userOf(ctx), route.PartOfID, route.PartOfEnvironment)
	if errors.Is(err, appidentity.ErrNotConfirmed) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the application account: %w", err)
	}
	out.Confirmed, out.Email, out.Name, out.Issuer, out.ConfirmedAt, out.SignedIn = true, a.Email, a.Name, a.Issuer, &a.ConfirmedAt, a.SignedIn
	return out, nil
}

// RemoveAccount forgets the account the caller confirmed; their captures of
// the environment are refused until they confirm one again.
func (s *Service) RemoveAccount(ctx context.Context, actor sitesvc.Actor, ref, env string) error {
	_, route, err := s.appRoute(ctx, actor, ref, env)
	if err != nil || route == nil {
		return err
	}
	if _, err := s.People.RemoveCaptureAccount(ctx, userOf(ctx), route.PartOfID, route.PartOfEnvironment); err != nil {
		return fmt.Errorf("removing the application account: %w", err)
	}
	return nil
}
