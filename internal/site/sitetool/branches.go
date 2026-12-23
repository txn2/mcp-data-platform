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

// createFrom starts a site from another: a branch of it, or a copy.
func (t *Tool) createFrom(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	switch {
	case in.BranchOf != "" && in.CopyOf != "":
		return nil, &sitesvc.RefusedError{Msg: "send copy_of for a separate site or branch_of for a branch, not both"}
	case in.CopyOf == "" && len(in.Files) > 0:
		return nil, &sitesvc.RefusedError{Msg: "create takes files only with copy_of, to change what is copied: create the site, then publish its files"}
	case in.CopyOf != "":
		return t.copySite(ctx, a, in)
	}
	return t.startBranch(ctx, a, in)
}

// copiedSite is a site made from a copy of another and what to do with it next.
type copiedSite struct {
	*sitebranch.SiteCopied
	FromResources []string `json:"from_resources,omitempty"`
	Next          string   `json:"next"`
}

// nextInCopy is what copying a site answers beside it.
const nextInCopy = "Work in the copy's dev like any site's: later changes to either site do not reach the other. Only its owner and administrators open it until it is shared. " +
	"Tell the person what not_copied lists, for them to set up if this site needs it; the environments' settings are the defaults."

// copySite makes a separate site from a copy of another (#3256). A file named
// by reference is read once the caller is known to be able to copy the site.
func (t *Tool) copySite(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	set, err := decodeFiles(in.Files)
	if err != nil {
		return nil, err
	}
	made, err := t.Branches.CopySite(ctx, a, sitebranch.SiteCopyRequest{
		Original: in.CopyOf, Name: in.Name, Description: in.Description, From: in.From,
		Changes: func(ctx context.Context) ([]sitesvc.InputFile, []string, error) {
			return set.files, set.removed, t.readRefs(ctx, set.files, set.refs)
		},
	})
	if err != nil {
		return nil, err
	}
	return copiedSite{SiteCopied: made, FromResources: fromResources(set.refs), Next: nextInCopy}, nil
}

func (t *Tool) startBranch(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	made, err := t.Branches.Start(ctx, a, sitebranch.StartRequest{Original: in.BranchOf, Name: in.Name, Description: in.Description, From: in.From})
	if err != nil {
		return nil, err
	}
	return startedBranch{Started: made, Next: nextInBranch}, nil
}

func (t *Tool) branchCheck(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	return t.Branches.Check(ctx, a, in.Site)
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
		return nil, err
	}
	return releasedBranch{Released: done, Next: nextAfterRelease}, nil
}

func (t *Tool) closeBranch(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	return t.Branches.Close(ctx, a, in.Site)
}

func (t *Tool) branchCopy(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if t.Branches == nil {
		return nil, errNoBranches
	}
	done, err := t.Branches.Copy(ctx, a, sitebranch.CopyRequest{Branch: in.Site, Paths: in.Paths, AllUnchanged: in.AllUnchanged, Replace: in.Replace})
	if err != nil {
		return nil, err
	}
	return done, nil
}
