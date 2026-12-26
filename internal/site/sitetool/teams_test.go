package sitetool

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

type memTeamGrants struct{ grants map[string]teamgrant.Grant }

func (m *memTeamGrants) TeamGrants(context.Context, string) ([]teamgrant.Grant, error) {
	out := make([]teamgrant.Grant, 0, len(m.grants))
	for _, g := range m.grants {
		out = append(out, g)
	}
	return out, nil
}

func (m *memTeamGrants) SetTeamGrant(_ context.Context, _ string, g *teamgrant.Grant) error {
	m.grants[g.ProjectID] = *g
	return nil
}

func (m *memTeamGrants) RemoveTeamGrant(_ context.Context, _, projectID string) error {
	delete(m.grants, projectID)
	return nil
}

type teamProjects struct{}

func (teamProjects) Linked(_ context.Context, _ sitesvc.Actor, projectID, _ string) (string, bool) {
	return "Website redesign", projectID == "prj_web"
}

func (teamProjects) Reach(context.Context, sitesvc.Actor, string) (people, personas []string, ok bool) {
	return []string{"sam@example.com"}, []string{}, true
}

func (teamProjects) Stands(context.Context, string) (func(email string, personas []string, external bool) teamgrant.Standing, error) {
	return func(email string, _ []string, external bool) teamgrant.Standing {
		if external || email != "sam@example.com" {
			return teamgrant.Standing{}
		}
		return teamgrant.Standing{ByEmail: true, Manages: true, Role: "lead"}
	}, nil
}

func (teamProjects) Count(context.Context, string) (people, personas int)                 { return 1, 0 }
func (teamProjects) Note(context.Context, sitesvc.Actor, string, string, map[string]any)  {}
func (teamProjects) Linking(context.Context, sitesvc.Actor, string) []siteteam.ProjectRef { return nil }

func TestHandle_TeamGrants(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	refused := refusal(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Filter: webProject})
	assert.Contains(t, refused, "no projects to grant a team from")

	grants := &memTeamGrants{grants: map[string]teamgrant.Grant{}}
	f.tool.Teams = &siteteam.Service{Sites: f.tool.Service, Store: grants, Projects: teamProjects{}}

	both := Input{Command: CmdGrant, Site: siteName, Email: "sam@example.com", Filter: webProject}
	assert.Contains(t, refusal(t, f, admin(), both), "one of them")
	both.Command = CmdRevoke
	assert.Contains(t, refusal(t, f, admin(), both), "one of them")

	got := call(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Level: site.LevelView, Environments: []string{"dev"}, Filter: webProject})
	assert.Equal(t, "Website redesign", got["project_name"])
	assert.Equal(t, []any{"dev"}, got["environments"])

	view := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	raw, err := json.Marshal(view["team_grants"])
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"project_id":"prj_web"`)

	assert.Equal(t, "prj_web", call(t, f, admin(), Input{Command: CmdRevoke, Site: siteName, Filter: webProject})["revoked"])
	assert.Empty(t, grants.grants)
}

// webProject filters to the project the fixtures link the site to.
var webProject = linkfilter.Filter{Project: "prj_web"}
