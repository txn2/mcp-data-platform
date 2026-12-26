package projectwire

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkundo"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// siteTeams is projects as site access reads them (#2910): how a person
// stands on a team for the access check, and the project reads and audit
// trail a team grant needs.
type siteTeams struct {
	svc *project.Service
	reg *persona.Registry
}

// Standing is how the person a site request is from stands on a team.
func (t siteTeams) Standing(ctx context.Context, projectID, email, roles string) (teamgrant.Standing, error) {
	personas := personaname.Names(roles)
	st, err := t.svc.Standing(ctx, projectID, email, personas, externalPersonas(t.reg, personas))
	if err != nil {
		return teamgrant.Standing{}, err
	}
	return standing(st), nil
}

func standing(st project.Standing) teamgrant.Standing {
	return teamgrant.Standing{ByEmail: st.ByEmail, ByPersona: st.ByPersona, Manages: st.Manages, Role: st.Role}
}

// Stands is Standing for many people, the team read once.
func (t siteTeams) Stands(ctx context.Context, projectID string) (func(email string, personas []string, external bool) teamgrant.Standing, error) {
	stands, err := t.svc.Stands(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return func(email string, personas []string, external bool) teamgrant.Standing {
		return standing(stands(email, personas, external))
	}, nil
}

// actor is a site caller as projects read them.
func (t siteTeams) actor(a sitesvc.Actor) project.Actor {
	personas := personaname.Names(a.Persona)
	if personas == nil {
		personas = []string{}
	}
	email := a.Email
	if a.EmailUnverified {
		email = ""
	}
	return project.Actor{Email: email, Personas: personas, Admin: a.Admin, External: externalPersonas(t.reg, personas)}
}

// Linked is the name of a project the caller sees that links the site.
func (t siteTeams) Linked(ctx context.Context, a sitesvc.Actor, projectID, siteName string) (string, bool) {
	return t.svc.LinkedProject(ctx, t.actor(a), projectID, project.KindSite, siteName)
}

// Reach is who a project's team names, for a caller who sees the project.
func (t siteTeams) Reach(ctx context.Context, a sitesvc.Actor, projectID string) (people, personas []string, ok bool) {
	r, err := t.svc.ReachOf(ctx, t.actor(a), projectID)
	if err != nil {
		return nil, nil, false
	}
	return r.People, r.Personas, true
}

// Count is how many people and personas a project's team names.
func (t siteTeams) Count(ctx context.Context, projectID string) (people, personas int) {
	people, personas, _ = t.svc.CountReach(ctx, projectID)
	return people, personas
}

// Linking is the projects the actor sees that link the site.
func (t siteTeams) Linking(ctx context.Context, a sitesvc.Actor, siteName string) []siteteam.ProjectRef {
	out := []siteteam.ProjectRef{}
	list, err := t.svc.ProjectsOf(ctx, t.actor(a), project.KindSite, siteName)
	if err != nil {
		return out
	}
	for _, p := range list {
		out = append(out, siteteam.ProjectRef{ID: p.ID, Name: p.Name})
	}
	return out
}

// Note records a team grant's change in the project's audit trail. An
// agent's manage_site call is audited as that call already, which is the
// site's row; this is the project's, written for agents too.
func (t siteTeams) Note(ctx context.Context, a sitesvc.Actor, action, projectID string, detail map[string]any) {
	pa := t.actor(a)
	pa.Email = a.Email
	if a.Agent {
		detail = maps.Clone(detail)
		detail["surface"] = "mcp"
	}
	t.svc.Note(ctx, pa, action, projectID, detail)
}

// siteAudit records a team grant removed by an unlink or a project's delete
// as the manage_site revoke it stands for: the site's row.
func siteAudit(log middleware.AuditLogger) func(ctx context.Context, a sitesvc.Actor, siteName string, params map[string]any) {
	return func(ctx context.Context, a sitesvc.Actor, siteName string, params map[string]any) {
		if log == nil {
			return
		}
		p := map[string]any{"command": "revoke"}
		maps.Copy(p, params)
		ev := middleware.AuditEvent{
			ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: sitetool.ToolName, ToolkitKind: "site",
			Source: "project", Transport: "http", Authorized: true, Success: true,
			UserID: a.Email, UserEmail: a.Email, Parameters: p,
		}
		if err := log.Log(ctx, ev); err != nil {
			slog.WarnContext(ctx, "site team grant audit failed", "site", logsan.SanitizeForLog(siteName), "error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

// unlinkedSites removes the team grant on each site a project drops.
func unlinkedSites(teams *siteteam.Service) func(ctx context.Context, actor project.Actor, projectID string, links []project.Link) {
	return func(ctx context.Context, actor project.Actor, projectID string, links []project.Link) {
		for _, l := range links {
			if l.Kind == project.KindSite {
				teams.Unlinked(ctx, onSites(actor), projectID, l.ItemID)
			}
		}
	}
}

// onSites is a project's caller as sites know them.
func onSites(actor project.Actor) sitesvc.Actor {
	return sitesvc.Actor{Email: actor.Email, Persona: strings.Join(actor.Personas, personaname.Separator), Admin: actor.Admin, Agent: actor.Agent}
}

// takenOut takes items out of projects so that they can be put back, a site
// with the access its team had (#3317).
func takenOut(db *sql.DB, svc *project.Service, steps *undo.Steps, caller func(context.Context) (project.Actor, bool), teams *siteteam.Service) *linkundo.Service {
	out := &linkundo.Service{
		DB: db, Projects: svc, Steps: steps, Actor: caller,
		Access: func(ctx context.Context, projectID, site string) (json.RawMessage, error) {
			g := teams.Held(ctx, projectID, site)
			if g == nil {
				return nil, nil
			}
			access, err := json.Marshal(g)
			if err != nil {
				return nil, fmt.Errorf("keep a team's access to a site: %w", err)
			}
			return access, nil
		},
		Stands: func(ctx context.Context, site string, access json.RawMessage) (bool, error) {
			k, err := keptAccess(access)
			if err != nil {
				return false, err
			}
			return teams.StillTheirs(ctx, site, k)
		},
		GiveBack: func(ctx context.Context, actor project.Actor, site string, access json.RawMessage) error {
			k, err := keptAccess(access)
			if err != nil {
				return err
			}
			return teams.Relinked(ctx, onSites(actor), site, k.Grant)
		},
	}
	out.Register()
	return out
}

// keptAccess is a team's access to a site as it was kept.
func keptAccess(raw json.RawMessage) (siteteam.Kept, error) {
	var k siteteam.Kept
	if err := json.Unmarshal(raw, &k); err != nil {
		return k, fmt.Errorf("read a team's access to a site: %w", err)
	}
	return k, nil
}
