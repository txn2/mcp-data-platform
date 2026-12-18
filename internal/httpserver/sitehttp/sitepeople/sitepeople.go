// Package sitepeople is what the sites layer reads of the people directory.
package sitepeople

import (
	"context"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// DisplayName is the name the directory holds for an email, "" for none.
func DisplayName(ctx context.Context, users user.Store, email string) string {
	if users == nil || email == "" {
		return ""
	}
	u, err := users.Get(ctx, email)
	if err != nil || u == nil {
		return ""
	}
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

// Checks are the site service's reads of the live persona registry: is the
// person at an address external (from the roles the directory recorded at
// their last sign-in), and does a persona a grant names exist. users is read
// at each call, since the directory may be wired after the sites layer.
func Checks(reg *persona.Registry, users func() user.Store) (external func(context.Context, string) bool, exists func(string) bool) {
	external = func(ctx context.Context, email string) bool {
		dir := users()
		if dir == nil {
			return false
		}
		u, err := dir.Get(ctx, email)
		return err == nil && u != nil && reg.IsExternalRoles(u.Roles)
	}
	exists = func(name string) bool {
		_, ok := reg.Get(name)
		return ok
	}
	return external, exists
}

// SignedIn reports whether someone has signed in at email (#3139): the
// directory holds the address and has seen it sign in (last_seen_at). A person an
// administrator added who has never signed in has not. users is read at each
// call, as Checks's is.
func SignedIn(users func() user.Store) func(context.Context, string) bool {
	return func(ctx context.Context, email string) bool {
		dir := users()
		if dir == nil {
			return false
		}
		u, err := dir.Get(ctx, email)
		return err == nil && u != nil && u.LastSeenAt != nil
	}
}
