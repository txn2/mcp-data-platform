package apptool

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/persondecide"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// renameDescription is what the tool says about renaming (#2875).
const renameDescription = " RENAME: update rename_to=<name> renames the application (owner and administrators). It keeps its id, " +
	"parts, releases, environments, variables, schema and data, and makes and promotes no release. The result's changes say " +
	"what moved: its own address (the old one stops working at once), the endpoint its front page serves (the one named for " +
	"the application), site releases whose _application file names the old name, and its sign-in's redirect address. " +
	"Renaming an application with an environment only people release into waits on a person: your client asks them, or a " +
	"request is filed in the portal's Approvals (APPROVAL_REQUIRED) and you call again once it is approved."

// update carries out update: a rename first, through the person's decision
// when it waits on one, then the record's other fields, so a rename that
// waits changes nothing yet.
func (t *Tool) update(ctx context.Context, req *mcp.CallToolRequest, actor application.Actor, in Input) *mcp.CallToolResult {
	if t.Renamer == nil {
		res, _, _ := errorResult("this deployment cannot rename an application")
		return res
	}
	flow := persondecide.Flow{
		Prefix: apprename.KeyPrefix,
		File: func(ctx context.Context, m persondecide.Move) (string, error) {
			move, _ := m.(apprename.Move)
			filed, err := t.Renamer.RequestRename(ctx, actor, move, in.Reason)
			if err != nil {
				return "", err
			}
			return filed.ID, nil
		},
		Message: message, PortalURL: t.PortalURL,
		Result: func(v any) *mcp.CallToolResult {
			res, _, _ := jsonResult(v)
			return res
		},
	}
	return flow.Run(ctx, req, func(decided string) (any, error) {
		// What the update sets besides the name is checked under the old one,
		// and written under the new one.
		if _, err := t.planAttributes(ctx, actor, in.Application, in); err != nil {
			return nil, err
		}
		done, err := t.Renamer.Rename(ctx, actor, in.Application, in.RenameTo, decided)
		if err != nil {
			return nil, err
		}
		if !in.updatesRecord() {
			return done, nil
		}
		a, err := t.updateRecord(ctx, actor, done.Application.ID, in)
		if err != nil {
			return nil, err
		}
		done.Application = a
		if !in.SetsAttributes() {
			return done, nil
		}
		return renamed{Result: done, Attributes: linkfilter.HeldBy(ctx, linkfilter.KindApplication, a.Name)}, nil
	})
}

// updatesRecord reports whether update changes anything besides the name.
func (in Input) updatesRecord() bool {
	return in.Description != nil || in.OwnerEmail != "" || in.ContractVersion != nil || in.SetsAttributes()
}

// renamed is a rename that set attributes too, as the caller now sees them.
type renamed struct {
	*apprename.Result
	Attributes linkfilter.Held `json:"attributes"`
}

// planAttributes checks the attributes an update sets on an application the
// actor may change, and writes nothing.
func (t *Tool) planAttributes(ctx context.Context, actor application.Actor, ref string, in Input) (write func(context.Context) error, err error) {
	if !in.SetsAttributes() {
		return in.PlanAttributes(ctx, linkfilter.KindApplication, ref)
	}
	a, err := t.Service.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !a.MayEdit(actor) {
		return nil, fmt.Errorf("application %q is edited by its owner and administrators: %w", a.Name, application.ErrNotAllowed)
	}
	return in.PlanAttributes(ctx, linkfilter.KindApplication, a.Name)
}

// updateRecord writes the description, the owner, the contract and the
// attributes (#3157) an update names. The attributes are checked first, so a
// refused one changes nothing.
func (t *Tool) updateRecord(ctx context.Context, actor application.Actor, ref string, in Input) (*application.Application, error) {
	write, err := t.planAttributes(ctx, actor, ref, in)
	if err != nil {
		return nil, err
	}
	a, err := t.updateFields(ctx, actor, ref, in)
	if err != nil {
		return nil, err
	}
	return a, write(ctx)
}

// updateFields writes the description, the owner and the contract.
func (t *Tool) updateFields(ctx context.Context, actor application.Actor, ref string, in Input) (*application.Application, error) {
	s := t.Service
	a, err := s.Update(ctx, actor, ref, in.Description, in.OwnerEmail)
	if err != nil || in.ContractVersion == nil {
		return a, err
	}
	return s.SetContract(ctx, actor, ref, *in.ContractVersion)
}
