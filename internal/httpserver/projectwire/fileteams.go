package projectwire

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// fileTeams answers who is asked about the files in a project's folder
// (#3567), for a request for access to one.
type fileTeams struct {
	reach *reach
	svc   *project.Service
}

// Led are the projects a person leads.
func (t *fileTeams) Led(ctx context.Context, email string, personas []string) []string {
	if email == "" {
		return nil
	}
	in, _ := t.reach.of(ctx, email, personas) // logged; they lead none then
	return in.Lead
}

// Leads are the addresses of those who are asked about a project.
func (t *fileTeams) Leads(ctx context.Context, projectID string) []string {
	leads, err := t.svc.LeadsOf(ctx, projectID)
	if err != nil {
		return nil // administrators are asked then
	}
	return leads
}
