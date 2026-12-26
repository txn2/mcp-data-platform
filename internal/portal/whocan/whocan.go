// Package whocan answers who can open an asset, a collection or a file, and
// why (#3361 to #3364, #3349). It reads the shares the open itself reads. The
// owner and an administrator get names; someone who can change the item gets
// the number, which is what they need before they add to it; nobody else gets
// either.
package whocan

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/lib/pq"
)

// Person is someone who can open the item.
type Person struct {
	Email string `json:"email" example:"jordan@example.com"`
	// Why are the reasons, in words.
	Why []string `json:"why"`
	// Owner is the person the item belongs to.
	Owner bool `json:"owner,omitempty"`
}

// Persona is a persona whose people can open the item.
type Persona struct {
	Name string `json:"name" example:"finance"`
	// People is how many people hold it now.
	People int `json:"people" example:"12"`
}

// Answer is who can open an item.
type Answer struct {
	// Total is how many people can open it, the owner among them, without
	// those only everyone or link lets in.
	Total int `json:"total" example:"14"`
	// Counted is whether the caller is told Total, and Named who they are.
	Counted  bool      `json:"counted"`
	Named    bool      `json:"named"`
	People   []Person  `json:"people"`
	Personas []Persona `json:"personas"`
	// Everyone is everybody who signs in, and Link whoever has the public
	// link.
	Everyone bool `json:"everyone"`
	Link     bool `json:"link"`
}

// Grant is one way into an item.
type Grant struct {
	// Email or UserID is a person, Persona everybody who holds it.
	Email, UserID, Persona string
	// Everyone and Link are a grant to whoever signs in, and to whoever has
	// the link.
	Everyone, Link bool
	// Why is the reason in words.
	Why string
	// Owner is the item's own person.
	Owner bool
}

// Members answers the addresses of the people who hold a persona.
type Members func(ctx context.Context, persona string) []string

// Reader reads who can open what.
type Reader struct {
	DB      *sql.DB
	Members Members
}

// people are those who can open an item, by their addresses.
type people map[string]*Person

func (ps people) add(who string, g Grant) {
	if who = strings.ToLower(strings.TrimSpace(who)); who == "" {
		return
	}
	p := ps[who]
	if p == nil {
		p = &Person{Email: who, Why: []string{}}
		ps[who] = p
	}
	p.Owner = p.Owner || g.Owner
	if !slices.Contains(p.Why, g.Why) {
		p.Why = append(p.Why, g.Why)
	}
}

// inOrder is the owner first, then everybody by address.
func (ps people) inOrder() []Person {
	out := make([]Person, 0, len(ps))
	for _, p := range ps {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b Person) int {
		if a.Owner != b.Owner {
			if a.Owner {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Email, b.Email)
	})
	return out
}

