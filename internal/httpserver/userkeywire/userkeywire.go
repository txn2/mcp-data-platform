// Package userkeywire attaches the portal's self-scoped API key routes
// (#1759) to the portal deps, from the platform's key store and its
// authenticator. Extracted from internal/httpserver for its size budget.
package userkeywire

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/apikeyissue"
	"github.com/txn2/mcp-data-platform/internal/httpserver/userkeyhttp"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// Wire attaches the self-scoped API key routes (#1759) to the portal deps, so a person issues and revokes keys against their own account
// from the settings page.
//
// It issues through the same core the admin route does, so a key somebody makes
// for themselves is made by one set of rules. A deployment with no key store,
// or none that can resolve an account, registers nothing rather than offering a
// page whose every action fails.
func Wire(deps *portal.Deps, p *platform.Platform) {
	store := p.APIKeyStore()
	manager := p.APIKeyAuthenticator()
	if store == nil || manager == nil || manager.Principals() == nil {
		return
	}
	if _, noop := store.(*platform.NoopAPIKeyStore); noop {
		return
	}

	api := &userkeyhttp.API{
		Issuer: &apikeyissue.Issuer{
			Manager:    manager,
			Store:      store,
			Principals: manager.Principals(),
			Announce:   p.PublishAPIKeyReload,
		},
		Keys: manager,
		Revoke: func(r *http.Request, storedName string) error {
			if err := store.Delete(r.Context(), storedName); err != nil {
				if errors.Is(err, platform.ErrAPIKeyNotFound) {
					return userkeyhttp.ErrNoSuchKey
				}
				return err
			}
			return nil
		},
		// A key another replica wrote a moment ago is not in this replica's
		// copy yet, and its owner must not be told they have no such key.
		Sync: func(r *http.Request) {
			if err := manager.SyncHashedKeys(r.Context()); err != nil {
				slog.Warn("user api key: reading the key store failed; answering from the copy held",
					"error", logsan.SanitizeForLog(err.Error()))
			}
		},
		// A revoked key stops authenticating from the store on the next
		// request everywhere (#1715); this only brings the copies up.
		Refresh: func(r *http.Request) {
			if err := manager.SyncHashedKeys(r.Context()); err != nil {
				slog.Warn("user api key: re-reading the key store after a revoke failed",
					"error", logsan.SanitizeForLog(err.Error()))
			}
			p.PublishAPIKeyReload()
		},
		Caller: func(r *http.Request) (string, string) {
			if user := portal.GetUser(r.Context()); user != nil {
				return user.Email, user.AuthType
			}
			return "", ""
		},
		FromSession: func(r *http.Request) bool {
			user := portal.GetUser(r.Context())
			return user != nil && user.FromCookie
		},
		Verified: verifiedCaller,
	}
	if db := p.DB(); db != nil {
		stored := apikeystore.NewPostgres(db)
		api.Records = stored.Records
		api.Confirm = func(r *http.Request, name string) error { return confirm(r, stored, name) }
	}
	if rec, ok := manager.Principals().(callerRecorder); ok {
		api.Settle = func(r *http.Request) error { return settle(r, rec) }
	}
	deps.APIKeyRegistrar = api.Register
}

// confirm binds a key of the request's caller to them.
func confirm(r *http.Request, keys *apikeystore.PostgresStore, name string) error {
	user := portal.GetUser(r.Context())
	if user == nil {
		return userkeyhttp.ErrNoSuchKey
	}
	_, _, err := keys.Change(r.Context(), name, apikeystore.Change{Subject: user.UserID, Actor: user.Email})
	if errors.Is(err, apikeystore.ErrNotFound) {
		return userkeyhttp.ErrNoSuchKey
	}
	if err != nil {
		return fmt.Errorf("confirming a key: %w", err)
	}
	return nil
}

// callerRecorder writes a person's sign-in record now. The user directory the
// key manager resolves bound keys through is one (#2279).
type callerRecorder interface {
	Record(ctx context.Context, info *middleware.UserInfo) error
}

// callerInfo is the caller as the authenticator saw them.
func callerInfo(user *portal.User) *middleware.UserInfo {
	return &middleware.UserInfo{
		UserID: user.UserID, Email: user.Email, AuthType: user.AuthType, Roles: user.Roles, Claims: user.Claims,
	}
}

// verifiedCaller reports whether the identity provider verified the address
// the request's caller signed in with.
func verifiedCaller(r *http.Request) bool {
	user := portal.GetUser(r.Context())
	return user != nil && people.Verified(callerInfo(user))
}

// settle records the request's caller, as the authenticator saw them.
func settle(r *http.Request, rec callerRecorder) error {
	user := portal.GetUser(r.Context())
	if user == nil {
		return nil
	}
	return rec.Record(r.Context(), callerInfo(user))
}
