package site

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnvironmentChanges(t *testing.T) {
	two := func(change func(*Environment)) *Site {
		st := &Site{Environments: []Environment{{Name: "dev"}, {Name: "prod", WhoMayRelease: "people", KeepDefault: true}}}
		change(&st.Environments[1])
		return st
	}
	before := two(func(*Environment) {})
	after := two(func(e *Environment) {
		e.InternalView, e.RequiresApproval, e.SharedCacheSeconds, e.KeepDefault, e.Keep = true, true, 60, false, 5
		e.Access, e.WhoMayRelease = AccessApplication, "anyone"
	})
	got := map[string]string{}
	for _, c := range EnvironmentChanges(before, after, "prod") {
		assert.Equal(t, []string{"prod"}, c.Environments)
		got[c.Kind+" "+c.Action] = c.Detail
	}
	assert.Equal(t, map[string]string{
		"access " + ActionInternalView: "true", "settings " + ActionSignIn: AccessApplication, "settings " + ActionWhoMayRelease: "anyone",
		"settings " + ActionApprovalRule: "true", "settings " + ActionSharedCache: "60", "settings " + ActionKeepReleases: "5",
	}, got)
	assert.Empty(t, EnvironmentChanges(before, before, "prod"))
	assert.Empty(t, EnvironmentChanges(before, after, "gone"))

	more := &Site{Environments: append([]Environment{{Name: "dev"}, {Name: "stage", InternalView: true}}, before.Environments[1])}
	added := EnvironmentChanges(before, more, "stage")
	assert.Equal(t, []string{ActionEnvAdded, ActionInternalView}, []string{added[0].Action, added[1].Action})
	assert.Equal(t, "stage", EnvironmentChanges(before, more, "prod")[0].Detail, "it comes after another one now")
}

func TestDomainChanges(t *testing.T) {
	before := []Domain{{Hostname: "a.example.org", Environment: "prod", Primary: true}, {Hostname: "b.example.org", Environment: "stage", Public: true}, {Hostname: "c.example.org", Environment: "prod"}}
	after := []Domain{{Hostname: "A.example.org", Environment: "prod"}, {Hostname: "b.example.org", Environment: "prod", Primary: true}, {Hostname: "d.example.org", Environment: "prod", Mode: DomainRedirect, Public: true}}
	changes := DomainChanges(before, after)
	got := make([]string, 0, len(changes))
	for _, c := range changes {
		assert.Equal(t, SubjectDomain, c.SubjectKind)
		got = append(got, c.Subject+" "+c.Action+" "+c.Detail)
	}
	assert.Equal(t, []string{
		"c.example.org " + ActionDomainRemove + " ", "b.example.org " + ActionDomainMove + " stage", "b.example.org " + ActionDomainSignIn + " ", "b.example.org " + ActionDomainMain + " ",
		"d.example.org " + ActionDomainAdd + " ", "d.example.org " + ActionDomainPublic + " ", "d.example.org " + ActionDomainMode + " " + DomainRedirect,
	}, got)
	assert.True(t, SameDomains(before, before))
	assert.False(t, SameDomains(before, after))
}
