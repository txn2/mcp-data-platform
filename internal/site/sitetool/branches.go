package sitetool

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// auditNamed is a result that names, for the call's audit row, what its
// arguments alone do not: the two sites of a branch (#2893).
type auditNamed interface{ AuditFacts() map[string]any }

// withFacts puts a result's facts on the call's audit row.
func withFacts(res *mcp.CallToolResult, named auditNamed) *mcp.CallToolResult {
	if res == nil || named == nil {
		return res
	}
	if res.Meta == nil {
		res.Meta = mcp.Meta{}
	}
	res.Meta[observability.MetaAuditResult] = named.AuditFacts()
	return res
}

// errNoBranches refuses a branch command where the tool was assembled without
// branches.
var errNoBranches = &sitesvc.RefusedError{Msg: "this deployment has no branches of sites"}

// startedBranch is a new branch and what to do with it next.
type startedBranch struct {
	*sitebranch.Started
	Next string `json:"next"`
}

// nextInBranch is what starting a branch answers beside it.
const nextInBranch = "Work in the branch's dev like any site's. Run branch_check before release_branch: the original goes on being published to, " +
	"and a release replaces its files with the branch's. Only its owner and administrators open the branch until it is shared."

func (t *Tool) startBranch(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	made, err := t.Branches.Start(ctx, a, sitebranch.StartRequest{Original: in.BranchOf, Name: in.Name, Description: in.Description, From: in.From})
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return startedBranch{Started: made, Next: nextInBranch}, nil
}

func (t *Tool) branchCheck(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	return t.Branches.Check(ctx, a, in.Site) //nolint:wrapcheck // the caller's message
}

// releasedBranch is a branch released, and who moves it on.
type releasedBranch struct {
	*sitebranch.Released
	Next string `json:"next"`
}

// nextAfterRelease is what releasing a branch answers beside it.
const nextAfterRelease = "The original's dev serves the release now and its other environments are unchanged. " +
	"Give the person the address to review; a person promotes it."

func (t *Tool) releaseBranch(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	done, err := t.Branches.Release(ctx, a, sitebranch.ReleaseRequest{Branch: in.Site, Release: in.Release, Note: in.Note})
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return releasedBranch{Released: done, Next: nextAfterRelease}, nil
}

func (t *Tool) closeBranch(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	return t.Branches.Close(ctx, a, in.Site) //nolint:wrapcheck // the caller's message
}

func (t *Tool) branchCopy(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	done, err := t.Branches.Copy(ctx, a, sitebranch.CopyRequest{Branch: in.Site, Paths: in.Paths, AllUnchanged: in.AllUnchanged, Replace: in.Replace})
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return done, nil
}
