package siteenv

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// TestAnEndedBranchMovesNothing pins #2893: a branch that was released or
// closed refuses a promote, a rollback and a background publish before
// anything is asked of a person, filed or read.
func TestAnEndedBranchMovesNothing(t *testing.T) {
	for _, status := range []string{site.BranchReleased, site.BranchClosed} {
		t.Run(status, func(t *testing.T) {
			svc, store, approvals := fixture(t)
			released(store, 1, "stage")
			released(store, 2, "stage")
			released(store, 3, site.EnvDev)
			store.sites[siteID].Branch = &site.Branch{Original: "shop", Status: status}
			ctx, agent := context.Background(), admin
			agent.Agent = true

			_, promote := svc.Promote(ctx, agent, sitesvc.PromoteRequest{Site: "marketing", To: "stage"})
			_, rollback := svc.Rollback(ctx, owner, "marketing", "stage", 0)
			_, publish := svc.StartPublish(ctx, owner, PublishJob{Site: "marketing", Read: func(context.Context) ([]sitesvc.InputFile, error) {
				t.Error("a refused job reads nothing")
				return nil, nil
			}})
			for what, err := range map[string]error{"promote": promote, "rollback": rollback, "background publish": publish} {
				require.ErrorContains(t, err, "so it is read-only", what)
			}
			assert.Empty(t, approvals.actors, "nobody is asked to approve it")
			assert.Empty(t, store.jobs)
			assert.Equal(t, 2, store.sites[siteID].Environment("stage").Release)
		})
	}

	svc, _, _ := fixture(t)
	_, err := svc.Promote(context.Background(), owner, sitesvc.PromoteRequest{Site: "nope", To: "stage"})
	require.ErrorIs(t, err, site.ErrNotFound)
}
