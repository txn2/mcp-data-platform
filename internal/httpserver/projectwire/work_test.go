package projectwire

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// TestAssigneeIsJudgedAsThemselves (#3259): whether a person may be assigned
// work is decided by the roles the directory holds for that person, never the
// caller's; an external persona is refused unless the roles also administer,
// and an address the directory does not hold is judged by itself alone.
func TestAssigneeIsJudgedAsThemselves(t *testing.T) {
	reg := registry(t)
	var judged []project.Actor
	j := teamJudge{
		reg:     reg,
		isAdmin: func(roles []string) bool { return slices.Contains(roles, "admin") },
		opens: func(_ context.Context, a project.Actor, id string) bool {
			judged = append(judged, a)
			return id == "prj_1" && (len(a.Personas) > 0 || a.Email == "named@example.com" || a.Admin)
		},
		rolesOf: func(_ context.Context, email string) ([][]string, error) {
			switch email {
			case "sam@example.com":
				return [][]string{{"analyst"}}, nil
			case "client@example.com":
				return [][]string{{"client"}}, nil
			case "boss@example.com":
				return [][]string{{"client", "admin"}}, nil
			case "broken@example.com":
				return nil, errors.New("down")
			}
			return nil, nil
		},
	}
	ctx := context.Background()
	assert.True(t, j.opensAs(ctx, "prj_1", "Sam@Example.com"))
	assert.Equal(t, "sam@example.com", judged[len(judged)-1].Email, "judged as that person, by their address")
	assert.False(t, j.opensAs(ctx, "prj_2", "sam@example.com"))
	assert.False(t, j.opensAs(ctx, "prj_1", "client@example.com"), "an external persona is never assigned")
	assert.True(t, j.opensAs(ctx, "prj_1", "boss@example.com"))
	assert.True(t, j.opensAs(ctx, "prj_1", "named@example.com"), "a person the team names by address, who never signed in")
	assert.False(t, j.opensAs(ctx, "prj_1", "nobody@example.com"))
	assert.False(t, j.opensAs(ctx, "prj_1", "broken@example.com"))
}

func TestSearchCallerActsForWhoTheAgentActsFor(t *testing.T) {
	reg := registry(t)
	a := callerActor(knowledge.Caller{Email: "agent@example.com", OnBehalfOf: "Dana@Example.com", Roles: []string{"analyst"}, UserID: "sub"}, reg)
	assert.Equal(t, "dana@example.com", a.Email)
	assert.Equal(t, []string{"analyst"}, a.Personas)
	assert.False(t, a.External)
	b := callerActor(knowledge.Caller{Email: "c@example.com", Roles: []string{"client"}, IsAdmin: false}, reg)
	assert.True(t, b.External)
	assert.Equal(t, "c@example.com", personOf("C@example.com ", nil, nil).Email)
}
