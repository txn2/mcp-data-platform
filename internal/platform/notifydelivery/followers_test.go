package notifydelivery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

type fakeFollowers struct {
	people    []string
	ofProject bool
	workAt    string
	err       error
}

func (f fakeFollowers) WorkAt(context.Context, string) string { return f.workAt }

func (f fakeFollowers) Followers(context.Context, string) (people []string, ofProject bool, err error) {
	return f.people, f.ofProject, f.err
}

func pageStores(f PageFollowers, reach fakeReach) PortalStores {
	return PortalStores{
		KnowledgePages: &fakePages{page: &knowledgepage.Page{ID: "kp1", Title: "OPS-42 Order the tills", CreatedEmail: "maker@b.io"}},
		Participants:   &fakeParticipants{people: []string{"writer@b.io", "stopped@b.io"}},
		Followers:      f, Reach: reach,
	}
}

var pageThread = &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, TargetType: "knowledge_page", KnowledgePageID: "kp1", AuthorEmail: "stopped@b.io"}

// Who follows a project's page is who is told of a comment on it, and of a
// thread's new status only when they wrote in it too (#3596). A person who left
// is told of neither.
func TestFollowersAreTold(t *testing.T) {
	everybody := fakeReach{"maker@b.io": true, "writer@b.io": true, "stopped@b.io": true, "follower@b.io": true}
	for name, c := range map[string]struct {
		followers       PageFollowers
		comment, status []string
	}{
		"a project's page":           {fakeFollowers{people: []string{"writer@b.io", "follower@b.io", "left@b.io"}, ofProject: true}, []string{"follower@b.io", "writer@b.io"}, []string{"writer@b.io"}},
		"a page of no project":       {fakeFollowers{}, []string{"maker@b.io", "stopped@b.io", "writer@b.io"}, []string{"stopped@b.io", "writer@b.io"}},
		"the followers are not read": {fakeFollowers{err: errors.New("boom")}, []string{"maker@b.io", "stopped@b.io", "writer@b.io"}, []string{"stopped@b.io", "writer@b.io"}},
	} {
		t.Run(name, func(t *testing.T) {
			n, queue := bridgeUnderTest(t, pageStores(c.followers, everybody), "")
			n.NotifyThreadMessage(context.Background(), threads.MessageNotice{Thread: pageThread, EventID: "e1", ActorEmail: "actor@b.io", Body: "Done"})
			assert.Equal(t, c.comment, recipientsOf(queue.snapshot(), notification.CategoryComment))
			assert.Subset(t, c.status, n.tookPart(context.Background(), pageThread))
			assert.Subset(t, n.tookPart(context.Background(), pageThread), c.status)
		})
	}
}

// A comment on an epic or a work item leads to its own page, where its
// discussion is, and one on any other page to the page in Knowledge (#3596).
func TestWhereACommentOnAPageLeads(t *testing.T) {
	for name, c := range map[string]struct {
		followers PageFollowers
		want      string
	}{
		"a work item":     {fakeFollowers{workAt: "/projects/prj_1/work/OPS-42"}, "/portal/projects/prj_1/work/OPS-42"},
		"any other page":  {fakeFollowers{}, "/portal/knowledge/pages/kp1"},
		"nobody can tell": {nil, "/portal/knowledge/pages/kp1"},
	} {
		t.Run(name, func(t *testing.T) {
			n, _ := bridgeUnderTest(t, pageStores(c.followers, fakeReach{}), "https://portal.example.com")
			got := n.resolveThreadTarget(context.Background(), pageThread)
			require.NotNil(t, got)
			assert.Equal(t, "https://portal.example.com"+c.want, got.link)
		})
	}
}

// A notice names a message's files and holds nothing of them (#3595).
func TestANoticeNamesTheFiles(t *testing.T) {
	assert.Equal(t, "Done", withFiles("Done", nil))
	assert.Equal(t, "Files: plan.pdf", withFiles("", []string{"plan.pdf"}))
	assert.Equal(t, "Done\n\nFiles: a b.pdf, 2, 3, 4, 5 and 1 more", withFiles("Done", []string{"a\n b.pdf", "2", "3", "4", "5", "6"}))
	long := withFiles("", []string{strings.Repeat("x", 5000)})
	assert.Less(t, len(long), 1000)
}

