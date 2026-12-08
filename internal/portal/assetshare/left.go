package assetshare

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Removed is what taking a share away did.
type Removed struct {
	Status string `json:"status" example:"revoked"`
	// StillOpens is what still lets the person, or the group, open the asset
	// (#2947): each a phrase that completes "They can still open this: ".
	// Empty when nothing does.
	StillOpens []string `json:"still_opens" example:"the analyst group has access"`
	// Unchecked says what is left could not be read.
	Unchecked bool `json:"unchecked,omitempty"`
}

// Sentence says in words what is left, for an answer an agent relays.
func (r Removed) Sentence() string {
	switch {
	case r.Unchecked:
		return "Whether they can still open it could not be checked."
	case len(r.StillOpens) > 0:
		return "They can still open it: " + strings.Join(r.StillOpens, "; ") + "."
	}
	return "They can no longer open it."
}

// collectionGrants lists the collections whose share opens an asset to a
// person; the Postgres share store answers it.
type collectionGrants interface {
	CollectionsGrantingAsset(ctx context.Context, assetID, userID, email string) ([]string, error)
}

// nobody stands in for an id a person does not have, so that it matches no
// share that has none either.
const nobody = "-"

// After is what is left to the recipient of an asset's share that was just
// revoked. by is who revoked it: a collection they cannot open is not named.
func (s *Service) After(ctx context.Context, revoked portaldomain.Share, by *access.User) Removed {
	out := Removed{Status: "revoked", StillOpens: []string{}}
	all, err := s.cfg.Shares.ListByAsset(ctx, revoked.AssetID)
	if err != nil {
		out.Unchecked = true
		return out
	}
	person, persona := s.recipient(ctx, revoked)
	group := out.addShares(all, revoked, persona)
	if !named(revoked) {
		return out
	}
	held := portaldomain.WithCallerPersona(ctx, persona)
	ids, err := s.granting(held, revoked.AssetID, person)
	if err != nil {
		out.Unchecked = len(out.StillOpens) == 0
		return out
	}
	for _, id := range ids {
		out.add(s.collection(ctx, id, by))
	}
	if len(out.StillOpens) == 0 {
		out.lastLook(held, s, revoked.AssetID, person)
	}
	out.Unchecked = out.Unchecked || (group && len(out.StillOpens) == 0)
	return out
}

// addShares adds the ways the other shares open the asset. group reports that
// a group has access and whether the person is in it is unknown.
func (r *Removed) addShares(all []portaldomain.Share, revoked portaldomain.Share, persona string) (group bool) {
	for _, sh := range all {
		if sh.ID == revoked.ID || !access.IsShareActive(sh) {
			continue
		}
		r.add(way(revoked, sh, persona))
		group = group || (persona == "" && sh.SharedWithPersona != "")
	}
	return group
}

func (r *Removed) add(phrase string) {
	if phrase != "" && !slices.Contains(r.StillOpens, phrase) {
		r.StillOpens = append(r.StillOpens, phrase)
	}
}

// lastLook asks the viewer's own rule, for an access no share explains.
func (r *Removed) lastLook(ctx context.Context, s *Service, assetID string, person *access.User) {
	asset, err := s.cfg.Assets.Get(ctx, assetID)
	if err != nil || asset == nil {
		r.Unchecked = true
		return
	}
	switch {
	case access.OwnsAsset(asset, person):
		r.add("they own it")
	case s.cfg.Access.CanViewAsset(ctx, assetID, asset, person):
		r.add("they have access another way")
	}
}

// way is how a live share opens the asset to the recipient of a revoked one,
// "" when it does not.
func way(revoked, live portaldomain.Share, persona string) string {
	switch {
	case !named(live):
		return "anyone with its link can"
	case sameRecipient(live, revoked):
		return "another share with them is still on"
	case live.SharedWithPersona != "" && personaname.Holds(persona, live.SharedWithPersona):
		return fmt.Sprintf("the %s group has access", live.SharedWithPersona)
	}
	return ""
}

// recipient is the person a share names, and the personas they hold; for a
// persona's share, a person who holds that persona and nothing else.
func (s *Service) recipient(ctx context.Context, share portaldomain.Share) (person *access.User, persona string) {
	person = &access.User{UserID: share.SharedWithUserID, Email: share.SharedWithEmail}
	if share.SharedWithPersona != "" {
		persona = share.SharedWithPersona
	} else if s.cfg.Person != nil {
		if known, p := s.cfg.Person(ctx, share.SharedWithUserID, share.SharedWithEmail); known != nil {
			found := *known
			person, persona = &found, p
		}
	}
	if person.UserID == "" {
		person.UserID = nobody
	}
	return person, persona
}

func (s *Service) granting(ctx context.Context, assetID string, person *access.User) ([]string, error) {
	grants, ok := s.cfg.Shares.(collectionGrants)
	if !ok {
		return nil, nil
	}
	ids, err := grants.CollectionsGrantingAsset(ctx, assetID, person.UserID, person.Email)
	if err != nil {
		return nil, fmt.Errorf("reading the collections: %w", err)
	}
	return ids, nil
}

// collection is a shared collection as by may be told of it.
func (s *Service) collection(ctx context.Context, id string, by *access.User) string {
	if s.cfg.Collections != nil && by != nil {
		c, err := s.cfg.Collections.Get(ctx, id)
		if err == nil && c != nil && (s.cfg.Access.IsAdmin(by) || s.cfg.Access.CanViewCollection(ctx, c, by)) {
			return fmt.Sprintf("the collection %q is shared with them", c.Name)
		}
	}
	return "through a collection"
}
