package projectwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// TestHistories holds #3159's rule: each item's history is shown as far as the
// item's own history page shows it.
func TestHistories(t *testing.T) {
	it := judged()
	it.checker = viewers{omar + "/edit/a1": true, priya + "/history/a1": true}
	all := func(id string) timeline.Reach { return timeline.Reach{Key: id, Whole: true} }
	type reach = map[string]timeline.Reach
	for _, tc := range []struct {
		name, kind, who string
		admin           bool
		ids             []string
		want            reach
	}{
		{"an application", project.KindApplication, priya, false, []string{"shop"}, reach{"shop": all("shop")}},
		{"an automation", project.KindAutomation, priya, false, []string{"s1"}, reach{"s1": all("s1")}},
		{"a site's manager", project.KindSite, "lena@example.com", false, []string{"private", "gone"}, reach{"private": {Key: "private", Whole: true, Environments: []string{}}}},
		{"a shared prompt, and a personal one sent to a person", project.KindPrompt, omar, false, []string{"weekly", "mine"}, reach{"weekly": {Key: "weekly"}}},
		{"one's own prompt", project.KindPrompt, priya, false, []string{"mine", "gone"}, reach{"mine": all("mine")}},
		{"a prompt's administrator", project.KindPrompt, root, true, []string{"mine"}, reach{"mine": all("mine")}},
		{"an asset's editor", project.KindAsset, omar, false, []string{"a1"}, reach{"a1": {Key: "a1", Versions: true}}},
		{"an asset's reader with history", project.KindAsset, priya, false, []string{"a1"}, reach{"a1": {Key: "a1", Versions: true, Newest: 2}}},
		{"an asset's reader without", project.KindAsset, priya, false, []string{"a2"}, reach{"a2": {Key: "a2", Newest: 2}}},
		{"an asset's administrator", project.KindAsset, root, true, []string{"a2"}, reach{"a2": {Key: "a2", Whole: true, Versions: true}}},
	} {
		got, err := it.Histories(context.Background(), project.Actor{Email: tc.who, Admin: tc.admin}, tc.kind, tc.ids)
		require.NoError(t, err)
		assert.Equal(t, tc.want, got, tc.name)
	}

	got, err := it.Histories(context.Background(), project.Actor{Email: priya}, project.KindSite, []string{"private"})
	require.NoError(t, err)
	require.Contains(t, got, "private")
	assert.False(t, got["private"].Whole)
	st := it.siteByName(context.Background(), "private")
	for n, e := range st.Environments {
		assert.Equal(t, e.Name, got["private"].Environments[n])
	}

	_, err = it.Histories(context.Background(), project.Actor{Email: priya}, project.KindAsset, []string{"broken"})
	require.ErrorIs(t, err, errGone)
	it.batch.assets, it.prompts = nil, nil
	for _, kind := range []string{project.KindAsset, project.KindPrompt} {
		got, err = it.Histories(context.Background(), project.Actor{Email: priya}, kind, []string{"a1"})
		require.NoError(t, err)
		assert.Empty(t, got)
	}
}

// Someone whose roles name no persona reads no earlier versions, and neither
// does a persona that does not turn them on.
func TestPortalPermissions(t *testing.T) {
	reg, on := persona.NewRegistry(), true
	require.NoError(t, reg.Register(&persona.Persona{Name: "viewer", Roles: []string{"viewer"}}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "editor", Roles: []string{"editor"}, Portal: &persona.PortalAccess{History: &on}}))
	may := func(role string) bool { return persona.On(portalPermissions(reg)([]string{role}).History) }
	assert.False(t, may("nobody"))
	assert.False(t, may("viewer"))
	assert.True(t, may("editor"))
}

// TestWhoReadsTheCommentsOfATimeline (#3735): whoever Feedback is open to in
// the portal reads them, an administrator always, and an external person those
// that are shared.
func TestWhoReadsTheCommentsOfATimeline(t *testing.T) {
	off := false
	opens := map[string]persona.PortalAccess{
		"staff": {}, "no-feedback": {Feedback: &off}, "client": {External: true}, "quiet-client": {External: true, Feedback: &off},
	}
	may := discusses(func(roles []string) persona.PortalAccess { return opens[roles[0]] })
	for who, want := range map[string][2]bool{
		"staff": {true, false}, "no-feedback": {false, false}, "client": {true, true}, "quiet-client": {false, true},
	} {
		reads, sharedOnly := may(project.Actor{Roles: []string{who}})
		assert.Equal(t, want, [2]bool{reads, sharedOnly}, who)
	}
	reads, _ := may(project.Actor{Roles: []string{"no-feedback"}, Admin: true})
	assert.True(t, reads)
	assert.Nil(t, discusses(nil), "nothing says who reads one, so nobody does")
}
