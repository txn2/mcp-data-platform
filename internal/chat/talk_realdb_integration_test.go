//go:build integration

package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/chat/asker"
	"github.com/txn2/mcp-data-platform/internal/chat/chatfile"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// A message that is sent twice under one key is there once, whoever is first, and
// messages sent at the same moment each have their place.
func TestAMessageIsThereOnce_RealDB(t *testing.T) {
	w := newWorld(t)
	c, r := w.caller(w.as(dana)), w.as(dana)
	var wg sync.WaitGroup
	ids := make([]string, 12)
	for i := range ids {
		wg.Go(func() {
			m, _, err := w.svc.Send(r, c, "p1", Draft{Text: "same", Key: fmt.Sprint("key", i%3)})
			if assert.NoError(t, err) {
				ids[i] = m.ID
			}
		})
	}
	wg.Wait()
	for i := range ids {
		assert.Equal(t, ids[i%3], ids[i])
	}
	page := w.page(kim, "p1", Place{})
	require.Len(t, page.Messages, 3)
	for i, m := range page.Messages {
		assert.Equal(t, int64(i+1), m.Seq)
		assert.Empty(t, m.Key, "the key is its sender's")
	}
	m, created, err := w.svc.Send(r, c, "p1", Draft{Text: "another text", Key: "key1"})
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, []any{"same", "key1"}, []any{m.Text, m.Key})

	for name, d := range map[string]Draft{
		"nothing": {Key: "a", Text: " \n"}, "no key": {Text: "x"}, "too long": {Key: "a", Text: strings.Repeat("é", MaxText+1)},
		"many files": {Key: "a", Files: make([]string, MaxFiles+1)}, "a file twice": {Key: "a", Files: []string{"f", "f"}}, "a file they cannot open": {Key: "a", Files: []string{"no"}},
	} {
		_, _, err := w.svc.Send(r, c, "p1", d)
		assert.Equal(t, http.StatusBadRequest, statusOf(t, err), name)
	}
}

func TestPagesAndThreads_RealDB(t *testing.T) {
	w := newWorld(t)
	var tops []*Message
	for i := range 7 {
		tops = append(tops, w.say(dana, "p1", fmt.Sprint("m", i)))
	}
	reply := w.send(w.as(kim), "p1", Draft{Text: "first answer", ReplyTo: tops[2].ID})
	second := w.send(w.as(dana), "p1", Draft{Text: "second answer", ReplyTo: reply.ID})
	assert.Equal(t, tops[2].ID, second.ReplyTo, "an answer to an answer is in the same thread")

	p := w.page(kim, "p1", Place{Limit: 3})
	assert.Equal(t, []any{[]string{"m4", "m5", "m6"}, true, false, int64(9)}, []any{texts(p.Messages), p.Earlier, p.Later, p.Change})
	p = w.page(kim, "p1", Place{Limit: 3, Before: p.Messages[0].Seq})
	assert.Equal(t, []any{[]string{"m1", "m2", "m3"}, true, true}, []any{texts(p.Messages), p.Earlier, p.Later})
	th := p.Messages[1].Thread
	require.NotNil(t, th)
	assert.Equal(t, []any{2, int64(9), 2}, []any{th.Count, th.LastSeq, len(th.People)})
	p = w.page(kim, "p1", Place{Limit: 3, After: tops[4].Seq})
	assert.Equal(t, []any{[]string{"m5", "m6"}, false}, []any{texts(p.Messages), p.Later})
	p = w.page(kim, "p1", Place{Limit: 2, Around: second.ID})
	assert.Equal(t, []any{[]string{"m1", "m2", "m3", "m4"}, true, true}, []any{texts(p.Messages), p.Earlier, p.Later})

	c := w.caller(w.as(kim))
	talk, err := w.svc.Thread(t.Context(), c, "p1", tops[2].ID)
	require.NoError(t, err)
	assert.Equal(t, []any{"m2", []string{"first answer", "second answer"}}, []any{talk.Message.Text, texts(talk.Replies)})
	for _, id := range []string{reply.ID, "nothing"} {
		_, err = w.svc.Thread(t.Context(), c, "p1", id)
		assert.Equal(t, http.StatusNotFound, statusOf(t, err))
	}
	_, err = w.svc.Messages(t.Context(), c, "p1", Place{Around: "nothing"})
	assert.Equal(t, http.StatusNotFound, statusOf(t, err))
	_, _, err = w.svc.Send(w.as(kim), c, "p1", Draft{Text: "x", Key: "q", ReplyTo: "nothing"})
	assert.Equal(t, http.StatusNotFound, statusOf(t, err))

	// What changed since the seventh: both answers, and the message they are of.
	ch, err := w.svc.Since(t.Context(), c, "p1", 7)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"m2", "first answer", "second answer"}, texts(ch.Messages))
	assert.Equal(t, int64(9), ch.Change)
	w.run(`INSERT INTO chat_messages (id, chat_id, seq, change, author, body, client_key)
		SELECT 'x'||n, 'p1', 100+n, 100+n, $1, 'x', 'x'||n FROM generate_series(1, $2) n`, dana, maxChanges+1)
	ch, err = w.svc.Since(t.Context(), c, "p1", 9)
	require.NoError(t, err)
	assert.True(t, ch.Again)
}

