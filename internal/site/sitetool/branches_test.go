package sitetool

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// branchStore adds a site's branches to memStore.
type branchStore struct{ *memStore }

func (m branchStore) StartBranch(_ context.Context, siteID string, b *site.Branch) error {
	b.Status, b.CreatedAt = site.BranchOpen, time.Now()
	cp := *b
	m.sites[siteID].Branch = &cp
	return nil
}

func (branchStore) Branches(context.Context, string) ([]site.BranchSummary, error) {
	return []site.BranchSummary{{Name: "marketing-2026"}}, nil
}

func (m branchStore) CloseBranch(_ context.Context, siteID, _ string) error {
	m.sites[siteID].Branch.Status = site.BranchClosed
	return nil
}

func (m branchStore) ReleaseBranch(ctx context.Context, siteID string, released int, r *site.Release, move *site.Pointer) error {
	if err := m.RecordRelease(ctx, r, move); err != nil {
		return err
	}
	b := m.sites[siteID].Branch
	b.Status, b.Released, b.OriginalRelease = site.BranchReleased, released, r.Number
	return nil
}

func (branchStore) LeftGone(context.Context, string) ([]string, error)      { return []string{}, nil }
func (branchStore) SetLeftGone(context.Context, string, string, bool) error { return nil }
func (branchStore) ChosenRedirects(context.Context, string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (branchStore) ChooseRedirects(_ context.Context, _ string, set map[string]string) (map[string]string, error) {
	return set, nil
}
func (branchStore) HoldUpload(context.Context, string) (*sitestore.Hold, error) { return nil, nil } //nolint:nilnil // holds nothing

func (branchStore) ServedMedia(context.Context, string, string) ([]site.Mount, error) {
	return []site.Mount{}, nil
}

func (branchStore) ServedRender(context.Context, string, string, int) ([]site.File, bool, error) {
	return nil, false, nil
}

// handled is a call's result, for what its _meta says.
func handled(t *testing.T, f *fixture, in Input) *mcp.CallToolResult {
	t.Helper()
	res, _, err := f.tool.Handle(admin(), in)
	require.NoError(t, err)
	require.False(t, res.IsError, text(t, res))
	return res
}

func TestHandle_Branches(t *testing.T) {
	const branch = "marketing-2026"
	f := newFixture()
	createSite(t, f)
	publishTo(t, f, site.EnvDev)
	for _, in := range []Input{
		{Command: CmdCreate, Name: branch, BranchOf: siteName},
		{Command: CmdBranchCheck, Site: siteName},
		{Command: CmdBranchCopy, Site: siteName, AllUnchanged: true},
		{Command: CmdReleaseBranch, Site: siteName},
		{Command: CmdCloseBranch, Site: siteName},
	} {
		assert.Contains(t, refusal(t, f, admin(), in), "no branches of sites")
	}

	f.tool.Branches = &sitebranch.Service{Sites: f.tool.Service, Store: branchStore{f.store}}
	f.tool.Service.Store = branchStore{f.store}
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCreate, Name: branch, BranchOf: siteName}), "start from dev or empty")
	res := handled(t, f, Input{Command: CmdCreate, Name: branch, BranchOf: siteName, From: "dev"})
	assert.Equal(t, map[string]any{"site": branch, "branch_of": siteName, "start_release": 1}, res.Meta[observability.MetaAuditResult], "the audit row names both sites")
	assert.Contains(t, text(t, res), "branch_check before release_branch")
	assert.Contains(t, text(t, res), `"started_from":"dev"`)

	got := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	assert.Len(t, got["branches"], 1, "a site's branches are read with it")

	checked := call(t, f, admin(), Input{Command: CmdBranchCheck, Site: branch})
	assert.Equal(t, []any{}, checked["changes"])
	assert.Equal(t, []any{}, checked["missing_pages"])
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdBranchCopy, Site: branch, AllUnchanged: true}), "nothing to copy")

	// The original changes after the branch started: branch_copy brings it
	// over as one release of the branch (#3083).
	call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 1, Files: files("pricing.html")})
	res = handled(t, f, Input{Command: CmdBranchCopy, Site: branch, Paths: []string{"pricing.html"}})
	assert.Equal(t, map[string]any{"site": branch, "branch_of": siteName, "original_release": 2, "release": 2, "copied": 1, "removed": 0},
		res.Meta[observability.MetaAuditResult], "the audit row names both sites")

	res = handled(t, f, Input{Command: CmdReleaseBranch, Site: branch, Note: "Redesign"})
	assert.Equal(t, map[string]any{"site": branch, "release": 2, "branch_of": siteName, "original_release": 3}, res.Meta[observability.MetaAuditResult])
	assert.Contains(t, text(t, res), "a person promotes it")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCloseBranch, Site: branch}), "read-only")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdPublish, Site: branch, Files: files(indexName)}), "read-only")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdBranchCheck, Site: branch}), "read-only")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdReleaseBranch, Site: branch}), "read-only")

	call(t, f, admin(), Input{Command: CmdCreate, Name: "second", BranchOf: siteName, From: "dev"})
	res = handled(t, f, Input{Command: CmdCloseBranch, Site: "second"})
	assert.Equal(t, map[string]any{"site": "second", "branch_of": siteName}, res.Meta[observability.MetaAuditResult])
}

// create with copy_of answers a separate site (#3256), its audit row naming
// both; copy_of and branch_of together, and files with neither, are refused.
func TestHandle_CopyOf(t *testing.T) {
	const name = "spring-fair"
	f := newFixture()
	createSite(t, f)
	publishTo(t, f, site.EnvDev)
	in := Input{Command: CmdCreate, Name: name, CopyOf: siteName}
	assert.Contains(t, refusal(t, f, admin(), in), "no branches of sites")
	f.tool.Branches = &sitebranch.Service{Sites: f.tool.Service, Store: branchStore{f.store}}
	f.tool.Service.Store = branchStore{f.store}

	both := refusal(t, f, admin(), Input{Command: CmdCreate, Name: name, CopyOf: siteName, BranchOf: siteName})
	assert.Contains(t, both, "copy_of")
	assert.Contains(t, both, "branch_of")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCreate, Name: name, Files: files("a.html")}), "only with copy_of")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCreate, Name: name, CopyOf: siteName, From: "stage"}), "prod or dev")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCreate, Name: name, CopyOf: siteName, Files: []File{{Path: "a.html"}}}), "a.html")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCreate, Name: name, CopyOf: siteName, Files: []File{{Path: "a.html", ContentRef: "mcp:resource:x"}}}), "no managed resources")
	assert.Len(t, f.store.sites, 1, "a refused copy leaves no site")

	in.Files = files("extra.html")
	res := handled(t, f, in)
	assert.Equal(t, map[string]any{"site": name, "copy_of": siteName, "start_release": 1}, res.Meta[observability.MetaAuditResult])
	said := text(t, res)
	assert.Contains(t, said, `"not_copied":[]`)
	assert.Contains(t, said, `"release":2`)
	assert.Contains(t, said, "do not reach the other")
}

func TestWithFacts(t *testing.T) {
	assert.Nil(t, withFacts(nil, &sitebranch.Closed{}))
	res := &mcp.CallToolResult{}
	assert.Nil(t, withFacts(res, nil).Meta, "a result with nothing to add is left alone")
}
