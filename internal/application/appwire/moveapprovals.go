package appwire

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprmoves"
)

// moveQueue is the part of the approvals service a move of a release waits on
// (#2968): an agent's, and an owner's promotion (#3753).
type moveQueue interface {
	SettleMove(ctx context.Context, by, applicationID, environment string, release int)
	SubmitApplicationIdentity(ctx context.Context, actor approval.Actor, in approval.SubmitApplicationIdentity) (*approval.Request, error)
}

// moveApprovals is appsvc.MoveApprovals over the approvals service.
type moveApprovals struct {
	queue     moveQueue
	approved  apprmoves.Store
	personaOf func(roles []string) string
}

// ApprovedMoves is the approvals of moves into env that were not used.
func (m moveApprovals) ApprovedMoves(ctx context.Context, appID, env string) []apprmoves.Approved {
	return m.approved.Unused(ctx, appID, env)
}

// UseMove takes an approval in the transaction of the move.
func (m moveApprovals) UseMove(ctx context.Context, tx *sql.Tx, id string) error {
	return m.approved.Use(ctx, tx, id)
}

// SettleMove withdraws what waits for env, which moved without it.
func (m moveApprovals) SettleMove(ctx context.Context, by, appID, env string, release int) {
	m.queue.SettleMove(ctx, by, appID, env, release)
}

// FileMove files the request in Approvals, the question the person would
// have been asked as what the approver reads.
func (m moveApprovals) FileMove(ctx context.Context, actor application.Actor, mv appsvc.Move, reason string) (*approval.Request, error) {
	persona := ""
	if m.personaOf != nil {
		persona = m.personaOf(actor.Roles)
	}
	return m.queue.SubmitApplicationIdentity(ctx,
		approval.Actor{Email: actor.Email, Admin: actor.Admin, Persona: persona, Agent: actor.Agent, Roles: actor.Roles},
		approval.SubmitApplicationIdentity{
			Purpose: approval.PurposeApplicationRelease, ApplicationID: mv.AppID, Application: mv.App, Environment: mv.Environment,
			Rendering: mv.Question(), Stamp: mv.Stamp, Reason: reason, Release: mv.Release,
		})
}
