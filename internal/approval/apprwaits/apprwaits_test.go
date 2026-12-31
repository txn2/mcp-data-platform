package apprwaits

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
)

func waitsOf(t *testing.T, p People, reader approval.Actor, of ...*approval.Request) map[string]waitson.On {
	t.Helper()
	got, err := p.WaitsOn(context.Background(), reader, of)
	require.NoError(t, err)
	return got
}

// TestWaitsOn is who a request waits on (#3600), by the first rule that fits:
// the people it names, whoever asked when they may decide it, the owner when
// they may, and the queue of those who may. It never names somebody who may not
// decide.
func TestWaitsOn(t *testing.T) {
	const boss, chief = "boss@example.com", "chief@example.com"
	s := People{
		Approvers: func(context.Context) []string { return []string{"Boss@example.com", chief, "gone@example.com"} },
		Left:      func(email string) bool { return strings.HasPrefix(email, "gone@") },
		Members: func(_ context.Context, persona string) []string {
			return map[string][]string{"finance": {"Fay@example.com"}}[persona]
		},
	}
	release := func(asked, owner string) approval.Request {
		return approval.Request{SubjectKind: approval.SubjectSiteRelease, Purpose: approval.PurposeSitePromote, RequesterEmail: asked, Owner: owner}
	}
	call := func(asked string, approvers ...string) approval.Request {
		return approval.Request{SubjectKind: approval.SubjectCall, RequesterEmail: asked, Approvers: approvers}
	}
	file := func(asked, owner, needs string, approvers ...string) approval.Request {
		return approval.Request{
			SubjectKind: approval.SubjectFile, RequesterEmail: asked, Owner: owner, Approvers: approvers,
			File: &approval.File{NeededBy: []approval.FileNeed{{Owner: needs}}},
		}
	}
	admins := waitson.InQueue()
	for name, tc := range map[string]struct {
		r    approval.Request
		want waitson.On
	}{
		"an administrator's own":            {release(boss, boss), waitson.ByName(waitson.Asked, "", boss)},
		"their own, of another's site":      {release(boss, chief), waitson.ByName(waitson.Asked, "", boss)},
		"a member's, of an administrator's": {release("cam@example.com", boss), waitson.ByName(waitson.Owner, "site", boss)},
		"a member's, of their own":          {release("cam@example.com", "cam@example.com"), admins},
		"the owner cannot sign in any more": {release("cam@example.com", "gone@example.com"), admins},
		"nobody owns it":                    {release("cam@example.com", ""), admins},
		"it names a person":                 {call(boss, "Cam@example.com"), waitson.ByName(waitson.Named, "", "cam@example.com")},
		"it names whoever asked":            {call("cam@example.com", "cam@example.com"), admins},
		"it names somebody who left":        {call("cam@example.com", "gone@example.com"), admins},
		"it names a persona":                {call("cam@example.com", "finance"), waitson.InQueue("finance")},
		"a persona, for an administrator":   {call(boss, "finance"), waitson.ByName(waitson.Asked, "", boss)},
		"a person besides a persona":        {call("cam@example.com", "finance", "lee@example.com"), waitson.ByName(waitson.Named, "", "lee@example.com")},
		"the approver's own run needs it":   {file("cam@example.com", "", "lee@example.com", "lee@example.com"), admins},
		"the owner is of the persona":       {file("cam@example.com", "fay@example.com", "cam@example.com", "finance"), waitson.ByName(waitson.Owner, "file", "fay@example.com")},
	} {
		tc.r.ID, tc.r.Status, tc.r.CreatedAt = "r", approval.StatusPending, time.Now()
		got := waitsOf(t, s, approval.Actor{}, &tc.r)
		assert.Equal(t, tc.want, got["r"], name)
	}
	done := release(boss, boss)
	done.Status = approval.StatusApproved
	assert.Empty(t, waitsOf(t, s, approval.Actor{}, &done), "a decided request waits on nobody")
}

// TestWaitsOn_TheReaderIsAnAdministratorNow: a reader whose roles make them one
// is one, whatever the directory last recorded.
func TestWaitsOn_TheReaderIsAnAdministratorNow(t *testing.T) {
	r := &approval.Request{ID: "r", Status: approval.StatusPending, CreatedAt: time.Now(), SubjectKind: approval.SubjectScript, RequesterEmail: "new@example.com", Owner: "new@example.com"}
	s := People{}
	assert.Equal(t, waitson.InQueue(), waitsOf(t, s, approval.Actor{}, r)["r"])
	assert.True(t, waitsOf(t, s, approval.Actor{Email: "New@example.com", Admin: true}, r)["r"].Is("new@example.com"))
}

func TestOwned(t *testing.T) {
	for kind, want := range map[string]string{
		approval.SubjectFile: "file", approval.SubjectSiteEnvironment: "site", approval.SubjectApplication: "application",
		approval.SubjectApplicationEnvironment: "application", approval.SubjectScriptVersion: "automation", approval.SubjectPlan: "automation",
	} {
		assert.Equal(t, want, owned(&approval.Request{SubjectKind: kind}), kind)
	}
}

