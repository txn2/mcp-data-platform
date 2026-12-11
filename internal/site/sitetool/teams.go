package sitetool

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
)

// errTeamWithPerson refuses a grant naming a project's team and a person or
// persona at once.
var errTeamWithPerson = &sitesvc.RefusedError{Msg: "a grant names an email, a persona or a project, one of them"}

// teamGrant gives a project's team access (#2910).
func (t *Tool) teamGrant(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if in.Email != "" || in.Persona != "" {
		return nil, errTeamWithPerson
	}
	if t.Teams == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment has no projects to grant a team from"}
	}
	return t.Teams.Grant(ctx, a, in.Site, siteteam.GrantRequest{Project: in.Project, Level: in.Level, Environments: in.Environments}) //nolint:wrapcheck // the caller's message
}

// teamRevoke removes a project team's access.
func (t *Tool) teamRevoke(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if in.Email != "" || in.Persona != "" {
		return nil, errTeamWithPerson
	}
	if t.Teams == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment has no projects to grant a team from"}
	}
	return map[string]any{"revoked": in.Project}, t.Teams.Revoke(ctx, a, in.Site, in.Project) //nolint:wrapcheck // the caller's message
}
