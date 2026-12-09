package appwire

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
)

// moveQueue is the part of the approvals service an agent's move of a
// release waits on (#2968).
type moveQueue interface {
	RenameApproved(ctx context.Context, purpose, subjectID, stamp string) bool
	SubmitApplicationIdentity(ctx context.Context, actor approval.Actor, in approval.SubmitApplicationIdentity) (*approval.Request, error)
}

// moveApprovals is appsvc.MoveApprovals over the approvals service.
type moveApprovals struct {
	queue     moveQueue
	personaOf func(roles []string) string
}

// MoveApproved reports whether a request for exactly the move is approved.
func (m moveApprovals) MoveApproved(ctx context.Context, appID, stamp string) bool {
	return m.queue.RenameApproved(ctx, approval.PurposeApplicationRelease, appID, stamp)
}

// FileMove files the request in Approvals, the question the person would
// have been asked as what the approver reads.
func (m moveApprovals) FileMove(ctx context.Context, actor application.Actor, mv appsvc.Move, reason string) (string, error) {
	persona := ""
	if m.personaOf != nil {
		persona = m.personaOf(actor.Roles)
	}
	req, err := m.queue.SubmitApplicationIdentity(ctx,
		approval.Actor{Email: actor.Email, Admin: actor.Admin, Persona: persona, Agent: actor.Agent, Roles: actor.Roles},
		approval.SubmitApplicationIdentity{
			Purpose: approval.PurposeApplicationRelease, ApplicationID: mv.AppID, Application: mv.App, Environment: mv.Environment,
			Rendering: mv.Question(), Stamp: mv.Stamp, Reason: reason,
		})
	if err != nil {
		return "", err //nolint:wrapcheck // the queue's refusal
	}
	return req.ID, nil
}