// TestAsked is who is told that a request waits (#3600): the people it waits
// on, or its queue without its requester. An administrator who made it in the
// portal knows of it (#2725); one whose agent made it is told, and nobody else.
func TestAsked(t *testing.T) {
	const boss, chief = "boss@example.com", "chief@example.com"
	ctx := context.Background()
	left := "nobody"
	p := People{
		Approvers: func(context.Context) []string { return []string{boss, "Chief@example.com", chief} },
		Members: func(_ context.Context, persona string) []string {
			return map[string][]string{"finance": {"Fay@example.com", "cam@example.com"}}[persona]
		},
		Left: func(email string) bool { return email == left },
	}
	release := &approval.Request{SubjectKind: approval.SubjectSiteRelease, RequesterEmail: boss, Owner: "cam@example.com"}
	inPortal := approval.Actor{Email: boss, Admin: true}
	byAgent := inPortal
	byAgent.Agent = true
	assert.Empty(t, p.Asked(ctx, inPortal, release))
	assert.Equal(t, []string{boss}, p.Asked(ctx, byAgent, release))

	cam := approval.Actor{Email: "cam@example.com"}
	theirs := *release
	theirs.RequesterEmail = cam.Email
	assert.Equal(t, []string{boss, chief}, p.Asked(ctx, cam, &theirs), "each administrator once, whatever the case of their address")
	theirs.Owner = boss
	assert.Equal(t, []string{boss}, p.Asked(ctx, cam, &theirs))

	call := &approval.Request{SubjectKind: approval.SubjectCall, RequesterEmail: cam.Email}
	for _, tt := range []struct{ named, want []string }{
		{nil, []string{boss, chief}},
		{[]string{"nobody-has-this"}, []string{boss, chief}},
		{[]string{"finance"}, []string{"fay@example.com"}},
		{[]string{approval.Administrators, "finance"}, []string{"fay@example.com", boss, chief}},
		{[]string{"finance", "Lee@example.com", "lee@example.com", cam.Email}, []string{"lee@example.com"}},
	} {
		call.Approvers = tt.named
		assert.Equal(t, tt.want, p.Asked(ctx, cam, call), "%v", tt.named)
	}
	call.Approvers = []string{"lee@example.com"}
	call.RequesterEmail = boss
	assert.Equal(t, []string{"lee@example.com"}, p.Asked(ctx, inPortal, call), "who it names is told of an administrator's own held call")
	left = "fay@example.com"
	call.Approvers, call.RequesterEmail = []string{"finance"}, cam.Email
	assert.Empty(t, p.Asked(ctx, cam, call), "somebody who can no longer sign in is told of nothing")
	assert.Empty(t, People{}.Asked(ctx, cam, call))
}

// failing is a store of who has requests that cannot be read.
type failing struct{}

func (failing) States(context.Context, string, []string) (map[string]holding.State, error) {
	return nil, errors.New("down")
}

// TestTeller is #3710: an agent is told who a request waits on and where it
// opens. A person outside is told whether it is theirs and never whose else, a
// decided request says neither, and one whose holder cannot be read still says
// where it opens.
func TestTeller(t *testing.T) {
	outside := false
	p := People{Approvers: func(context.Context) []string { return []string{"ann@example.com"} }}
	tell := func(p People, reader string) (named, decided approval.Request) {
		named = approval.Request{ID: "apr_1", Status: approval.StatusPending, SubjectKind: approval.SubjectCall, RequesterEmail: "sam@example.com", Approvers: []string{"dana@example.com", "kim@partner.example"}}
		decided = approval.Request{ID: "apr_2", Status: approval.StatusApproved}
		p.Teller("https://platform.example.com", func(context.Context) bool { return outside })(
			context.Background(), approval.Actor{Email: reader, Agent: true}, &named, &decided)
		return named, decided
	}
	r, done := tell(p, "sam@example.com")
	require.NotNil(t, r.WaitsOn)
	assert.Equal(t, []string{"dana@example.com", "kim@partner.example"}, r.WaitsOn.People)
	assert.Equal(t, "https://platform.example.com/portal/approvals/apr_1", r.URL)
	assert.Nil(t, done.WaitsOn)
	assert.Empty(t, done.URL)

	outside = true
	r, _ = tell(p, "sam@example.com")
	assert.Empty(t, r.WaitsOn.People)
	r, _ = tell(p, "kim@partner.example")
	assert.Equal(t, []string{"kim@partner.example"}, r.WaitsOn.People)

	p.Holdings = failing{}
	r, _ = tell(p, "sam@example.com")
	assert.Nil(t, r.WaitsOn)
	assert.NotEmpty(t, r.URL)
}
