package sitetool

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// asked is one call of a command about a site of a name.
func asked(command, name string) Input {
	in := Input{Command: command, Site: name}
	switch command {
	case CmdGet, CmdReleases, CmdDeployments, CmdDelete, CmdImports, CmdBuildReport, CmdTypecheck, CmdExport, CmdBranchCheck, CmdBranchCopy, CmdReleaseBranch, CmdCloseBranch:
	case CmdUpdate:
		in.Description = "x"
	case CmdEnvironment, CmdRemoveEnvironment:
		in.Environment = "stage"
	case CmdPublish:
		in.Files = files(indexName)
	case CmdPromote:
		in.From, in.To = site.EnvDev, "stage"
	case CmdRollback, CmdCapture:
		in.Environment = "stage"
	case CmdAddDomain:
		in.Hostname, in.Environment = "new.client.example", "stage"
	case CmdCrawl:
		in.URL = "https://old.example/"
	case CmdGrant, CmdRevoke:
		in.Email, in.Level = "pat@example.com", site.LevelView
	case CmdSymbolicate:
		in.Stack = "at a (https://marketing.pages.example.com/a.js:1:1)"
	case CmdCheckPaths:
		in.Environment = "stage"
		in.Paths = []string{"/old"}
	case CmdCompare:
		in.From, in.To = "1", "1"
	}
	return in
}

// private is a fixture with the site marketing: owned by jane, managed by mo,
// with vi a viewer of prod, one release served by dev, stage and prod, and a
// domain on stage.
func private(t *testing.T) *fixture {
	t.Helper()
	f := newFixture()
	createSite(t, f)
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "stage", After: site.EnvDev})
	publishTo(t, f, site.EnvDev)
	for from, to := site.EnvDev, "stage"; to != ""; from, to = to, map[string]string{"stage": site.EnvProd}[to] {
		letAgentsMove(f, to)
		call(t, f, admin(), Input{Command: CmdPromote, Site: siteName, From: from, To: to})
	}
	call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: testHost, Site: siteName, Environment: "stage"})
	call(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Email: "mo@example.com", Level: site.LevelManage})
	call(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Email: "vi@client.example", Level: site.LevelView, Environments: []string{site.EnvProd}})
	call(t, f, admin(), Input{Command: CmdUpdate, Site: siteName, OwnerEmail: "jane@example.com"})

	f.tool.Branches = &sitebranch.Service{Sites: f.tool.Service, Store: branchStore{f.store}}
	f.tool.Exports = &Exports{Service: f.tool.Service, Lander: &memLander{filed: map[string][]byte{}}}
	f.tool.Typechecks = &fakeTypechecks{}
	cam := &camera{contentType: "image/png"}
	f.tool.Captures = sitecapture.New(f.tool.Service, cam)
	f.tool.Paths = &sitepaths.Checker{Sites: f.tool.Service, Router: func(context.Context, *site.Route) (sitepaths.Resolve, error) {
		return func(context.Context, string, bool, bool) (sitepaths.Served, error) { return sitepaths.Served{}, nil }, nil
	}}
	return f
}

// answered is what a call answers, refused or not.
func answered(ctx context.Context, t *testing.T, f *fixture, in Input) string {
	t.Helper()
	res, _, err := f.tool.Handle(ctx, in)
	require.NoError(t, err)
	return text(t, res)
}

// TestWhoMayAsk: to somebody who can open nothing of a site, every command
// about it answers as for a site that is not there, from a script they run
// too, and changes nothing.
func TestWhoMayAsk(t *testing.T) {
	for _, source := range []string{"", middleware.SourceScript} {
		stranger := ctxAs("joe@example.com", false, source)
		for _, command := range Commands {
			switch command {
			case CmdCreate, CmdList, CmdDomains, CmdRemoveDomain, CmdSetDomain, CmdGet:
				continue // the tests below
			}
			t.Run(command+source, func(t *testing.T) {
				f := private(t)
				before, err := json.Marshal(f.store.sites)
				require.NoError(t, err)
				said := answered(stranger, t, f, asked(command, siteName))
				assert.Equal(t, strings.ReplaceAll(answered(stranger, t, f, asked(command, "nowhere")), "nowhere", siteName), said)
				if source == "" || command == CmdPublish || slices.Contains(reads, command) {
					assert.Contains(t, said, "no such site, or one of which you can open nothing: manage_site get names the owner")
				}
				after, err := json.Marshal(f.store.sites)
				require.NoError(t, err)
				assert.JSONEq(t, string(before), string(after))
			})
		}
	}
}

