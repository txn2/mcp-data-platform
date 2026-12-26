package projectsecret

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// projects is "web" with "booking" below it, "empty", and "old", archived.
type projects struct {
	project.Repo
	links []project.Link
	err   error
}

var every = []project.Project{
	{ID: "web", Name: "Acme website", Status: project.StatusActive},
	{ID: "booking", Name: "Acme booking app", ParentID: "web", Status: project.StatusActive},
	{ID: "empty", Name: "Beta", Status: project.StatusActive},
	{ID: "old", Name: "Gamma", Status: project.StatusArchived},
}

func (projects) All(context.Context) ([]project.Project, error) { return every, nil }

func (projects) Visible(_ context.Context, email string, _ []string) ([]project.Project, error) {
	if email == "nobody@example.com" {
		return nil, nil
	}
	return every[:2], nil
}

func (projects) Members(_ context.Context, ids []string) (map[string][]project.Member, error) {
	out := map[string][]project.Member{}
	if slices.Contains(ids, "web") {
		for _, who := range []string{"owner@example.com", "member@example.com"} {
			out["web"] = append(out["web"], project.Member{ProjectID: "web", Email: who, Role: project.RoleMember})
		}
	}
	return out, nil
}

func (projects) Chain(_ context.Context, id string) ([]string, error) {
	if id == "booking" {
		return []string{"booking", "web"}, nil
	}
	return []string{id}, nil
}

func (projects) Get(_ context.Context, id string) (*project.Project, error) {
	for _, p := range every {
		if p.ID == id {
			return &p, nil
		}
	}
	return nil, project.ErrNotFound
}

func (p projects) Links(_ context.Context, ids []string) ([]project.Link, error) {
	out := []project.Link{}
	for _, l := range p.links {
		if slices.Contains(ids, l.ProjectID) {
			out = append(out, l)
		}
	}
	return out, p.err
}

// uses answers the connections each automation uses.
type uses struct {
	by  map[string][]string
	err error
}

func (u uses) Uses(_ context.Context, _ project.Actor, work []project.Item) ([]project.Use, error) {
	out := []project.Use{{Kind: project.KindDataset, ID: "t"}}
	for _, w := range work {
		for _, c := range u.by[w.ID] {
			out = append(out, project.Use{Kind: project.KindConnection, ID: c, By: []project.ItemRef{{Kind: w.Kind, ID: w.ID, Name: w.ID}}})
		}
	}
	return out, u.err
}

// source is the platform's facts: booking belongs to owner@example.com.
type source struct {
	apps   map[string]Application
	conns  []Connection
	stored []secretstore.Secret
	err    error
}

func (s source) Applications(_ context.Context, actor project.Actor, names []string) (map[string]Application, error) {
	out := map[string]Application{}
	for _, n := range names {
		if app, ok := s.apps[n]; ok {
			app.Editable = actor.Admin || (n == "booking" && actor.Email == "owner@example.com")
			out[n] = app
		}
	}
	return out, s.err
}

func (s source) Connections(context.Context) ([]Connection, error)     { return s.conns, s.err }
func (s source) Secrets(context.Context) ([]secretstore.Secret, error) { return s.stored, s.err }

var (
	ctx    = context.Background()
	at     = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	admin  = project.Actor{Email: "admin@example.com", Admin: true}
	owner  = project.Actor{Email: "owner@example.com"}
	member = project.Actor{Email: "member@example.com"}
	nobody = project.Actor{Email: "nobody@example.com"}
)

func stored(name string, conns ...string) secretstore.Secret {
	return secretstore.Secret{
		Name: name, Kind: secretstore.KindValue, Description: "about " + name, AllowConnections: conns, AllowPersonas: []string{"finance"},
		UpdatedBy: "sam@example.com", UpdatedAt: at,
	}
}

func appSecret(app, name, person string, day int) secretstore.AppSecret {
	return secretstore.AppSecret{Name: "app/" + app + "/" + name, Secret: name, Person: person, Kind: "value", SetBy: person + "setter@example.com", SetAt: at.AddDate(0, 0, day)}
}

