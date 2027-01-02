//go:build integration

package chat

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Everyone is in General from the start. They delete what they wrote, and an
// administrator what anybody did.
func TestEveryoneIsInGeneral_RealDB(t *testing.T) {
	w := newWorld(t)
	for _, who := range []string{dana, sam, root} {
		all := w.all(who)
		at := all[0]
		assert.Equal(t, []any{GeneralID, KindGeneral, "General", 0, LevelMe, true, who == root}, []any{at.ID, at.Kind, at.Name, at.Unread, at.Level, at.Can.Write, at.Can.Moderate}, who)
	}
	one, err := w.svc.One(t.Context(), w.caller(w.as(sam)), GeneralID)
	require.NoError(t, err)
	assert.Equal(t, 4, one.PeopleCount, "and nobody from outside")
	about, err := w.svc.About(t.Context(), w.caller(w.as(sam)), GeneralID)
	require.NoError(t, err)
	assert.Len(t, about.People, 4)

	first := w.say(sam, GeneralID, "Hello from @kim(example.com) and @guest(example.org)")
	w.say(dana, GeneralID, "Hi Sam")
	assert.Equal(t, []string{GeneralID, "p1"}, ids(w.all(kim)))
	assert.Equal(t, []any{2, true}, []any{w.all(kim)[0].Unread, w.all(kim)[0].Named})
	require.Len(t, w.notices(kim), 1)
	assert.Equal(t, "General", w.notices(kim)[0].Payload.ItemTitle)
	assert.Empty(t, w.notices(dana), "only who is named is told")

	assert.Error(t, w.svc.Delete(t.Context(), w.caller(w.as(dana)), GeneralID, first.ID), "a Lead of a project leads nothing here")
	require.NoError(t, w.svc.Delete(t.Context(), w.caller(w.as(root)), GeneralID, first.ID))
	hits, _, err := w.svc.Search(t.Context(), w.caller(w.as(kim)), "hi sam", "")
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, KindGeneral, hits[0].Chat.Kind)
}

// Somebody whose account is new is not told that they missed what came before it.
func TestSomebodyNewMissedNothing_RealDB(t *testing.T) {
	w := newWorld(t)
	w.say(dana, GeneralID, "before")
	w.run(`UPDATE chat_messages SET created_at = NOW() - INTERVAL '1 day'`)
	w.run(`INSERT INTO users (email, first_name) VALUES ('new@example.com', 'Nora')`)
	c := w.caller(w.as("new@example.com"))
	n, err := w.svc.Unread(t.Context(), c)
	require.NoError(t, err)
	assert.Zero(t, n.Messages)
	assert.Equal(t, int64(1), w.all("new@example.com")[0].ReadSeq)
	assert.Len(t, w.page("new@example.com", GeneralID, Place{}).Messages, 1, "they can read it")
	w.say(dana, GeneralID, "after")
	n, err = w.svc.Unread(t.Context(), c)
	require.NoError(t, err)
	assert.Equal(t, Unread{Messages: 1, Chats: 1}, n)
	require.NoError(t, w.svc.Read(t.Context(), c, GeneralID, 2))
	assert.Zero(t, w.all("new@example.com")[0].Unread)
}

// A channel says what its project is in, and nothing of a project its reader does not
// open.
func TestAChannelSaysWhatItIsIn_RealDB(t *testing.T) {
	w := newWorld(t)
	w.run(`INSERT INTO projects (id, name, created_by, work_key, parent_id) VALUES ('p3', 'Checkout', 'x', 'CHK', 'p1'), ('p4', 'Cards', 'x', 'CRD', 'p3')`)
	w.team("p3", dana, kim, sam)
	w.team("p4", dana, sam)
	refs := func(who string) map[string]ProjectRef {
		out := map[string]ProjectRef{}
		for _, c := range w.list(who) {
			ref := *c.Project
			assert.WithinDuration(t, time.Now(), *ref.Created, time.Minute)
			ref.Created = nil
			out[c.ID] = ref
		}
		return out
	}
	danas := refs(dana)
	assert.Equal(t, []string{"p4", "p3", "p1"}, ids(w.list(dana)), "where nobody wrote, by name")
	assert.Equal(t, ProjectRef{ID: "p4", Name: "Cards", Key: "CRD", Parent: "p3", In: []string{"Website", "Checkout"}}, danas["p4"])
	sams := refs(sam)
	assert.Equal(t, ProjectRef{ID: "p3", Name: "Checkout", Key: "CHK"}, sams["p3"])
	assert.Equal(t, ProjectRef{ID: "p4", Name: "Cards", Key: "CRD", Parent: "p3", In: []string{"Checkout"}}, sams["p4"])
}

// Who wrote to somebody is told until they read it: between people, by their name, and
// under what they wrote. Nobody else's talk is, and nothing of what was said.
func TestWhoWroteToYou_RealDB(t *testing.T) {
	w := newWorld(t)
	c := w.caller(w.as(kim))
	wrote := func() map[string]Sender {
		t.Helper()
		got, err := w.svc.Senders(t.Context(), c)
		require.NoError(t, err)
		assert.False(t, got.More)
		out := map[string]Sender{}
		for _, s := range got.Senders {
			assert.False(t, s.At.IsZero())
			out[s.Chat+" "+s.From.Name] = s
		}
		return out
	}
	assert.Empty(t, wrote())
	direct := w.start(sam, kim)
	w.say(sam, direct, "one")
	w.say(sam, direct, "two")
	w.say(dana, "p1", "for everybody")
	mine := w.say(kim, GeneralID, "who has the keys?")
	w.send(w.as(root), GeneralID, Draft{Text: "I do", ReplyTo: mine.ID})
	w.say(dana, GeneralID, "nothing for Kim")
	w.say(dana, "p1", "@kim(example.com) look")
	got := wrote()
	require.Len(t, got, 3)
	assert.Equal(t, []any{2, KindDirect, "Sam"}, []any{got[direct+" Sam"].Messages, got[direct+" Sam"].Kind, got[direct+" Sam"].Name})
	assert.Equal(t, []any{1, KindGeneral, "General"}, []any{got["general Root"].Messages, got["general Root"].Kind, got["general Root"].Name})
	assert.Equal(t, []any{1, KindProject, "Website"}, []any{got["p1 Dana"].Messages, got["p1 Dana"].Kind, got["p1 Dana"].Name})
	assert.Len(t, wrote(), 3, "told again until it is read")

	w.run(`INSERT INTO users (email, first_name) VALUES ('new@example.com', 'Nora')`)
	w.say("new@example.com", GeneralID, "@kim(example.com) hello")
	assert.Equal(t, 1, wrote()["general Nora"].Messages, "somebody whose account is newer than the list of people that is kept")

	require.NoError(t, w.svc.Read(t.Context(), c, direct, 2))
	require.NoError(t, w.svc.SetLevel(t.Context(), c, GeneralID, LevelNone))
	w.team("p1", dana)
	c = w.caller(w.as(kim))
	assert.Empty(t, wrote(), "read, silenced, and no longer on the team")
	_, err := w.svc.One(t.Context(), c, "p1")
	assert.Equal(t, http.StatusNotFound, statusOf(t, err))
}
