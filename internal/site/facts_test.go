package site

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

func TestDomainChangesByAction(t *testing.T) {
	was := []Domain{{Hostname: "a.example.com", Environment: "prod"}, {Hostname: "gone.example.com", Environment: "dev"}}
	is := []Domain{{Hostname: "A.example.com", Environment: "prod", Primary: true, Public: true, Mode: DomainRedirect}, {Hostname: "new.example.com", Environment: "stage"}}
	actions := map[string][]string{}
	for _, c := range DomainChanges(was, is) {
		actions[c.Subject] = append(actions[c.Subject], c.Action)
	}
	assert.ElementsMatch(t, []string{ActionDomainPublic, ActionDomainMain, ActionDomainMode}, actions["A.example.com"], "a name in capitals is the same domain")
	assert.Len(t, actions["gone.example.com"], 1)
	assert.NotEmpty(t, actions["new.example.com"])
	assert.Empty(t, DomainChanges(is, is))
	back := DomainChanges(is[:1], []Domain{{Hostname: "a.example.com", Environment: "prod"}})
	require.Len(t, back, 2)
	assert.Equal(t, ActionDomainSignIn, back[0].Action)
	assert.Equal(t, DomainServe, back[1].Detail, "a domain with no mode serves")
}

func TestSameDomains(t *testing.T) {
	a := []Domain{{Hostname: "a.example.com", Environment: "prod"}, {Hostname: "b.example.com", Environment: "prod", Public: true}}
	same := []Domain{{Hostname: "B.example.com", Environment: "prod", Public: true}, {Hostname: "a.example.com", Environment: "prod", Mode: DomainServe}}
	assert.True(t, SameDomains(a, same))
	assert.False(t, SameDomains(a, a[:1]))
	for name, change := range map[string]func(*Domain){
		"environment": func(d *Domain) { d.Environment = "dev" }, "public": func(d *Domain) { d.Public = true },
		"main": func(d *Domain) { d.Primary = true }, "mode": func(d *Domain) { d.Mode = DomainRedirect }, "name": func(d *Domain) { d.Hostname = "c.example.com" },
	} {
		other := []Domain{a[0], a[1]}
		change(&other[0])
		assert.False(t, SameDomains(a, other), name)
	}
}

func TestUpdateAndShareChanges(t *testing.T) {
	before := &Site{Description: "old", OwnerEmail: "dana@example.com"}
	assert.Empty(t, UpdateChanges(before, before, false))
	assert.Equal(t, []Change{
		{Kind: ChangeSettings, Action: ActionDescription},
		{Kind: ChangeAccess, Action: ActionOwner, Subject: "sam@example.com", SubjectKind: SubjectPerson, Detail: "dana@example.com"},
		{Kind: ChangeSettings, Action: ActionFolders},
	}, UpdateChanges(before, &Site{Description: "new", OwnerEmail: "sam@example.com"}, true))

	c := ShareChange(ActionUnshared, &Grant{Email: "sam@example.com", Level: "manage", Environments: []string{"prod"}})
	assert.Equal(t, [4]string{"sam@example.com", SubjectPerson, "manage", ActionUnshared}, [4]string{c.Subject, c.SubjectKind, c.Detail, c.Action})
	assert.Equal(t, []string{"prod"}, c.Environments)
	c = ShareChange(ActionUnshared, &Grant{Persona: "analyst"})
	assert.Equal(t, [2]string{"analyst", SubjectPersona}, [2]string{c.Subject, c.SubjectKind})
}

func TestVersionsOfSettings(t *testing.T) {
	st := &Site{Name: "web", Description: "d", OwnerEmail: "dana@example.com", MainEnvironment: "prod"}
	v := st.Version()
	st.UpdatedAt = time.Now()
	assert.Equal(t, v, st.Version())
	st.MainEnvironment = "stage"
	assert.NotEqual(t, v, st.Version())

	e := &Environment{Name: "prod", Release: 4}
	was := e.Version()
	e.Release = 5
	assert.Equal(t, was, e.Version(), "a release is no change of the settings")
	e.KeepReleases = new(9)
	assert.NotEqual(t, was, e.Version())
}

// Only the thing a page was opened on compares the version it sent.
func TestCompares(t *testing.T) {
	ctx := Comparing(context.Background(), OfSite)
	assert.False(t, Compares(ctx, OfSite), "no version was sent")
	ctx = basedon.With(ctx, "v1")
	assert.True(t, Compares(ctx, OfSite))
	assert.False(t, Compares(ctx, OfEnvironment))
}

func TestBefore(t *testing.T) {
	st := &Site{Environments: []Environment{{Name: "dev"}, {Name: "stage"}, {Name: "prod"}}}
	assert.Equal(t, "stage", st.Before("prod"))
	assert.Empty(t, st.Before("dev"))
	assert.Empty(t, st.Before("test"))
}

func TestJobs(t *testing.T) {
	check := Job{Kind: JobCheck, CreatedBy: "dana@example.com"}
	assert.True(t, check.For("dana@example.com"))
	assert.False(t, check.For("sam@example.com"), "what one person asked for is theirs alone")
	assert.False(t, Job{Kind: JobCapture}.For(""), "and nobody's is not everybody's")
	assert.True(t, Job{Kind: "publish", CreatedBy: "dana@example.com"}.For("sam@example.com"))

	at := func(j Job) [2]int { j = j.Placed(); return [2]int{j.Step, j.Steps} }
	assert.Equal(t, [2]int{1, 4}, at(Job{Phase: PhaseWaiting}))
	assert.Equal(t, [2]int{1, 4}, at(Job{Phase: PhaseReading}))
	assert.Equal(t, [2]int{2, 4}, at(Job{Phase: PhaseWriting}))
	assert.Equal(t, [2]int{3, 4}, at(Job{Phase: PhaseRendering}))
	assert.Equal(t, [2]int{4, 4}, at(Job{Phase: "Switching"}))
	assert.Equal(t, [2]int{1, 1}, at(check))
	assert.Equal(t, [2]int{2, 7}, at(Job{Kind: JobCapture, Done: 2, Total: 7}))
}

// Somebody who may open a site and not manage it learns no name of a file.
func TestForViewersAndNamed(t *testing.T) {
	r := &Release{Number: 3, Source: "store.zip", Files: []File{{Path: "secret-plan.html"}}, Redirects: []Redirect{{From: "/old"}}, Headers: []HeaderRule{{}}}
	seen := r.ForViewers()
	assert.Equal(t, 3, seen.Number)
	assert.Empty(t, seen.Source)
	assert.Empty(t, seen.Files)
	assert.NotNil(t, seen.Redirects)
	assert.Empty(t, seen.Redirects)
	assert.Empty(t, seen.Headers)
	assert.Len(t, r.Files, 1, "the release itself is unchanged")

	named := (&Site{ID: "site_1", Name: "web", OwnerEmail: "dana@example.com", Description: "the launch", Environments: []Environment{{Name: "prod"}}}).Named()
	assert.Equal(t, &Site{Name: "web", OwnerEmail: "dana@example.com", Environments: []Environment{}, Media: []Mount{}}, named)
}

func TestNotServed(t *testing.T) {
	now := Release{Number: 8, CreatedBy: "sam@example.com"}
	require.NoError(t, NotServed("prod", "stage", 8, now))
	err := NotServed("prod", "stage", 7, now)
	var newer *basedon.NewerError
	require.ErrorAs(t, err, &newer)
	assert.Equal(t, 8, newer.Current)
	assert.Contains(t, err.Error(), "prod takes only the release stage serves, and stage serves release 8, not 7.")
}