// TestWhoMayAsk_Get: a site someone can open nothing of is its name and its
// owner, whom they can ask.
func TestWhoMayAsk_Get(t *testing.T) {
	f := private(t)
	for _, source := range []string{"", middleware.SourceScript} {
		got := call(t, f, ctxAs("joe@example.com", false, source), Input{Command: CmdGet, Site: siteName})
		assert.Equal(t, map[string]any{"name": siteName, "owner_email": "jane@example.com"}, got["site"])
		assert.Contains(t, got["message"], "Ask its owner to share the site with you")
		assert.Len(t, got, 2)
	}
	assert.Contains(t, refusal(t, f, ctxAs("joe@example.com", false, ""), Input{Command: CmdGet, Site: "nowhere"}), `no such site: "nowhere"`)

	vi := answered(ctxAs("vi@client.example", false, ""), t, f, Input{Command: CmdGet, Site: siteName})
	assert.Contains(t, vi, `"prod"`)
	assert.NotContains(t, vi, "stage", "an environment they cannot open")
	assert.NotContains(t, vi, testHost, "the domain of an environment they cannot open")
	for _, ctx := range []context.Context{ctxAs("mo@example.com", false, ""), admin()} {
		all := answered(ctx, t, f, Input{Command: CmdGet, Site: siteName})
		assert.Contains(t, all, "stage")
		assert.Contains(t, all, testHost)
	}
}

// TestWhoMayAsk_Lists: lists, their totals and their search hold what the
// caller can open.
func TestWhoMayAsk_Lists(t *testing.T) {
	f := private(t)
	joe, vi, mo := ctxAs("joe@example.com", false, ""), ctxAs("vi@client.example", false, ""), ctxAs("mo@example.com", false, "")
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		query string
		want  int
	}{
		{"a stranger", joe, "", 0},
		{"a stranger, in a script", ctxAs("joe@example.com", false, middleware.SourceScript), "", 0},
		{"a stranger, by name", joe, siteName, 0},
		{"a viewer", vi, siteName, 1},
		{"a viewer, by a domain they cannot open", vi, testHost, 0},
		{"a manager, by that domain", mo, testHost, 1},
		{"an administrator", admin(), "", 1},
	} {
		got := call(t, f, tc.ctx, Input{Command: CmdList, Query: tc.query})
		assert.EqualValues(t, tc.want, got["total"], tc.name)
		assert.Len(t, got["sites"], tc.want, tc.name)
	}
	assert.NotContains(t, answered(vi, t, f, Input{Command: CmdList}), "stage")

	for ctx, want := range map[context.Context]int{joe: 0, vi: 0, mo: 1, admin(): 1} {
		assert.Len(t, call(t, f, ctx, Input{Command: CmdDomains})["domains"], want)
	}

	releases := answered(vi, t, f, Input{Command: CmdReleases, Site: siteName})
	assert.Contains(t, releases, `"prod"`)
	assert.NotContains(t, releases, "stage")
	assert.NotContains(t, releases, indexName, "names of files are for the people who manage the site")
	assert.Contains(t, answered(mo, t, f, Input{Command: CmdReleases, Site: siteName}), "stage")
	assert.Len(t, call(t, f, vi, Input{Command: CmdDeployments, Site: siteName})["deployments"], 1)
	assert.Len(t, call(t, f, mo, Input{Command: CmdDeployments, Site: siteName})["deployments"], 3)
	assert.NotContains(t, answered(vi, t, f, Input{Command: CmdDeployments, Site: siteName, Environment: "stage"}), `"release"`)
}

// TestWhoMayAsk_Domains: a domain of a site someone can open nothing of is one
// that is not there.
func TestWhoMayAsk_Domains(t *testing.T) {
	f, public := private(t), true
	joe := ctxAs("joe@example.com", false, "")
	for _, command := range []string{CmdRemoveDomain, CmdSetDomain} {
		hidden := refusal(t, f, joe, Input{Command: command, Hostname: testHost, Public: &public})
		missing := refusal(t, f, joe, Input{Command: command, Hostname: "nowhere.example", Public: &public})
		assert.Equal(t, strings.ReplaceAll(missing, "nowhere.example", testHost), hidden, command)
	}
	assert.Contains(t, f.store.domains, testHost)
}

// TestWhoMayAsk_Content: the files of a site read by its reference follow the
// same rule.
func TestWhoMayAsk_Content(t *testing.T) {
	f := private(t)
	c := &Content{Service: f.tool.Service, Compare: f.tool.Compare, ToolAllowed: func(string) bool { return true }}
	joe := ctxAs("joe@example.com", false, "")
	for _, action := range []string{actionGetContent, actionLocate, actionPatch, actionDiff} {
		read := func(name string) string {
			return contentRefusal(t, c, joe, portalkit.SiteContentInput{Action: action, Target: site.RefPrefix + name + "/prod/" + indexName, Edits: editsOf(t, "content", "x")})
		}
		assert.Equal(t, strings.ReplaceAll(read("nowhere"), "nowhere", siteName), read(siteName), action)
	}
}
