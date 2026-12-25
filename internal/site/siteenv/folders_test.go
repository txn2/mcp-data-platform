package siteenv

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// library is a managed-resource library holding the folders it names, and the
// folders each environment was set to serve.
type library struct {
	readable map[string]bool
	store    *memStore
	fail     error
}

func (l *library) CheckFolder(_ context.Context, m site.Mount) error {
	if !l.readable[m.Folder] {
		return errors.New("no such folder")
	}
	return nil
}

func (l *library) SetMedia(_ context.Context, id string, _, mounts []site.Mount, _ string) error {
	l.store.sites[id].Media = mounts
	return nil
}

func (l *library) SetEnvironmentMedia(_ context.Context, ref site.EnvironmentRef, mounts []site.Mount, since *time.Time, _ string) error {
	if l.fail != nil {
		return l.fail
	}
	e := l.store.sites[ref.SiteID].Environment(ref.Name)
	if e.FoldersChangedAt != since {
		return site.ErrFoldersMoved
	}
	now := time.Now()
	e.Media, e.FoldersChangedAt = mounts, &now
	return nil
}

func mount(folder string) site.Mount {
	return site.Mount{Prefix: "/news/", Scope: "global", Folder: folder}
}

// foldered is a site serving global:news/live at /news/.
func foldered(t *testing.T) (Ops, *memStore, *fakeApprovals, *library) { //nolint:revive // the fixture and its three fakes
	t.Helper()
	ops, store, approvals := fixture(t)
	lib := &library{store: store, readable: map[string]bool{"news/live": true, "news/draft": true}}
	ops.MediaFolders, ops.MediaStore = lib, lib
	store.sites[siteID].Media = []site.Mount{mount("news/live")}
	return ops, store, approvals, lib
}

var agent = sitesvc.Actor{Email: owner.Email, Agent: true}

func set(ops Ops, a sitesvc.Actor, env string, m ...site.Mount) (*sitesvc.EnvironmentResult, error) {
	changes := make([]site.FolderChange, 0, len(m))
	for _, one := range m {
		changes = append(changes, site.FolderChange{Prefix: one.Prefix, Scope: one.Scope, ScopeID: one.ScopeID, Folder: one.Folder})
	}
	return change(ops, a, env, changes...)
}

func change(ops Ops, a sitesvc.Actor, env string, c ...site.FolderChange) (*sitesvc.EnvironmentResult, error) {
	return ops.SetEnvironment(context.Background(), a, "marketing", env, sitesvc.EnvironmentChange{Folders: c})
}