func TestWhatIsNewAndHowItIsRead_RealDB(t *testing.T) {
	w := newWorld(t)
	c := w.caller(w.as(kim))
	unread := func() int {
		n, err := w.svc.Unread(t.Context(), c)
		require.NoError(t, err)
		assert.Equal(t, n.Messages > 0, n.Chats == 1)
		return n.Messages
	}
	top := w.say(dana, "p1", "one")
	w.say(dana, "p1", "two for @kim(example.com) and @sam(example.com)")
	w.send(w.as(dana), "p1", Draft{Text: "an aside", ReplyTo: top.ID})
	l := w.list(kim)[0]
	assert.Equal(t, []any{2, true, 2}, []any{l.Unread, l.Named, unread()}, "an answer in a thread of others is not new")
	require.NoError(t, w.svc.Read(t.Context(), c, "p1", 999))
	l = w.list(kim)[0]
	assert.Equal(t, []any{0, false, int64(3)}, []any{l.Unread, l.Named, l.ReadSeq})
	w.send(w.as(kim), "p1", Draft{Text: "me too", ReplyTo: top.ID})
	w.send(w.as(dana), "p1", Draft{Text: "good", ReplyTo: top.ID})
	assert.Equal(t, 1, unread(), "in a thread they wrote in it is")
	require.NoError(t, w.svc.Read(t.Context(), c, "p1", 1))
	assert.Equal(t, 3, unread(), "marked as new from there, with what others wrote in a thread that is now theirs too")
	require.NoError(t, w.svc.SetLevel(t.Context(), c, "p1", LevelNone))
	assert.Equal(t, []any{0, LevelNone}, []any{unread(), w.list(kim)[0].Level})
	assert.Equal(t, http.StatusBadRequest, statusOf(t, w.svc.SetLevel(t.Context(), c, "p1", "loud")))
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM chat_mentions`), "whoever cannot open the chat is not named")
}

func TestAMessageIsChangedAndDeleted_RealDB(t *testing.T) {
	w := newWorld(t)
	ctx, kims, danas := t.Context(), w.caller(w.as(kim)), w.caller(w.as(dana))
	m := w.say(kim, "p1", "helo")
	_, err := w.svc.Edit(ctx, danas, "p1", m.ID, "mine now")
	assert.Equal(t, http.StatusForbidden, statusOf(t, err))
	got, err := w.svc.Edit(ctx, kims, "p1", m.ID, " hello @dana(example.com) ")
	require.NoError(t, err)
	assert.Equal(t, "hello @dana(example.com)", got.Text)
	assert.NotNil(t, got.EditedAt)
	assert.Greater(t, got.Change, m.Change)
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chat_messages WHERE body = 'helo'`), "the text it had is not kept")
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM notifications WHERE recipient = $1`, dana), "who a change names is told")
	for name, text := range map[string]string{"nothing": " ", "too much": strings.Repeat("a", MaxText+1)} {
		_, err = w.svc.Edit(ctx, kims, "p1", m.ID, text)
		assert.Equal(t, http.StatusBadRequest, statusOf(t, err), name)
	}
	r, err := w.svc.React(ctx, danas, "p1", m.ID, Give{"heart", true})
	require.NoError(t, err)
	assert.Equal(t, []Reaction{{Reaction: "heart", By: []string{dana}}}, r)
	before := w.page(kim, "p1", Place{}).Change
	_, err = w.svc.React(ctx, danas, "p1", m.ID, Give{"heart", true})
	require.NoError(t, err)
	assert.Equal(t, before, w.page(kim, "p1", Place{}).Change, "given twice changes nothing")
	r, err = w.svc.React(ctx, danas, "p1", m.ID, Give{"heart", false})
	require.NoError(t, err)
	assert.Empty(t, r)
	_, err = w.svc.React(ctx, danas, "p1", m.ID, Give{"rocket", true})
	assert.Equal(t, http.StatusBadRequest, statusOf(t, err))

	other := w.say(dana, "p1", "of dana")
	assert.Equal(t, http.StatusForbidden, statusOf(t, w.svc.Delete(ctx, kims, "p1", other.ID)))
	answer := w.send(w.as(kim), "p1", Draft{Text: "a reply", ReplyTo: other.ID, Files: []string{"res1"}})
	require.NoError(t, w.svc.Delete(ctx, danas, "p1", answer.ID), "a Lead deletes what others wrote")
	require.NoError(t, w.svc.Delete(ctx, danas, "p1", answer.ID), "twice is once")
	require.NoError(t, w.svc.Delete(ctx, kims, "p1", m.ID))
	page := w.page(dana, "p1", Place{})
	require.Len(t, page.Messages, 2)
	assert.Equal(t, []any{"", kim, 0}, []any{page.Messages[0].Text, page.Messages[0].Deleted.By.Email, len(page.Messages[0].Files)})
	assert.Nil(t, page.Messages[1].Thread, "a thread of deleted answers is none")
	for name, err := range map[string]error{
		"edit":  func() error { _, err := w.svc.Edit(ctx, kims, "p1", m.ID, "x"); return err }(),
		"react": func() error { _, err := w.svc.React(ctx, kims, "p1", m.ID, Give{"heart", true}); return err }(),
		"reply": func() error {
			_, _, err := w.svc.Send(w.as(kim), kims, "p1", Draft{Text: "x", Key: "z", ReplyTo: m.ID})
			return err
		}(),
	} {
		assert.Equal(t, http.StatusConflict, statusOf(t, err), name)
	}
	assert.Equal(t, http.StatusNotFound, statusOf(t, w.svc.Delete(ctx, kims, "p1", "nothing")))

	direct := w.start(dana, kim)
	theirs := w.say(kim, direct, "x")
	assert.Equal(t, http.StatusForbidden, statusOf(t, w.svc.Delete(ctx, danas, direct, theirs.ID)), "between people each deletes their own")

	n, err := w.sweep(time.Now().Add(-time.Hour), time.Time{})
	require.NoError(t, err)
	assert.Zero(t, n, "kept for as long as Trash keeps things")
	n, err = w.sweep(time.Now().Add(time.Hour), time.Time{})
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)
	assert.Equal(t, []string{"res1"}, w.library.erased)
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chat_messages WHERE deleted_at IS NOT NULL AND (body <> '' OR client_key <> id)`))
	assert.Len(t, w.page(dana, "p1", Place{}).Messages, 2, "that there was a message stays")
}

