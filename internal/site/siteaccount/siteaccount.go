// Package siteaccount says, for a grant to a person, whether anyone has
// signed in to the platform at the address (#3139). A grant is never refused
// for it: sharing before someone's first sign-in is a valid use, and the
// note says when it takes effect. It answers only someone who may change the
// site's sharing, who can already list the people it is shared with.
package siteaccount

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// SignedIn reports whether someone has signed in at an address; nil reports
// no account for anyone, so no answer claims one it cannot know of.
type SignedIn func(ctx context.Context, email string) bool

// Result is a grant as stored, with account_exists and the note for a person.
type Result struct {
	*site.Grant
	AccountExists *bool  `json:"account_exists,omitempty" example:"false"`
	Note          string `json:"note,omitempty" example:"jo@example.org has not signed in to the platform yet. The grant is saved and takes effect the first time that address signs in."`
}

// Answer is what a grant answers: for a person, whether anyone has signed in
// at the address, and the note when no one has; nothing more for a persona.
func Answer(ctx context.Context, signedIn SignedIn, g *site.Grant) *Result {
	out := &Result{Grant: g}
	if g == nil || g.Email == "" {
		return out
	}
	exists := signedIn != nil && signedIn(ctx, g.Email)
	out.AccountExists = &exists
	if !exists {
		out.Note = g.Email + " has not signed in to the platform yet. The grant is saved and takes effect the first time that address signs in. " +
			"Check the spelling if you expected someone who already uses the platform."
	}
	return out
}

// NotSignedIn is the addresses grants name that no one has signed in at yet,
// each once, in the grants' order; [] when there is none.
func NotSignedIn(ctx context.Context, signedIn SignedIn, grants []site.Grant) []string {
	out := []string{}
	for _, g := range grants {
		if g.Email == "" || slices.Contains(out, g.Email) {
			continue
		}
		if signedIn == nil || !signedIn(ctx, g.Email) {
			out = append(out, g.Email)
		}
	}
	return out
}