// TestFolders_ContentIsTheEnvironmentsOwn holds #3162: whether a folder's
// records are pages is set per environment, alone or with the folder, through
// the decision a folder change takes.
func TestFolders_ContentIsTheEnvironmentsOwn(t *testing.T) {
	ops, store, approvals, lib := foldered(t)
	st := store.sites[siteID]
	pages, files := true, false
	served := func(env string) site.EnvironmentFolder { return st.FoldersOf(env)[0] }

	_, err := change(ops, agent, "stage", site.FolderChange{Prefix: "/news/", Content: &pages})
	var ask *PersonDecisionError
	require.ErrorAs(t, err, &ask, "the flag alone publishes the folder's records, so a person decides it")
	assert.Contains(t, ask.Move.Question(), "/news/ from global:news/live to global:news/live as pages")
	assert.False(t, served("stage").Content)
	_, err = change(ops, stranger, "stage", site.FolderChange{Prefix: "/news/", Content: &pages})
	require.Error(t, err, "someone who does not manage the site")
	res, err := change(ops, owner, envProd, site.FolderChange{Prefix: "/news/", Content: &pages})
	require.NoError(t, err)
	assert.Equal(t, StatusAwaitingApproval, res.Status)
	assert.Contains(t, approvals.envSubmitted[0].Rendering, "as pages")
	assert.False(t, served(envProd).Content)

	_, err = change(ops, owner, "stage", site.FolderChange{Prefix: "/news/", Content: &pages})
	require.NoError(t, err)
	assert.Equal(t, site.EnvironmentFolder{Prefix: "/news/", Scope: "global", Folder: "news/live", Content: true, Own: true}, served("stage"))
	assert.False(t, served(site.EnvDev).Content, "every other environment keeps the site's")
	assert.True(t, st.HasContent("stage"))
	assert.False(t, st.HasContent(site.EnvDev))

	_, err = set(ops, owner, "stage", mount("news/draft"))
	require.NoError(t, err)
	assert.True(t, served("stage").Content, "a folder named without the flag keeps it")
	_, err = change(ops, owner, "stage", site.FolderChange{Prefix: "/news/", Scope: "global", Folder: "news/live", Content: &files})
	require.NoError(t, err)
	assert.False(t, served("stage").Content)

	st.Media[0].Content = true
	assert.False(t, served("stage").Content, "the site's flag does not decide it")
	_, err = set(ops, owner, "stage", site.Mount{Prefix: "/news/"})
	require.NoError(t, err)
	assert.True(t, served("stage").Content, "back on the site's folder, it is the site's")
	lib.fail = errors.New("written")
	_, err = change(ops, owner, "stage", site.FolderChange{Prefix: "/news/", Content: &pages})
	require.NoError(t, err, "what it asks for is how it stands")

	lib.readable["news/live"] = false
	_, err = change(ops, owner, "stage", site.FolderChange{Prefix: "/news/", Content: &files})
	require.ErrorContains(t, err, "that you can read")
}

func TestFolders_AnAgentSetsDevAndAPersonDecidesTheRest(t *testing.T) {
	ops, store, approvals, _ := foldered(t)
	res, err := set(ops, agent, site.EnvDev, mount("news/draft"))
	require.NoError(t, err)
	assert.Equal(t, "news/draft", res.Site.Environment(site.EnvDev).Media[0].Folder)
	assert.Empty(t, res.Site.Environment("stage").Media, "every other environment keeps the site's")

	_, err = set(ops, agent, "stage", mount("news/draft"))
	var ask *PersonDecisionError
	require.ErrorAs(t, err, &ask)
	assert.Contains(t, ask.Move.Question(), "/news/ from global:news/live to global:news/draft")
	assert.Empty(t, store.sites[siteID].Environment("stage").Media, "nothing changes before the person decides")

	r, err := ops.RequestMove(context.Background(), agent, ask.Move)
	require.NoError(t, err)
	assert.Equal(t, "apr_env", r.ID)
	assert.Equal(t, approval.PurposeSiteFolder, approvals.envSubmitted[0].Purpose)

	said := agent
	said.Decided = ask.Move.Key()
	_, err = set(ops, said, "stage", mount("news/draft"))
	require.NoError(t, err)
	assert.Equal(t, "news/draft", store.sites[siteID].Environment("stage").Media[0].Folder)

	_, err = set(ops, said, "stage", site.Mount{Prefix: "/news/"})
	require.ErrorAs(t, err, &ask, "an answer carries out one change, never the next")
	store.sites[siteID].Environment("stage").WhoMayRelease = releasepolicy.Anyone
	_, err = set(ops, agent, "stage", site.Mount{Prefix: "/news/"})
	require.NoError(t, err, "an environment agents may release into takes it")
	assert.Empty(t, store.sites[siteID].Environment("stage").Media)
}