// What is written and sent between people is in no table and no object.
func TestAChatBetweenPeopleIsEncrypted_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(dana, kim)
	c, secret := w.caller(w.as(dana)), "planted-7f3a"
	big := bytes.Repeat([]byte(secret+"\n"), 200_000) // three pieces
	f, err := w.svc.Upload(upload(w.as(dana), secret+".txt", big), c, id)
	require.NoError(t, err)
	assert.Equal(t, []any{secret + ".txt", "text/plain", int64(len(big)), false}, []any{f.Name, f.Type, f.Size, f.Picture})
	m := w.send(w.as(dana), id, Draft{Text: secret + " @kim(example.com)", Files: []string{f.ID, "mcp:resource:r1"}})
	require.Len(t, m.Files, 2)
	assert.Equal(t, "plan.txt", m.Files[1].Name, "a file of Resources is copied")

	for _, table := range []string{"chats", "chat_people", "chat_messages", "chat_files", "chat_mentions", "notifications", "chat_reads"} {
		assert.Zero(t, w.count(`SELECT COUNT(*) FROM `+table+` t WHERE to_jsonb(t)::TEXT LIKE '%'||$1||'%'`, secret), table)
	}
	require.Len(t, w.objects.held, 2)
	for key, body := range w.objects.held {
		assert.NotContains(t, key+string(body), secret)
		assert.NotContains(t, string(body), "the plan")
	}
	var read bytes.Buffer
	get := func(who, file string) error {
		read.Reset()
		return w.svc.Content(t.Context(), w.caller(w.as(who)), id, file, func(*File) io.Writer { return &read })
	}
	require.NoError(t, get(kim, f.ID))
	assert.True(t, bytes.Equal(big, read.Bytes()))

	// A value that is moved does not open.
	other := w.start(dana, sam)
	moved := w.say(dana, other, "x")
	w.run(`UPDATE chat_messages SET body = (SELECT body FROM chat_messages WHERE id = $1) WHERE id = $2`, m.ID, moved.ID)
	assert.Equal(t, unreadable, w.page(sam, other, Place{}).Messages[0].Text)
	for key, body := range w.objects.held {
		if strings.HasSuffix(key, f.ID) {
			lines := bytes.SplitAfter(body, []byte("\n"))
			w.objects.held[key] = bytes.Join([][]byte{lines[1], lines[0], lines[2]}, nil)
		}
	}
	require.Error(t, get(kim, f.ID))
	assert.Zero(t, read.Len(), "nothing is sent of a file that is not as it was stored")
	w.objects.fail = errors.New("away")
	require.Error(t, get(kim, f.ID))
}