// fixture is the ticket's project: an application that stores a secret, names
// another in prod and a third as its sign-in's, and a connection whose
// configuration names a fourth; a connection the automation uses that the
// project does not link, and a secret allowed there; and a linked one.
func fixture() *Finder {
	return &Finder{
		Projects: &project.Service{
			Repo: projects{links: []project.Link{
				{ProjectID: "web", Kind: project.KindApplication, ItemID: "booking"},
				{ProjectID: "web", Kind: project.KindConnection, ItemID: "trino/warehouse"},
				{ProjectID: "web", Kind: project.KindAutomation, ItemID: "sync"},
				{ProjectID: "web", Kind: project.KindSecret, ItemID: "registrar-login"},
				{ProjectID: "booking", Kind: project.KindApplication, ItemID: "calendar"},
				{ProjectID: "booking", Kind: project.KindApplication, ItemID: "booking"},
				{ProjectID: "booking", Kind: project.KindApplication, ItemID: "gone"},
				{ProjectID: "booking", Kind: project.KindSecret, ItemID: "mail-token"},
				{ProjectID: "old", Kind: project.KindSecret, ItemID: "registrar-login"},
			}},
			Uses: uses{by: map[string][]string{"sync": {"api/vendor"}}},
		},
		Source: source{
			apps: map[string]Application{
				"booking": {
					Name: "booking", Connections: []string{"stripe"},
					Stored: []secretstore.AppSecret{appSecret("booking", "payments-key", "", 0)},
					Names:  append(Names("MAIL_TOKEN", "prod", "Bearer {{secret:mail-token}}"), Named{Secret: "signin", Environment: "prod"}),
				},
				"calendar": {Name: "calendar", Stored: []secretstore.AppSecret{
					appSecret("calendar", "calendar-key", "a", 1), appSecret("calendar", "calendar-key", "b", 3), appSecret("calendar", "calendar-key", "c", 2),
				}},
			},
			conns: []Connection{
				{Kind: "s3", Name: "warehouse", FilledFor: "warehouse", Names: []string{"another-kind"}},
				{Kind: "trino", Name: "warehouse", FilledFor: "warehouse", Names: []string{"warehouse-password"}},
				{Kind: "api", Name: "vendor-instance", FilledFor: "vendor"},
				{Kind: "api", Name: "unrelated", FilledFor: "unrelated", Names: []string{"unrelated-key"}},
			},
			stored: []secretstore.Secret{
				stored("mail-token"), stored("signin"), stored("warehouse-password", "warehouse"), stored("vendor-code", "vendor"), stored("unrelated-key", "unrelated"),
			},
		},
	}
}

// told is each named secret with its reasons, as a person reads them.
func told(v *View) map[string][]string {
	out := map[string][]string{}
	for _, s := range v.Named {
		for _, r := range s.Reasons {
			line := r.Text
			if r.Project != "" {
				line += ", through " + r.ProjectName
			}
			out[s.Name] = append(out[s.Name], line)
		}
	}
	return out
}

// TestOf_Administrator is the ticket's first criterion: every related secret
// by name, with each reason, and nothing that is not related.
func TestOf_Administrator(t *testing.T) {
	v, err := fixture().Of(ctx, admin, "web", false)
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{
		"app/booking/payments-key": {"Stored by the application booking"},
		"mail-token":               {"Used as MAIL_TOKEN in booking/prod"},
		"signin":                   {"Client secret of the sign-in for booking/prod"},
		"warehouse-password":       {"Sent by connection warehouse"},
		"vendor-code":              {"Allowed on connection vendor-instance"},
		"registrar-login":          {"Linked by an administrator"},
	}, told(v))
	assert.Zero(t, v.Hidden)
	byName := map[string]Secret{}
	for _, s := range v.Named {
		byName[s.Name] = s
	}
	own := byName["app/booking/payments-key"]
	assert.Equal(t, "booking", own.Application)
	assert.Equal(t, "/portal/applications/booking", own.Path)
	assert.Equal(t, []string{"stripe"}, own.AllowConnections)
	assert.Equal(t, "setter@example.com", own.UpdatedBy)
	mail := byName["mail-token"]
	assert.Equal(t, "/portal/admin/secrets/mail-token", mail.Path)
	assert.Equal(t, []string{"finance"}, mail.AllowPersonas)
	assert.Equal(t, "about mail-token", mail.Description)
	assert.False(t, mail.Linked)
	assert.True(t, byName["registrar-login"].Linked)
	assert.True(t, byName["registrar-login"].NotStored, "a linked secret since deleted")
}

// TestOf_SubProjects: a reason the project has itself is not said to come
// through a sub-project, one only a sub-project has is, and people's own
// values are one row with how many there are.
func TestOf_SubProjects(t *testing.T) {
	v, err := fixture().Of(ctx, admin, "web", true)
	require.NoError(t, err)
	got := told(v)
	assert.Equal(t, []string{"Stored by the application booking"}, got["app/booking/payments-key"])
	assert.Equal(t, []string{"Used as MAIL_TOKEN in booking/prod", "Linked by an administrator, through Acme booking app"}, got["mail-token"])
	assert.Equal(t, []string{"Stored by the application calendar, through Acme booking app"}, got["app/calendar/calendar-key"])
	for _, s := range v.Named {
		if s.Name == "app/calendar/calendar-key" {
			assert.Equal(t, 3, s.People)
			assert.Equal(t, at.AddDate(0, 0, 3), *s.UpdatedAt)
			assert.Empty(t, s.UpdatedBy, "who stored their own is told on the application alone")
		}
		if s.Name == "mail-token" {
			assert.False(t, s.Linked, "linked to the sub-project, not to this one")
		}
	}
}