func TestFolders_APersonChangesWhatTheyMayRelease(t *testing.T) {
	ops, store, approvals, lib := foldered(t)
	_, err := set(ops, owner, "stage", mount("news/draft"))
	require.NoError(t, err)

	res, err := set(ops, owner, envProd, mount("news/draft"))
	require.NoError(t, err)
	assert.Equal(t, StatusAwaitingApproval, res.Status, "prod requires approval")
	assert.Empty(t, store.sites[siteID].Environment(envProd).Media)
	assert.NotContains(t, approvals.envSubmitted[0].Reason, "From an agent")
	approvals.envApproved = true
	res, err = set(ops, owner, envProd, mount("news/draft"))
	require.NoError(t, err)
	assert.Equal(t, StatusDone, res.Status)

	lib.fail = site.ErrFoldersMoved
	_, err = set(ops, owner, "stage", site.Mount{Prefix: "/news/"})
	require.ErrorContains(t, err, "try again")
	lib.fail = errors.New("down")
	_, err = set(ops, owner, "stage", site.Mount{Prefix: "/news/"})
	require.ErrorContains(t, err, "down")
}

func TestFolders_Refusals(t *testing.T) {
	ops, _, _, _ := foldered(t)
	for name, tc := range map[string]struct {
		actor sitesvc.Actor
		m     site.Mount
		want  string
	}{
		"a folder the caller cannot read":  {owner, mount("payroll"), "that you can read"},
		"a prefix the site does not serve": {owner, site.Mount{Prefix: "/x/", Scope: "global", Folder: "news/live"}, "serves no folder at /x/"},
		"no prefix":                        {owner, site.Mount{Scope: "global", Folder: "news/live"}, "prefix"},
		"an unknown library":               {owner, site.Mount{Prefix: "/news/", Scope: "x", Folder: "news/live"}, "scope"},
		"someone who does not manage it":   {stranger, mount("news/draft"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := set(ops, tc.actor, "stage", tc.m)
			require.ErrorContains(t, err, tc.want)
		})
	}
	bare, _, _ := fixture(t)
	_, err := set(bare, owner, "stage", mount("news/live"))
	require.ErrorContains(t, err, "cannot mount media")
	_, err = ops.SetEnvironment(context.Background(), owner, "nope", "stage", sitesvc.EnvironmentChange{Folders: []site.FolderChange{{Prefix: "/news/", Scope: "global", Folder: "news/live"}}})
	require.ErrorIs(t, err, site.ErrNotFound)
}

func TestFolders_AskingForHowItStandsChangesNothing(t *testing.T) {
	ops, store, _, lib := foldered(t)
	lib.fail = errors.New("written")
	_, err := set(ops, agent, "stage", site.Mount{Prefix: "/news/"})
	require.NoError(t, err)
	store.sites[siteID].Environment("stage").Media = []site.Mount{mount("news/draft")}
	_, err = set(ops, agent, "stage", mount("news/draft"))
	require.NoError(t, err)
}

func TestUpdate_AnAgentsChangeOfASharedFolderWaits(t *testing.T) {
	ops, store, _, _ := foldered(t)
	ctx := context.Background()
	update := func(a sitesvc.Actor, m ...site.Mount) error {
		_, err := ops.Update(ctx, a, "marketing", sitesvc.UpdateRequest{Media: &m})
		return err
	}
	second := site.Mount{Prefix: "/faq/", Scope: "global", Folder: "news/live"}
	require.NoError(t, update(agent, mount("news/live"), second), "a new prefix changes nothing anyone sees")
	store.sites[siteID].Media = []site.Mount{mount("news/live")}

	var ask *PersonDecisionError
	require.ErrorAs(t, update(agent, mount("news/draft")), &ask)
	assert.Contains(t, ask.Move.Question(), "prod, stage")
	require.ErrorAs(t, update(agent), &ask, "so does taking it away")
	require.ErrorContains(t, update(agent, site.Mount{Prefix: "/news/"}), "folder")
	require.Error(t, update(sitesvc.Actor{Email: stranger.Email, Agent: true}, mount("news/draft")))

	for _, e := range []string{"stage", envProd} {
		store.sites[siteID].Environment(e).Media = []site.Mount{mount("news/live")}
	}
	require.NoError(t, update(agent, mount("news/draft")), "every environment people use has its own folder")
	require.NoError(t, update(owner), "a person is not asked")
}