func TestFilesBetweenPeople_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(dana, kim)
	c := w.caller(w.as(dana))
	up := func(name string, content []byte) (*File, error) {
		return w.svc.Upload(upload(w.as(dana), name, content), c, id)
	}
	png := []byte("\x89PNG\r\n\x1a\nrest")
	for name, want := range map[string][]any{
		"a.png": {"a.png", "image/png", true}, `C:\x\..\b.html`: {"b.html", "image/png", true},
		"": {"file", "image/png", true}, "con:?.txt": {"con--.txt", "image/png", true},
		strings.Repeat("n", 300) + ".txt": {strings.Repeat("n", 196) + ".txt", "image/png", true},
	} {
		f, err := up(name, png)
		require.NoError(t, err)
		assert.Equal(t, want, []any{f.Name, f.Type, f.Picture}, name)
	}
	f, err := up("evil.png", []byte("<script>alert(1)</script>"))
	require.NoError(t, err)
	assert.Equal(t, []any{chatfile.OctetStream, false}, []any{f.Type, f.Picture}, "what is no picture is not shown as one")
	_, err = up("empty", nil)
	assert.Equal(t, http.StatusBadRequest, statusOf(t, err))
	_, err = up("large", make([]byte, MaxFileBytes+1))
	assert.Equal(t, http.StatusRequestEntityTooLarge, statusOf(t, err))
	_, err = w.svc.Upload(w.as(dana), c, id)
	assert.Equal(t, http.StatusBadRequest, statusOf(t, err))

	kims := w.caller(w.as(kim))
	none := func(*File) io.Writer { return io.Discard }
	assert.Equal(t, http.StatusNotFound, statusOf(t, w.svc.Content(t.Context(), kims, id, f.ID, none)), "what is not sent is its sender's")
	_, _, err = w.svc.Send(w.as(kim), kims, id, Draft{Key: "k", Files: []string{f.ID}})
	assert.Equal(t, http.StatusBadRequest, statusOf(t, err), "and nobody else sends it")
	assert.Equal(t, http.StatusNotFound, statusOf(t, w.svc.Discard(w.as(kim), kims, id, f.ID)))
	m := w.send(w.as(dana), id, Draft{Files: []string{f.ID}})
	require.NoError(t, w.svc.Content(t.Context(), kims, id, f.ID, none))
	assert.Equal(t, http.StatusNotFound, statusOf(t, w.svc.Discard(w.as(dana), c, id, f.ID)), "what was sent is deleted with its message")
	_, _, err = w.svc.Send(w.as(dana), c, id, Draft{Key: "again", Files: []string{f.ID}})
	assert.Equal(t, http.StatusBadRequest, statusOf(t, err))
	assert.Equal(t, 1, w.list(kim)[0].Last.Files)

	w.svc.cfg.Store.Scan = func(context.Context, string, []byte) error {
		return refused(http.StatusUnprocessableEntity, "the file is infected")
	}
	_, err = up("virus", []byte("x"))
	assert.Equal(t, http.StatusUnprocessableEntity, statusOf(t, err))

	gone, err := w.svc.Upload(upload(w.as(kim), "x", []byte("x")), kims, "p1")
	require.NoError(t, err)
	assert.Equal(t, "res_up", gone.ID, "a project's files are its library's")

	require.NoError(t, w.svc.Delete(t.Context(), c, id, m.ID))
	assert.Equal(t, http.StatusNotFound, statusOf(t, w.svc.Content(t.Context(), kims, id, f.ID, none)))
	w.run(`UPDATE chat_files SET created_at = NOW() - INTERVAL '25 hours' WHERE message_id IS NULL`)
	require.Len(t, w.objects.held, 6)
	w.objects.fail = errors.New("away")
	_, err = w.sweep(time.Now().Add(time.Hour), time.Time{})
	require.Error(t, err)
	w.objects.fail = nil
	_, err = w.sweep(time.Time{}, time.Time{})
	require.NoError(t, err)
	assert.Empty(t, w.objects.held, "what was not sent and what was deleted is taken from the store, also after a failure")
}

