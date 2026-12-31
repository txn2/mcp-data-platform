package accessreqwire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// siteService is what a request for a site reads and writes (#3535).
type siteService interface {
	Find(ctx context.Context, ref string) (*site.Site, error)
	PermissionsOf(ctx context.Context, actor sitesvc.Actor, st *site.Site) (sitesvc.Permissions, error)
	Grants(ctx context.Context, actor sitesvc.Actor, ref string) ([]site.Grant, error)
	Changed(ctx context.Context, actor sitesvc.Actor, siteID string, changes ...site.Change)
}

// siteAccess gives and takes back what a request for a site asks for.
type siteAccess struct {
	sites   siteService
	address func(st *site.Site, env string) string
	isAdmin func([]string) bool
}

// sitesOf is nil on a deployment without sites.
func sitesOf(p *platform.Platform, isAdmin func([]string) bool) *siteAccess {
	if p.Endpoints() == nil || p.Endpoints().Sites == nil {
		return nil
	}
	svc := p.Endpoints().Sites.Service
	return &siteAccess{
		sites: svc, isAdmin: isAdmin,
		address: func(st *site.Site, env string) string { return svc.Addressing().PagesAddress(st, env) },
	}
}

// target is the site as a request names it.
func (s *siteAccess) target(ctx context.Context, id string) *accessreq.Target {
	if s == nil {
		return nil
	}
	st, err := s.sites.Find(ctx, id)
	if err != nil {
		return nil
	}
	return &accessreq.Target{Name: st.Name, OwnerEmail: st.OwnerEmail}
}

// actor is a person as the sites know them.
func (s *siteAccess) actor(u *access.User) sitesvc.Actor {
	return sitesvc.Actor{Email: u.Email, Admin: s.isAdmin(u.Roles), EmailUnverified: u.UnverifiedEmail != ""}
}

// managedBy says of each person whether they manage the site now, and so say
// who opens it.
func (s *siteAccess) managedBy(ctx context.Context, id string) func(u *access.User) bool {
	if s == nil {
		return nobody
	}
	st, err := s.sites.Find(ctx, id)
	if err != nil {
		return nobody
	}
	return func(u *access.User) bool {
		p, err := s.sites.PermissionsOf(ctx, s.actor(u), st)
		return err == nil && p.Manage
	}
}

// link is where the environment that was asked for opens.
func (s *siteAccess) link(ctx context.Context, id, env string) string {
	if s == nil {
		return ""
	}
	st, err := s.sites.Find(ctx, id)
	if err != nil {
		return ""
	}
	return s.address(st, env)
}

// siteGrant is what an approval gave, kept as the request's share id so that
// it can be taken back: the environments of the view grant now, and those it
// had before, nil for somebody who had none.
type siteGrant struct {
	Site   string   `json:"site"`
	Email  string   `json:"email"`
	Before []string `json:"before"`
	Now    []string `json:"now"`
}

// siteGrantPrefix tells the id of a siteGrant from a share's.
const siteGrantPrefix = "site-grant:"

// share lets the requester view the environment they asked for, beside those
// they view already, on the transaction of the answer; after writes it into
// the site's history. Somebody who has more keeps it. Grants refuses anybody
// who does not manage the site now.
func (s *siteAccess) share(ctx context.Context, on undo.Execer, by *access.User, req *accessreq.Request) (shareID string, after func(), err error) {
	actor := s.actor(by)
	grants, err := s.sites.Grants(ctx, actor, req.TargetID)
	if err != nil {
		return "", nil, fmt.Errorf("reading who opens the site: %w", err)
	}
	st, err := s.sites.Find(ctx, req.TargetID)
	if err != nil {
		return "", nil, fmt.Errorf("reading the site: %w", err)
	}
	switch {
	case st.Environment(req.Environment) == nil:
		return "", nil, accessreq.ErrNoEnvironment
	case strings.EqualFold(st.OwnerEmail, req.RequesterEmail):
		return "", nil, nil // the site is theirs since
	}
	give, has := toGive(grants, req)
	if has {
		return "", nil, nil // they have it since
	}
	if _, err := on.ExecContext(ctx,
		`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ($1, $2, 'view', $3, $4)
		 ON CONFLICT (site_id, email, persona) DO UPDATE
		    SET environments = EXCLUDED.environments, granted_by = EXCLUDED.granted_by, created_at = NOW()`,
		give.Site, give.Email, pq.StringArray(give.Now), by.Email); err != nil {
		return "", nil, fmt.Errorf("giving access to the site: %w", err)
	}
	raw, err := json.Marshal(give)
	if err != nil {
		return "", nil, fmt.Errorf("keeping what was given: %w", err)
	}
	return siteGrantPrefix + string(raw), func() {
		s.sites.Changed(ctx, actor, give.Site, site.ShareChange(site.ActionShared, &site.Grant{Email: give.Email, Level: site.LevelView, Environments: give.Now}))
	}, nil
}

// toGive is what an approval gives beside the grants there are; has is that the
// requester opens the environment already.
func toGive(grants []site.Grant, req *accessreq.Request) (give siteGrant, has bool) {
	give = siteGrant{Site: req.TargetID, Email: site.NormalizeEmail(req.RequesterEmail), Now: []string{req.Environment}}
	for i := range grants {
		g := &grants[i]
		if g.Email != give.Email || g.Persona != "" {
			continue
		}
		if g.Level == site.LevelManage || g.Opens(req.Environment) {
			return give, true
		}
		give.Before = g.Environments
		give.Now = append(slices.Clone(g.Environments), req.Environment)
	}
	return give, false
}

// unshareSite takes back what share gave, unless it was changed since.
func unshareSite(ctx context.Context, on undo.Execer, id string) (bool, error) {
	var g siteGrant
	if err := json.Unmarshal([]byte(strings.TrimPrefix(id, siteGrantPrefix)), &g); err != nil {
		return false, errors.New("what was given cannot be read")
	}
	statement := `DELETE FROM site_grants WHERE site_id = $1 AND email = $2 AND persona = '' AND level = 'view' AND environments = $3`
	args := []any{g.Site, g.Email, pq.StringArray(g.Now)}
	if g.Before != nil {
		statement = `UPDATE site_grants SET environments = $4 WHERE site_id = $1 AND email = $2 AND persona = '' AND level = 'view' AND environments = $3`
		args = append(args, pq.StringArray(g.Before))
	}
	return changedOne(on.ExecContext(ctx, statement, args...))
}