// TestOf_OwnerAndMember is the third criterion: an owner sees their
// application's own secret by name, anyone else only how many there are, and
// neither answer holds another name anywhere.
func TestOf_OwnerAndMember(t *testing.T) {
	f := fixture()
	v, err := f.Of(ctx, owner, "web", false)
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"app/booking/payments-key": {"Stored by the application booking"}}, told(v))
	assert.Equal(t, 5, v.Hidden)
	noNames(t, v, "mail-token", "signin", "warehouse-password", "vendor-code", "registrar-login", "warehouse", "vendor")

	v, err = f.Of(ctx, member, "web", true)
	require.NoError(t, err)
	assert.Equal(t, &View{Named: []Secret{}, Hidden: 7}, v)
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	assert.JSONEq(t, `{"named": [], "hidden": 7}`, string(raw))

	_, err = f.Of(ctx, nobody, "web", false)
	require.ErrorIs(t, err, project.ErrNotFound)
}

func noNames(t *testing.T, v *View, names ...string) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	for _, n := range names {
		assert.NotContains(t, string(raw), `"`+n+`"`)
	}
}

// TestOf_GuessingTellsNothing: an owner who names a secret they guessed in
// their own variable reads the same answer whether the project's work uses
// it, it is stored and unused, or there is none.
func TestOf_GuessingTellsNothing(t *testing.T) {
	for _, sub := range []bool{false, true} {
		guessing(t, sub)
	}
}

func guessing(t *testing.T, sub bool) {
	t.Helper()
	answer := func(guess string) string {
		f := fixture()
		src, _ := f.Source.(source)
		app := src.apps["booking"]
		app.Names = append(app.Names, Names("GUESS", "dev", "{{secret:"+guess+"}}")...)
		src.apps["booking"] = app
		v, err := f.Of(ctx, owner, "web", sub)
		require.NoError(t, err)
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		return string(raw)
	}
	none := answer("none-of-that-name")
	for _, guess := range []string{"warehouse-password", "registrar-login", "unrelated-key", "app/calendar/calendar-key"} {
		assert.Equal(t, none, answer(guess), "%s: one the work uses, one linked, one stored and unused, another application's", guess)
	}
}

// TestOf_CodeAndUnknownNames: a one-time code is a totp secret, and a name
// nothing stores is marked for an administrator.
func TestOf_CodeAndUnknownNames(t *testing.T) {
	f := fixture()
	src, _ := f.Source.(source)
	app := src.apps["booking"]
	app.Names = Names("LOGIN", "", "{{totp:vendor-code}} {{secret:never-stored}}")
	app.Names = append(app.Names, Named{Secret: "app/booking/forgotten"}, Named{Secret: ""})
	src.apps["booking"] = app
	v, err := f.Of(ctx, admin, "web", false)
	require.NoError(t, err)
	got := map[string]Secret{}
	for _, s := range v.Named {
		got[s.Name] = s
	}
	assert.Equal(t, "Used as LOGIN in booking", got["vendor-code"].Reasons[0].Text)
	assert.True(t, got["never-stored"].NotStored)
	assert.True(t, got["app/booking/forgotten"].NotStored)
	assert.NotContains(t, got, "")
	assert.Equal(t, secretstore.KindTOTP, (&related{facts: &facts{}}).secret("never-stored", &entry{totp: true}, nil).Kind)
}

// TestCountsAndProjectsOf: what the Secrets page's filter shows, an
// administrator's alone.
func TestCountsAndProjectsOf(t *testing.T) {
	f := fixture()
	counts, err := f.Counts(ctx, admin, true)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"web": 7, "booking": 4, "empty": 0}, counts)
	counts, err = f.Counts(ctx, admin, false)
	require.NoError(t, err)
	assert.Equal(t, 6, counts["web"])
	in, err := f.ProjectsOf(ctx, admin, []string{"mail-token", "unrelated-key"})
	require.NoError(t, err)
	assert.Len(t, in["mail-token"], 2)
	assert.Equal(t, []project.Ref{}, in["unrelated-key"])
	_, err = f.Counts(ctx, owner, true)
	require.ErrorIs(t, err, project.ErrNotAllowed)
	_, err = f.ProjectsOf(ctx, member, []string{"mail-token"})
	require.ErrorIs(t, err, project.ErrNotAllowed)
}

// TestErrorsNameNothing: a source that fails is logged, and the caller is told
// only that the secrets could not be read.
func TestErrorsNameNothing(t *testing.T) {
	var log bytes.Buffer
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(prior) })
	down := errors.New(`reading secret "mail-token": down`)
	links := fixture()
	links.Projects.Repo = projects{err: down}
	facts := fixture()
	facts.Source = source{err: down}
	used := fixture()
	used.Projects.Uses = uses{err: down}
	for name, f := range map[string]*Finder{"links": links, "facts": facts, "uses": used} {
		_, err := f.Of(ctx, member, "web", false)
		require.Error(t, err, name)
		assert.Equal(t, "the project's secrets could not be read", err.Error(), name)
		if name != "uses" {
			_, err = f.Counts(ctx, admin, false)
			require.Error(t, err, name)
		}
	}
	assert.Contains(t, log.String(), "down")
	none := fixture()
	none.Projects.Uses = nil
	v, err := none.Of(ctx, admin, "empty", false)
	require.NoError(t, err)
	assert.Equal(t, &View{Named: []Secret{}}, v)
}