// A deployment that keeps messages for some days removes what is older, with all of
// it, whatever was deleted or read. More than one pass takes goes in one sweep.
func TestOldMessagesAreRemoved_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(dana, kim)
	c := w.caller(w.as(dana))
	f, err := w.svc.Upload(upload(w.as(dana), "plan.txt", []byte("the plan")), c, id)
	require.NoError(t, err)
	old := w.send(w.as(dana), id, Draft{Text: "old, @kim(example.com)", Files: []string{f.ID}})
	alone := w.say(kim, id, "old and alone")
	answered := w.say(kim, id, "old, and answered since")
	before := w.send(w.as(dana), id, Draft{Text: "an old answer", ReplyTo: answered.ID})
	since := w.send(w.as(dana), id, Draft{Text: "a new answer", ReplyTo: answered.ID})
	fresh := w.say(kim, id, "new")
	w.run(`UPDATE chat_messages SET created_at = NOW() - INTERVAL '100 days' WHERE id = ANY($1)`, pq.Array([]string{old.ID, alone.ID, answered.ID, before.ID}))
	w.run(`INSERT INTO chat_messages (id, chat_id, seq, change, author, body, client_key, created_at)
		SELECT 'many' || n, $1, 100 + n, 100 + n, $2, '', 'many' || n, NOW() - INTERVAL '100 days' FROM generate_series(1, 2500) n`, id, dana)

	w.run(`UPDATE notifications SET created_at = NOW() - INTERVAL '100 days'`)
	notices := func() int { return w.count(`SELECT COUNT(*) FROM notifications`) }
	told := notices()
	require.Positive(t, told)

	_, err = w.sweep(time.Now().Add(-time.Hour), time.Time{})
	require.NoError(t, err)
	assert.Equal(t, 2506, w.count(`SELECT COUNT(*) FROM chat_messages`), "without the setting everything stays")
	_, err = w.sweep(time.Time{}, time.Now().Add(-90*24*time.Hour))
	require.NoError(t, err)

	got := w.page(kim, id, Place{}).Messages
	require.Len(t, got, 2)
	assert.Equal(t, []string{answered.ID, fresh.ID}, []string{got[0].ID, got[1].ID})
	assert.NotNil(t, got[0].Deleted, "the start of a thread that goes on")
	assert.Equal(t, 1, got[0].Thread.Count)
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM chat_messages WHERE id = $1`, since.ID))
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chat_messages WHERE deleted_at IS NOT NULL AND body <> ''`))
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM chat_files`)+w.count(`SELECT COUNT(*) FROM chat_mentions`))
	assert.Empty(t, w.objects.held)
	assert.Equal(t, told, notices(), "each is about a message that is there")

	w.run(`UPDATE chat_messages SET created_at = NOW() - INTERVAL '100 days'`)
	_, err = w.sweep(time.Time{}, time.Now().Add(-90*24*time.Hour))
	require.NoError(t, err)
	assert.Empty(t, w.page(kim, id, Place{}).Messages)
	require.Equal(t, []string{"p1", id}, ids(w.list(kim)), "the chat itself stays")
	assert.Zero(t, notices(), "a notice goes with what it is about")

	about, err := w.svc.About(t.Context(), c, id)
	require.NoError(t, err)
	assert.Zero(t, about.KeptDays)
	w.svc.cfg.KeptDays = 90
	about, err = w.svc.About(t.Context(), c, id)
	require.NoError(t, err)
	assert.Equal(t, 90, about.KeptDays)
}

// A key that was changed without keeping the old one takes what was encrypted with it,
// and nothing else: the other chats and what is written from then on are there.
func TestWhatDoesNotDecryptKeepsNobodyFromTheRest_RealDB(t *testing.T) {
	w := newWorld(t)
	w.team("p1", dana, kim)
	id := w.start(dana, kim)
	c := w.caller(w.as(dana))
	f, err := w.svc.Upload(upload(w.as(dana), "plan.txt", []byte("the plan")), c, id)
	require.NoError(t, err)
	w.send(w.as(dana), id, Draft{Text: "WEB-1 with the old key", Files: []string{f.ID}})
	w.say(kim, "p1", "in the project")
	key, err := fieldcrypt.NewFieldEncryptor(bytes.Repeat([]byte("n"), 32))
	require.NoError(t, err)
	w.svc.cfg.Seal = fieldcrypt.NewRestFieldEncryptor(key)

	listed := w.list(dana)
	require.Len(t, listed, 2)
	m := w.page(dana, id, Place{}).Messages[0]
	assert.Equal(t, unreadable, m.Text)
	require.Len(t, m.Files, 1)
	assert.Equal(t, []string{unreadable, ""}, []string{m.Files[0].Name, m.Files[0].Href})
	assert.Equal(t, http.StatusNotFound, statusOf(t, w.svc.Content(t.Context(), c, id, f.ID, nil)))
	w.say(kim, id, "with the new key")
	found, _, err := w.svc.Search(t.Context(), c, "key", "")
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "with the new key", found[0].Message.Text)
	_, err = w.svc.About(t.Context(), c, id)
	require.NoError(t, err)
}

// What a person is told of counts what is there to read: a deleted message leaves it,
// and somebody who is named later is told although they had read the message.
func TestWhatIsToldFollowsTheChat_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(dana, kim)
	danas, kims := w.caller(w.as(dana)), w.caller(w.as(kim))
	told := func() []any {
		one, err := w.svc.One(t.Context(), kims, id)
		require.NoError(t, err)
		all := w.notices(kim)
		last := all[len(all)-1]
		return []any{last.Payload.Chat.Messages, last.Digest, last.Status, int(one.Told)}
	}
	first, second, third := w.say(dana, id, "one"), w.say(dana, id, "two"), w.say(dana, id, "three")
	assert.Equal(t, []any{3, false, "pending", 3}, told())
	require.NoError(t, w.svc.Delete(t.Context(), danas, id, third.ID))
	assert.Equal(t, []any{2, false, "pending", 3}, told())
	require.NoError(t, w.svc.Delete(t.Context(), danas, id, first.ID))
	require.NoError(t, w.svc.Delete(t.Context(), danas, id, second.ID))
	assert.Equal(t, []any{1, true, "inbox", 0}, told(), "nobody is emailed of messages that are gone")

	older, seen := w.say(dana, id, "four"), w.say(dana, id, "five")
	require.NoError(t, w.svc.Read(t.Context(), kims, id, seen.Seq))
	assert.Equal(t, 0, told()[3])
	_, err := w.svc.Edit(t.Context(), danas, id, seen.ID, "five, @kim(example.com)")
	require.NoError(t, err)
	assert.Equal(t, []any{1, false, "pending", int(seen.Seq)}, told())
	require.NoError(t, w.svc.Delete(t.Context(), danas, id, older.ID))
	assert.Equal(t, int(seen.Seq), told()[3], "what was read before is not what it counts")
	require.NoError(t, w.svc.Read(t.Context(), kims, id, seen.Seq))
	assert.Equal(t, 0, told()[3])
}

// The replies for a person: in a thread they wrote in, naming them, and all of them
// where they hear of every message. They are what the number of new messages counts.
func TestRepliesForAPerson_RealDB(t *testing.T) {
	w := newWorld(t)
	w.team("p1", dana, kim, sam)
	kims := w.caller(w.as(kim))
	own, others := w.say(kim, "p1", "mine"), w.say(dana, "p1", "not mine")
	require.NoError(t, w.svc.Read(t.Context(), kims, "p1", others.Seq))
	reply := func(who, text, to string) *Message { return w.send(w.as(who), "p1", Draft{Text: text, ReplyTo: to}) }
	answer, named := reply(dana, "to kim", own.ID), reply(sam, "@kim(example.com)", others.ID)
	aside := reply(sam, "to dana", others.ID)
	reply(kim, "I said", own.ID)
	gone := reply(dana, "gone", own.ID)
	require.NoError(t, w.svc.Delete(t.Context(), w.caller(w.as(dana)), "p1", gone.ID))

	got := func(after int64) []string {
		found, err := w.svc.Replies(t.Context(), kims, "p1", after)
		require.NoError(t, err)
		out := []string{}
		for _, r := range found {
			out = append(out, r.Thread+" "+r.Message)
		}
		one, err := w.svc.One(t.Context(), kims, "p1")
		require.NoError(t, err)
		if after == others.Seq {
			assert.Equal(t, len(out), one.Unread)
		}
		return out
	}
	assert.Equal(t, []string{others.ID + " " + named.ID, own.ID + " " + answer.ID}, got(others.Seq))
	assert.Equal(t, []string{others.ID + " " + named.ID}, got(answer.Seq))
	require.NoError(t, w.svc.SetLevel(t.Context(), kims, "p1", LevelAll))
	assert.Equal(t, others.ID+" "+aside.ID, got(others.Seq)[0])
	_, err := w.svc.Replies(t.Context(), kims, "p2", 0)
	assert.Equal(t, http.StatusNotFound, statusOf(t, err))
}

func (w *world) notices(who string) []notification.Notification {
	w.t.Helper()
	rows, err := w.db.QueryContext(w.t.Context(), `SELECT payload->>'event_id', payload#>>'{chat,named}' = 'true', (payload#>>'{chat,messages}')::INT, status,
		EXTRACT(EPOCH FROM scheduled_for - created_at)::INT, read_at IS NOT NULL, payload->>'item_title' FROM notifications WHERE recipient = $1 ORDER BY id`, who)
	require.NoError(w.t, err)
	var out []notification.Notification
	require.NoError(w.t, each(rows, func() error {
		n := notification.Notification{Payload: notification.Payload{Chat: &notification.ChatNews{}}}
		var named *bool
		var read bool
		err := rows.Scan(&n.Payload.EventID, &named, &n.Payload.Chat.Messages, &n.Status, &n.Attempts, &read, &n.Payload.ItemTitle)
		n.Payload.Chat.Named, n.Digest = named != nil && *named, read
		out = append(out, n)
		return err
	}))
	return out
}

// Who is told: in a project those named, and between people everybody, once for all
// that is not read, by email after a quarter of an hour.
func TestWhoIsTold_RealDB(t *testing.T) {
	w := newWorld(t)
	for range 20 {
		w.say(dana, "p1", "chatter")
	}
	assert.Empty(t, w.notices(kim), "a project's chat is quiet")
	w.say(dana, "p1", "@kim(example.com) look")
	got := w.notices(kim)
	require.Len(t, got, 1)
	assert.Equal(t, []any{true, 1, "pending", 900, "Website"}, []any{got[0].Payload.Chat.Named, got[0].Payload.Chat.Messages, got[0].Status, got[0].Attempts, got[0].Payload.ItemTitle})
	require.NoError(t, w.svc.Read(t.Context(), w.caller(w.as(kim)), "p1", 21))
	got = w.notices(kim)
	assert.Equal(t, []any{true, "inbox"}, []any{got[0].Digest, got[0].Status}, "what was read is not emailed")

	kims := w.caller(w.as(kim))
	require.NoError(t, w.svc.SetLevel(t.Context(), kims, "p1", LevelAll))
	w.say(dana, "p1", "more")
	assert.Len(t, w.notices(kim), 2)
	w.team("p1", dana)
	w.say(dana, "p1", "without kim")
	got = w.notices(kim)
	assert.Equal(t, 1, got[1].Payload.Chat.Messages, "who left the project is not told")

	id := w.start(dana, kim, sam)
	w.say(dana, id, "hello")
	named := w.say(dana, id, "@sam(example.com)?")
	w.say(dana, id, "sam?")
	got = w.notices(sam)
	require.Len(t, got, 1)
	assert.Equal(t, []any{named.ID, true, 3, ""}, []any{got[0].Payload.EventID, got[0].Payload.Chat.Named, got[0].Payload.Chat.Messages, got[0].Payload.ItemTitle})
	assert.Empty(t, w.notices(dana), "nobody is told of their own")
	require.NoError(t, w.svc.Read(t.Context(), w.caller(w.as(sam)), id, 2))
	assert.False(t, w.notices(sam)[0].Digest, "one of them is not read")
	sams := w.caller(w.as(sam))
	require.NoError(t, w.svc.Read(t.Context(), sams, id, 3))
	require.NoError(t, w.svc.SetLevel(t.Context(), sams, id, LevelMe))
	w.say(dana, id, "quiet")
	assert.Len(t, w.notices(sam), 1)
	gone := w.say(dana, id, "@sam(example.com) never mind")
	assert.Len(t, w.notices(sam), 2)
	require.NoError(t, w.svc.Delete(t.Context(), w.caller(w.as(dana)), id, gone.ID))
	assert.Equal(t, []any{true, "inbox"}, []any{w.notices(sam)[1].Digest, w.notices(sam)[1].Status}, "nobody is told of what was deleted")

	note := func(to, chat, title string) notification.Notification {
		return notification.Notification{Recipient: to, Payload: notification.Payload{Kind: notification.KindChat, ItemID: chat, ItemTitle: title}}
	}
	for name, c := range map[string]struct {
		n    notification.Notification
		want bool
	}{
		"in it": {note(sam, id, ""), true}, "not in it": {note(root, id, ""), false}, "no account": {note("who@example.com", id, ""), false},
		"on the team": {note(dana, "p1", "Website"), true}, "off the team": {note(kim, "p1", "Website"), false}, "something else": {notification.Notification{}, true},
	} {
		may, err := w.svc.MayTell(t.Context(), c.n)
		require.NoError(t, err)
		assert.Equal(t, c.want, may, name)
	}
}

func TestAssistantsStopForAPerson_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(dana, kim)
	w.say(dana, id, "let our assistants sort it out")
	for i := range PauseAfter {
		m := w.send(w.assistant([]string{dana, kim}[i%2], asker.Via{Client: " Claude\x00 "}), id, Draft{Text: "fine"})
		assert.Equal(t, "Claude", m.SentWith)
	}
	try := func(v asker.Via) error {
		r := w.assistant(dana, v)
		keys++
		_, _, err := w.svc.Send(r, w.caller(r), id, Draft{Text: "more", Key: fmt.Sprint("k", keys)})
		return err
	}
	err := try(asker.Via{})
	assert.Equal(t, http.StatusConflict, statusOf(t, err))
	assert.Contains(t, err.Error(), "20 messages")
	require.NoError(t, try(asker.Via{GoesOn: true}))
	require.NoError(t, try(asker.Via{}), "told to go on, they count anew")
	assert.Equal(t, asker.AnAssistant, w.page(kim, id, Place{Limit: 1}).Messages[0].SentWith)

	// A program with a person's key says so. It is no person who reads along, and it is
	// not stopped for writing alone.
	w.team("p1", dana, kim, sam)
	byKey := w.signedIn(&access.User{UserID: sam, Email: sam, AuthType: middleware.AuthTypeAPIKey})
	for range PauseAfter + 1 {
		assert.Equal(t, asker.AProgram, w.send(byKey, "p1", Draft{Text: "built"}).SentWith)
	}
	w.send(w.assistant(dana, asker.Via{}), "p1", Draft{Text: "seen"})
	_, err = w.svc.Wait(t.Context(), w.caller(byKey), "p1", 0, 0)
	assert.Equal(t, http.StatusBadRequest, statusOf(t, err))
	assert.Equal(t, asker.AnAssistant, w.caller(w.assistant(dana, asker.Via{Client: "An API key"})).With)

	typed := w.say(dana, id, "as I wrote it")
	changed, err := w.svc.Edit(t.Context(), w.caller(w.assistant(dana, asker.Via{Client: "Claude"})), id, typed.ID, "as it was rewritten")
	require.NoError(t, err)
	assert.Equal(t, []any{"", "Claude"}, []any{typed.SentWith, changed.SentWith})
	for who, want := range map[string]bool{kim: true, root: false} {
		may, err := w.svc.MayHear(w.as(who).Context(), id)
		require.NoError(t, err)
		assert.Equal(t, want, may, who)
	}
}

func TestSearchAndAbout_RealDB(t *testing.T) {
	w := newWorld(t)
	w.run(`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_email, project_id) VALUES ('kp1', 'kp1', 'Tills', '', $1, 'p1'), ('kp2', 'kp2', 'Pay', '', $1, 'p2')`, dana)
	w.run(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ('kp1', 'p1', 'work_item', 12), ('kp2', 'p2', 'work_item', 7)`)
	id, other := w.start(dana, kim), w.start(dana, sam)
	w.say(dana, "p1", "the **Budget** is 100% done, see WEB-12, WEB-99, PAY-7 and UTF-8")
	w.say(dana, id, "the budget in WEB-12, between us")
	w.say(dana, other, "the budget for sam")
	gone := w.say(dana, id, "budget gone")
	require.NoError(t, w.svc.Delete(t.Context(), w.caller(w.as(dana)), id, gone.ID))
	find := func(who, words, chat string) []string {
		found, more, err := w.svc.Search(t.Context(), w.caller(w.as(who)), words, chat)
		require.NoError(t, err)
		assert.False(t, more)
		out := []string{}
		for _, f := range found {
			assert.Nil(t, f.Chat.Last)
			out = append(out, f.Excerpt)
		}
		return out
	}
	assert.Equal(t, []string{"the budget in WEB-12, between us", "the Budget is 100% done, see WEB-12, WEB-99, PAY-7 and UTF-8"}, find(kim, "BUDGET", ""))
	assert.Len(t, find(kim, "budget", "p1"), 1)
	assert.Len(t, find(kim, "budget", id), 1)
	assert.Empty(t, find(kim, "0% d_ne", ""), "a wildcard is a character")
	assert.Len(t, find(kim, "0% done", ""), 1)
	assert.Equal(t, []string{"the Budget is 100% done, see WEB-12, WEB-99, PAY-7 and UTF-8"}, find(kim, "done budget", ""), "every word, in any order")
	_, _, err := w.svc.Search(t.Context(), w.caller(w.as(kim)), " b ", "")
	assert.Equal(t, http.StatusBadRequest, statusOf(t, err))
	general := func(who, text string) []string {
		found, err := w.svc.InProjects(w.as(who).Context(), who, text, 10)
		require.NoError(t, err)
		out := []string{}
		for _, f := range found {
			out = append(out, f.Chat.ID)
		}
		return out
	}
	assert.Equal(t, []string{"p1"}, general(kim, "the budget"), "the search over everything finds no chat between people")
	assert.Empty(t, general(sam, "the budget"))
	assert.Empty(t, general(root, "the budget"))
	assert.Empty(t, general(kim, " "))
	assert.Empty(t, find(root, "budget", ""))
	assert.Len(t, find(root, "budget", "p1"), 1, "an administrator searches a project's chat that they open")

	about := func(who, chat string) *About {
		a, err := w.svc.About(t.Context(), w.caller(w.as(who)), chat)
		require.NoError(t, err)
		return a
	}
	w.send(w.as(kim), "p1", Draft{Files: []string{"res1"}})
	w.run(`INSERT INTO portal_here (email) VALUES ($1)`, kim)
	a := about(kim, "p1")
	assert.Equal(t, []Person{{Email: dana, Name: "Dana"}, {Email: kim, Name: "Kim", Here: true}}, a.People)
	assert.Equal(t, []string{"WEB-12"}, a.Work, "what is there and they can open")
	require.Len(t, a.Files, 1)
	assert.Equal(t, []any{"res1.txt", "Kim", ""}, []any{a.Files[0].Name, a.Files[0].By.Name, a.Files[0].Href}, "a file that is gone keeps its name")
	assert.Equal(t, []string{"WEB-12"}, about(kim, id).Work)
	assert.Empty(t, about(sam, other).Work)
}
