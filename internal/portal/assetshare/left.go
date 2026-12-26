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
	// StillOpens is what still lets the person, or the group, open the item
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
		return "Their remaining access could not be checked."
	case len(r.StillOpens) > 0:
		return "They still have access: " + strings.Join(r.StillOpens, "; ") + "."
	}
	return "They no longer have access."
}

// collectionGrants lists the collections whose share opens an asset to a
// person; the Postgres share store answers it.
type collectionGrants interface {
	CollectionsGrantingAsset(ctx context.Context, assetID, userID, email string) ([]string, error)
}

// nobody stands in for an id a person does not have, so that it matches no
// share that has none either.
const nobody = "-"

// After is what is left to the recipient of a share that was just revoked, of
// an asset or of a collection (#3187). by is who revoked it: a collection they
// cannot open is not named.
func (s *Service) After(ctx context.Context, revoked portaldomain.Share, by *access.User) Removed {
	out := Removed{Status: "revoked", StillOpens: []string{}}
	list, id := s.cfg.Shares.ListByAsset, revoked.AssetID
	if revoked.CollectionID != "" {
		list, id = s.cfg.Shares.ListByCollection, revoked.CollectionID
	}
	all, err := list(ctx, id)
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
	if revoked.CollectionID != "" {
		out.ownCollection(held, s, id, person)
	} else if err := out.throughCollections(held, s, id, person, by); err != nil {
		out.Unchecked = len(out.StillOpens) == 0
		return out
	}
	out.Unchecked = out.Unchecked || (group && len(out.StillOpens) == 0)
	return out
}

// throughCollections adds the collections that open the asset to the person,
// and, where nothing has been found, what the viewer's own rule says.
func (r *Removed) throughCollections(ctx context.Context, s *Service, assetID string, person, by *access.User) error {
	ids, err := s.granting(ctx, assetID, person)
	if err != nil {
		return err
	}
	for _, id := range ids {
		r.add(s.collection(ctx, id, by))
	}
	if len(r.StillOpens) == 0 {
		r.lastLook(ctx, s, assetID, person)
	}
	return nil
}

// ownCollection is lastLook for a collection.
func (r *Removed) ownCollection(ctx context.Context, s *Service, id string, person *access.User) {
	if len(r.StillOpens) > 0 {
		return
	}
	coll, err := s.cfg.Collections.Get(ctx, id)
	switch {
	case err != nil || coll == nil:
		r.Unchecked = true
	case coll.OwnerID != "" && coll.OwnerID == person.UserID:
		r.add("they are the owner")
	case s.cfg.Access.CanViewCollection(ctx, coll, person):
		r.add("they have access in another way")
	}
}

// addShares adds the ways the other shares open the item. group reports that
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
		r.add("they are the owner")
	case s.cfg.Access.CanViewAsset(ctx, assetID, asset, person):
		r.add("they have access in another way")
	}
}

// way is how a live share opens the item to the recipient of a revoked one,
// "" when it does not.
func way(revoked, live portaldomain.Share, persona string) string {
	switch {
	case !named(live):
		return "it is available to anyone with the link"
	case sameRecipient(live, revoked):
		return "it is also shared with them separately"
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
	return "it is in a collection shared with them"
}
