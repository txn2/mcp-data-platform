package notifydelivery

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// toldOfTopics is an audience: everybody a new topic is for, and everybody in it.
type toldOfTopics struct {
	opened, inIt []string
	err          error
}

func (f toldOfTopics) Told(_ context.Context, _ *threads.Thread, opened bool) ([]string, error) {
	if opened {
		return f.opened, f.err
	}
	return f.inIt, f.err
}

var topicThread = &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, TargetType: "project", ProjectID: "prj_1", Title: "Which slate", AuthorEmail: "starter@b.io"}

// A new topic is told to its audience, a reply to whoever is in it, each only
// while they open the project; nobody else is, the General list and its
// channels included (#3597).
func TestATopicIsToldToItsAudience(t *testing.T) {
	audience := toldOfTopics{opened: []string{"lead@b.io", "actor@b.io", "left@b.io"}, inIt: []string{"starter@b.io", "actor@b.io", "left@b.io"}}
	open := fakeReach{"lead@b.io": true, "starter@b.io": true, "actor@b.io": true, "named@b.io": true, "general@b.io": true}
	stores := PortalStores{
		Topics: audience, Reach: open, Participants: &fakeParticipants{people: []string{"general@b.io"}},
		General: fakeGeneral{people: []string{"general@b.io"}, channels: []string{"ops"}},
	}
	notice := func(opened bool) threads.MessageNotice {
		return threads.MessageNotice{Thread: topicThread, EventID: "e1", ActorEmail: "actor@b.io", Body: "The dark one", Opened: opened, Mentioned: []string{"named@b.io"}}
	}
	for name, c := range map[string]struct {
		opened bool
		want   []string
	}{"new": {true, []string{"lead@b.io"}}, "reply": {false, []string{"starter@b.io"}}} {
		t.Run(name, func(t *testing.T) {
			n, queue := bridgeUnderTest(t, stores, "https://p.example.com")
			n.NotifyThreadMessage(context.Background(), notice(c.opened))
			rows := queue.snapshot()
			assert.Equal(t, c.want, recipientsOf(rows, notification.CategoryComment))
			assert.Equal(t, []string{"named@b.io"}, recipientsOf(rows, notification.CategoryMention))
			require.Len(t, rows, 2)
			for _, row := range rows {
				p := row.Payload
				assert.Equal(t, "https://p.example.com/portal/projects/prj_1/discussions/th1", p.Link)
				assert.Equal(t, "Which slate", p.ItemTitle)
				assert.Equal(t, &notification.About{Kind: aboutProject, ID: "prj_1"}, p.About)
				assert.Equal(t, c.opened && p.Kind == notification.KindComment, p.Opened)
			}
		})
	}
	for name, broken := range map[string]func(*PortalStores){
		"an audience that is not read": func(s *PortalStores) { s.Topics = toldOfTopics{err: errors.New("boom")} },
		"no audience":                  func(s *PortalStores) { s.Topics = nil },
	} {
		s := stores
		broken(&s)
		n, queue := bridgeUnderTest(t, s, "https://p.example.com")
		n.NotifyThreadMessage(context.Background(), notice(true))
		assert.Empty(t, recipientsOf(queue.snapshot(), notification.CategoryComment), name)
	}
	s := stores
	s.Reach = nil
	n, queue := bridgeUnderTest(t, s, "https://p.example.com")
	n.NotifyThreadMessage(context.Background(), notice(true))
	assert.Empty(t, recipientsOf(queue.snapshot(), notification.CategoryComment), "nobody says who opens the project")
}

// What was said in a topic is judged again when it is sent.
func TestATopicsNoticeIsJudgedWhenItIsSent(t *testing.T) {
	still := StillOpens(reachWhenSent{"in@b.io": nil})
	about := &notification.About{Kind: aboutProject, ID: "prj_1"}
	for to, want := range map[string]bool{"in@b.io": true, "left@b.io": false} {
		for _, kind := range []string{notification.KindComment, notification.KindMention} {
			got, err := still(context.Background(), notification.Notification{Recipient: to, Payload: notification.Payload{Kind: kind, About: about}})
			require.NoError(t, err)
			assert.Equal(t, want, got, "%s %s", to, kind)
		}
	}
}