// Of turns grants into an answer. named keeps the people and personas in it.
func (rd Reader) Of(ctx context.Context, grants []Grant, named bool) (*Answer, error) {
	out := &Answer{Counted: true, Named: named, People: []Person{}, Personas: []Persona{}}
	found := people{}
	held := rd.held(ctx, grants)
	for _, g := range grants {
		out.Everyone, out.Link = out.Everyone || g.Everyone, out.Link || g.Link
		if g.Persona == "" {
			found.add(cmp.Or(g.Email, g.UserID), g)
			continue
		}
		if !slices.ContainsFunc(out.Personas, func(p Persona) bool { return p.Name == g.Persona }) {
			out.Personas = append(out.Personas, Persona{Name: g.Persona, People: len(held[g.Persona])})
		}
		for _, email := range held[g.Persona] {
			found.add(email, g)
		}
	}
	if err := rd.dropClosed(ctx, found); err != nil {
		return nil, err
	}
	out.Total = len(found)
	if !named {
		out.Personas = []Persona{}
		return out, nil
	}
	out.People = found.inOrder()
	slices.SortFunc(out.Personas, func(a, b Persona) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// held reads the people of each persona once.
func (rd Reader) held(ctx context.Context, grants []Grant) map[string][]string {
	out := map[string][]string{}
	for _, g := range grants {
		if _, read := out[g.Persona]; read || g.Persona == "" || rd.Members == nil {
			continue
		}
		out[g.Persona] = rd.Members(ctx, g.Persona)
	}
	return out
}

// dropClosed leaves out people an administrator gave no access to the platform.
func (rd Reader) dropClosed(ctx context.Context, found people) error {
	emails := make([]string, 0, len(found))
	for e := range found {
		emails = append(emails, e)
	}
	rows, err := rd.DB.QueryContext(ctx, `SELECT email FROM users WHERE no_access AND email = ANY($1)`, pq.Array(emails))
	if err != nil {
		return fmt.Errorf("reading who has no access: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return fmt.Errorf("reading who has no access: %w", err)
		}
		delete(found, email)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading who has no access: %w", err)
	}
	return nil
}

// shares are the live shares of an item, those of the collections that hold an
// asset among them; $2 is who asks, who is told the name of a collection only
// when it is theirs.
const (
	live = `NOT ps.revoked AND (ps.expires_at IS NULL OR ps.expires_at > NOW())`

	assetShares = `SELECT COALESCE(NULLIF(ps.shared_with_email, ''), (SELECT si.address FROM identity_subjects si WHERE si.subject = ps.shared_with_user_id LIMIT 1), ''), COALESCE(ps.shared_with_user_id, ''), ps.shared_with_persona, ps.access_mode, '' AS via
		FROM portal_shares ps WHERE ps.asset_id = $1 AND $2::text IS NOT NULL AND ` + live + `
		UNION ALL SELECT COALESCE(NULLIF(ps.shared_with_email, ''), (SELECT si.address FROM identity_subjects si WHERE si.subject = ps.shared_with_user_id LIMIT 1), ''), COALESCE(ps.shared_with_user_id, ''), ps.shared_with_persona, ps.access_mode,
			CASE WHEN LOWER(pc.owner_email) = LOWER($2) THEN 'Collection ' || pc.name ELSE 'A collection' END
		FROM portal_shares ps JOIN portal_collections pc ON pc.id = ps.collection_id AND pc.deleted_at IS NULL
		WHERE ` + live + ` AND EXISTS (SELECT 1 FROM portal_collection_sections cs JOIN portal_collection_items ci ON ci.section_id = cs.id
			WHERE cs.collection_id = pc.id AND ci.asset_id = $1)`

	fileShares = `SELECT COALESCE(NULLIF(ps.shared_with_email, ''), (SELECT si.address FROM identity_subjects si WHERE si.subject = ps.shared_with_user_id LIMIT 1), ''), COALESCE(ps.shared_with_user_id, ''), ps.shared_with_persona, ps.access_mode, ''
		FROM portal_shares ps WHERE ps.resource_id = $1 AND $2::text IS NOT NULL AND ` + live

	collectionShares = `SELECT COALESCE(NULLIF(ps.shared_with_email, ''), (SELECT si.address FROM identity_subjects si WHERE si.subject = ps.shared_with_user_id LIMIT 1), ''), COALESCE(ps.shared_with_user_id, ''), ps.shared_with_persona, ps.access_mode, ''
		FROM portal_shares ps WHERE ps.collection_id = $1 AND $2::text IS NOT NULL AND ` + live
)

// Asset is who can open the asset of owner.
func (rd Reader) Asset(ctx context.Context, id, owner, asks string, named bool) (*Answer, error) {
	return rd.shared(ctx, asking{assetShares, id, asks}, []Grant{owned(owner)}, named)
}

// Collection is who can open the collection of owner.
func (rd Reader) Collection(ctx context.Context, id, owner, asks string, named bool) (*Answer, error) {
	return rd.shared(ctx, asking{collectionShares, id, asks}, []Grant{owned(owner)}, named)
}

// File is who can open the file: whom its library lets in, and whom it is
// shared with (#3353).
func (rd Reader) File(ctx context.Context, id, asks string, library []Grant, named bool) (*Answer, error) {
	return rd.shared(ctx, asking{fileShares, id, asks}, library, named)
}

func owned(by string) Grant { return Grant{Email: by, Owner: true, Why: "Owner"} }

// asking is a query of shares, the item and who asks.
type asking struct{ query, id, by string }

func (rd Reader) shared(ctx context.Context, a asking, grants []Grant, named bool) (*Answer, error) {
	rows, err := rd.DB.QueryContext(ctx, a.query, a.id, a.by)
	if err != nil {
		return nil, fmt.Errorf("reading who can open it: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var g Grant
		var mode, via string
		if err := rows.Scan(&g.Email, &g.UserID, &g.Persona, &mode, &via); err != nil {
			return nil, fmt.Errorf("reading who can open it: %w", err)
		}
		g.Everyone, g.Link = mode == "authenticated", mode == "public"
		g.Why = "Shared with them"
		if g.Persona != "" {
			g.Why = "Persona " + g.Persona
		}
		if via != "" {
			g.Why = via
		}
		grants = append(grants, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading who can open it: %w", err)
	}
	return rd.Of(ctx, grants, named)
}