// The email about a comment does nothing with a script, an event handler or a
// script link in it, or in the name of a file, and loads no picture (#3596).
func TestTheEmailOfAHostileComment(t *testing.T) {
	n, queue := bridgeUnderTest(t, pageStores(fakeFollowers{people: []string{"writer@b.io"}, ofProject: true}, fakeReach{"writer@b.io": true}), "")
	const bad = `<script>alert(1)</script> <img src=x onerror="alert(1)"> [press](javascript:alert(1)) ![p](https://elsewhere.example.com/p.png)`
	n.NotifyThreadMessage(context.Background(), threads.MessageNotice{
		Thread: pageThread, EventID: "e1", ActorEmail: "actor@b.io", Body: bad,
		Files: []string{`<img src=x onerror=alert(2)>.pdf`, `[a](javascript:alert(2)).csv`},
	})
	require.Eventually(t, func() bool { return len(queue.snapshot()) == 1 }, 5*time.Second, 5*time.Millisecond)
	r, err := notifyrender.NewRenderer(notifyrender.Branding{Name: "Portal"})
	require.NoError(t, err)
	email, err := r.Render(queue.snapshot())
	require.NoError(t, err)
	html := strings.ToLower(email.HTML)
	assert.Contains(t, html, "press")
	assert.Contains(t, html, "files:")
	for _, never := range []string{"<script", "<img src=x", "href=\"javascript", "elsewhere.example.com/p.png\" alt", "src=\"https://elsewhere"} {
		assert.NotContains(t, html, never)
	}
	assert.NotRegexp(t, `<[^>]*\sonerror=`, html)
}

// reachWhenSent opens a page to the addresses in it, and could not say for the
// one whose error it holds.
type reachWhenSent map[string]error

func (r reachWhenSent) StillOpens(_ context.Context, email, _, _ string) (bool, error) {
	err, held := r[email]
	return held && err == nil, err
}

// What was said on a page is judged again when it is sent.
func TestStillOpens(t *testing.T) {
	down := errors.New("down")
	still := StillOpens(reachWhenSent{"in@b.io": nil, "unread@b.io": down})
	row := func(to, kind string, about *notification.About) notification.Notification {
		return notification.Notification{Recipient: to, Payload: notification.Payload{Kind: kind, About: about}}
	}
	page := &notification.About{Kind: aboutPage, ID: "kp1"}
	ctx := context.Background()
	says := func(want bool, by judge, n notification.Notification, why string) {
		t.Helper()
		got, err := by(ctx, n)
		require.NoError(t, err, why)
		assert.Equal(t, want, got, why)
	}
	says(true, still, row("in@b.io", notification.KindComment, page), "they open it")
	says(false, still, row("left@b.io", notification.KindComment, page), "they left")
	says(false, still, row("left@b.io", notification.KindMention, page), "they left")
	says(true, still, row("left@b.io", notification.KindComment, nil), "about nothing")
	says(true, still, row("left@b.io", notification.KindComment, &notification.About{Kind: "asset", ID: "a1"}), "about an asset")
	says(true, still, row("left@b.io", notification.KindScriptRun, page), "about a run")
	says(true, still, row("channel:ops", notification.KindComment, page), "to a channel")
	_, err := still(ctx, row("unread@b.io", notification.KindComment, page))
	require.ErrorIs(t, err, down, "neither yes nor no")

	var none *Handle
	none.TellOnly(still)
	h := &Handle{}
	says(true, h.MayTell, row("left@b.io", notification.KindComment, page), "everybody, until a rule is set")
	h.TellOnly(still)
	says(false, h.MayTell, row("left@b.io", notification.KindComment, page), "the rule")
	budgets := false
	h.TellOnly(func(_ context.Context, n notification.Notification) (bool, error) {
		return n.Payload.Kind != notification.KindBudget || budgets, nil
	})
	says(false, h.MayTell, row("left@b.io", notification.KindComment, page), "the first rule still holds")
	says(false, h.MayTell, row("left@b.io", notification.KindBudget, nil), "the second one")
	budgets = true
	says(true, h.MayTell, row("left@b.io", notification.KindBudget, nil), "both rules")
	_, err = h.MayTell(ctx, row("unread@b.io", notification.KindComment, page))
	require.ErrorIs(t, err, down, "one judge that could not judge")
}
