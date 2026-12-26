package projectwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestFileTeams: a project's Leads are who is asked about its files.
func TestFileTeams(t *testing.T) {
	ctx := context.Background()
	svc := &project.Service{Repo: teamRepo{}}
	teams := &fileTeams{svc: svc, reach: newReach(svc)}
	assert.Equal(t, []string{"sam@example.com"}, teams.Leads(ctx, "prj_web"))
	assert.Empty(t, teams.Leads(ctx, "prj_gone"))
	assert.Empty(t, teams.Led(ctx, "", nil))
}
