package whadmin

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// TestSetEnabled (#3490): a source is turned off and on without its settings.
// Turning on makes a save's checks; turning off never fails on them and ends a
// re-read.
func TestSetEnabled(t *testing.T) {
	r := newRig()
	mb := &fakeMailbox{}
	r.svc.deps.Mailbox = mb
	_, err := r.svc.Create(ctx, imapInput())
	require.NoError(t, err)
	mb.checked = nil

	mb.refuse = errBoom
	off, err := r.svc.SetEnabled(ctx, "inbox", false)
	require.NoError(t, err, "a mailbox that is away does not keep a source on")
	assert.False(t, off.Enabled)
	assert.Equal(t, []string{"inbox"}, mb.stopped)
	assert.Empty(t, mb.checked)

	_, err = r.svc.SetEnabled(ctx, "inbox", true)
	require.ErrorIs(t, err, whsource.ErrInvalid)
	assert.False(t, r.sources.rows["inbox"].Enabled)

	mb.refuse, mb.stopErr = nil, whimap.ErrNoReread
	on, err := r.svc.SetEnabled(ctx, "inbox", true)
	require.NoError(t, err)
	assert.True(t, on.Enabled)
	assert.True(t, on.UpdatedAt.After(off.UpdatedAt), "the answer carries the new version")
	assert.Equal(t, "pw", r.sources.rows["inbox"].Auth.Secret)

	_, err = r.svc.SetEnabled(ctx, "nope", true)
	assert.ErrorIs(t, err, ErrNotFound)
}

func unnamedInput() whsource.Source {
	src := imapInput()
	src.Enabled = false
	src.Auth.Secret, src.Auth.SecretSetter = "", "lee@example.com"
	src.Config.IMAP.TrustedAuthServID = ""
	return src
}

// TestServerName (#3492): a source that waits for its password is saved
// without the server's name, the name is read with the password when the
// mailbox leaves no doubt, and turning on needs it.
func TestServerName(t *testing.T) {
	for name, c := range map[string]struct {
		look whimap.Look
		want string
	}{
		"every message carries it": {whimap.Look{Server: imapmail.NameSeen{Name: "mx.example.com", In: 9, Of: 9}}, "mx.example.com"},
		"one message is no proof":  {whimap.Look{Server: imapmail.NameSeen{Name: "forged.example", In: 1, Of: 1}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig()
			r.svc.deps.Mailbox = &fakeMailbox{look: c.look}
			_, err := r.svc.Create(ctx, unnamedInput())
			require.NoError(t, err)
			got, err := r.svc.SetPassword(ctx, "inbox", Entered{Value: "app-pw", By: "lee@example.com", At: time.Now()})
			require.NoError(t, err)
			assert.Equal(t, c.want, got.Config.IMAP.TrustedAuthServID)
			_, err = r.svc.SetEnabled(ctx, "inbox", true)
			if c.want == "" {
				require.ErrorContains(t, err, "trusted_authserv_id")
				return
			}
			require.NoError(t, err)
		})
	}
	r := newRig()
	r.svc.deps.Mailbox = &fakeMailbox{lookErr: whimap.ErrRefused}
	_, err := r.svc.Create(ctx, unnamedInput())
	require.NoError(t, err)
	_, err = r.svc.SetPassword(ctx, "inbox", Entered{Value: "wrong", By: "lee@example.com", At: time.Now()})
	require.NoError(t, err, "the password is kept whatever the mailbox says now")
}

// TestUpdate_KeepsAPasswordForItsServer (#3492): a stored password is used
// only with the mail server it was entered for.
func TestUpdate_KeepsAPasswordForItsServer(t *testing.T) {
	r := newRig()
	mb := &fakeMailbox{}
	r.svc.deps.Mailbox = mb
	_, err := r.svc.Create(ctx, imapInput())
	require.NoError(t, err)
	mb.checked = nil

	moved := imapInput()
	moved.Config.IMAP.Host = "mail.other.example"
	moved.Auth.Secret = ""
	_, err = r.svc.Update(ctx, "inbox", Update{Auth: moved.Auth, Config: moved.Config})
	require.ErrorIs(t, err, ErrEnterAgain)
	assert.Empty(t, mb.checked, "nothing signs in at the new server")

	renamed := imapInput()
	renamed.Auth.Secret, renamed.Auth.Username = "", "other@example.com"
	_, err = r.svc.Update(ctx, "inbox", Update{Auth: renamed.Auth, Config: renamed.Config})
	require.ErrorIs(t, err, ErrEnterAgain, "nor another account at the same server")
	trusting := imapInput()
	trusting.Auth.Secret, trusting.Config.IMAP.TLSCABundlePEM = "", "pem"
	_, err = r.svc.Update(ctx, "inbox", Update{Auth: trusting.Auth, Config: trusting.Config})
	require.ErrorIs(t, err, ErrEnterAgain, "nor where other certificates are trusted")
	assert.Empty(t, mb.checked)

	moved.Auth.Secret = "new"
	got, err := r.svc.Update(ctx, "inbox", Update{Auth: moved.Auth, Config: moved.Config})
	require.NoError(t, err)
	assert.Equal(t, "new", got.Auth.Secret)

	theirs := r.sources.rows["inbox"]
	theirs.Auth.SecretSetter, theirs.Auth.SecretSetBy = "lee@example.com", "lee@example.com"
	r.sources.rows["inbox"] = theirs
	mb.checked = nil
	back := imapInput()
	back.Auth.Secret, back.Auth.SecretSetter = "", "lee@example.com"
	on := true
	got, err = r.svc.Update(ctx, "inbox", Update{Enabled: &on, Auth: back.Auth, Config: back.Config})
	require.NoError(t, err)
	assert.Empty(t, got.Auth.Secret, "the password another person entered is dropped")
	assert.False(t, got.Enabled)
	assert.Empty(t, got.Config.IMAP.TrustedAuthServID)
	assert.Empty(t, mb.checked)
	assert.Contains(t, r.svc.Warnings(ctx, got)[0], "lee@example.com enters the password")
}

// TestUpdate_AnotherAccountDropsAPersonsPassword (#3492): the server stays, so
// the name it signs its checks with does too.
func TestUpdate_AnotherAccountDropsAPersonsPassword(t *testing.T) {
	r := newRig()
	r.svc.deps.Mailbox = &fakeMailbox{}
	_, err := r.svc.Create(ctx, imapInput())
	require.NoError(t, err)
	theirs := r.sources.rows["inbox"]
	theirs.Auth.SecretSetter, theirs.Auth.SecretSetBy = "lee@example.com", "lee@example.com"
	r.sources.rows["inbox"] = theirs

	next, on := imapInput(), true
	next.Auth.Secret, next.Auth.SecretSetter, next.Auth.Username = "", "lee@example.com", "other@example.com"
	got, err := r.svc.Update(ctx, "inbox", Update{Enabled: &on, Auth: next.Auth, Config: next.Config})
	require.NoError(t, err)
	assert.Empty(t, got.Auth.Secret)
	assert.False(t, got.Enabled)
	assert.Equal(t, theirs.Config.IMAP.TrustedAuthServID, got.Config.IMAP.TrustedAuthServID)
}

func TestUpdate_RefusesAnOlderVersion(t *testing.T) {
	r := newRig()
	src, err := r.svc.Create(ctx, input())
	require.NoError(t, err)
	old := basedon.With(context.Background(), Version(src)+"x")
	_, err = r.svc.Update(old, src.Name, Update{Auth: src.Auth, Config: src.Config})
	require.Error(t, err)
	now := basedon.With(context.Background(), Version(src))
	_, err = r.svc.Update(now, src.Name, Update{Auth: src.Auth, Config: src.Config})
	require.NoError(t, err)
}

// TestRemind (#3495): the person who has the password is written to, once an
// hour, and nobody is for a source that waits for nobody.
func TestRemind(t *testing.T) {
	r := newRig()
	_, err := r.svc.Create(ctx, unnamedInput())
	require.NoError(t, err)
	_, err = r.svc.Remind(ctx, "inbox", "admin@example.com")
	require.ErrorIs(t, err, ErrNoMessages)

	var sent []Reminder
	r.svc.deps.Remind = func(_ context.Context, m Reminder) error { sent = append(sent, m); return nil }
	to, err := r.svc.Remind(ctx, "inbox", "admin@example.com")
	require.NoError(t, err)
	assert.Equal(t, "lee@example.com", to)
	assert.Equal(t, []Reminder{{To: "lee@example.com", Source: "inbox", Username: "platform", Host: "mail.example.com", By: "admin@example.com"}}, sent)
	at, err := r.svc.LastReminded(ctx, "inbox")
	require.NoError(t, err)
	assert.Equal(t, now, at)
	_, err = r.svc.Remind(ctx, "inbox", "other@example.com")
	require.ErrorIs(t, err, ErrRemindedAlready)

	r.sources.reminded = nil
	r.svc.EnableReminders(func(context.Context, Reminder) error { return errBoom })
	_, err = r.svc.Remind(ctx, "inbox", "admin@example.com")
	require.ErrorIs(t, err, errBoom)
	assert.Nil(t, r.sources.reminded, "one that was not sent holds back no other")

	_, err = r.svc.Create(ctx, input())
	require.NoError(t, err)
	_, err = r.svc.Remind(ctx, input().Name, "admin@example.com")
	require.ErrorIs(t, err, ErrNothingToRemind)
	_, err = r.svc.Remind(ctx, "nope", "admin@example.com")
	require.ErrorIs(t, err, ErrNotFound)
	assert.Len(t, sent, 1)
}

func TestStopAndCount(t *testing.T) {
	r := newRig()
	_, err := r.svc.StopReread(ctx, "nope")
	require.ErrorIs(t, err, ErrNotFound)
	mb := &fakeMailbox{count: 12}
	r.svc.deps.Mailbox = mb
	_, err = r.svc.Create(ctx, imapInput())
	require.NoError(t, err)
	got, err := r.svc.StopReread(ctx, "inbox")
	require.NoError(t, err)
	assert.Equal(t, whimap.RereadStopped, got.State)

	req := RereadRequest{Folder: "INBOX", Since: r.svc.deps.Now()}
	n, err := r.svc.CountSince(ctx, "inbox", req)
	require.NoError(t, err)
	assert.Equal(t, 12, n)
	_, err = r.svc.CountSince(ctx, "inbox", RereadRequest{Folder: "Other", Since: r.svc.deps.Now()})
	require.ErrorIs(t, err, whsource.ErrInvalid)
	mb.lookErr = whimap.ErrDown
	_, err = r.svc.CountSince(ctx, "inbox", req)
	require.ErrorIs(t, err, whsource.ErrInvalid, "a mailbox that is away is said, not a failure of the platform")
}

func TestNameFree(t *testing.T) {
	r := newRig()
	_, err := r.svc.Create(ctx, input())
	require.NoError(t, err)
	for name, want := range map[string]string{
		input().Name: "A source with this name already exists.", "new": "new", "Bad Name": "lowercase", "free-name": "",
	} {
		got, err := r.svc.NameFree(ctx, name, "scratch")
		require.NoError(t, err)
		if want == "" {
			assert.Empty(t, got)
			continue
		}
		assert.Contains(t, got, want)
	}
	r.regs.rows["x"] = tableregister.Registration{Connection: tg.Connection, Catalog: tg.Catalog, Schema: tg.Schema, Table: whsource.Source{Name: "free-name"}.TableName()}
	got, err := r.svc.NameFree(ctx, "free-name", "scratch")
	require.NoError(t, err)
	assert.Contains(t, got, "already exists")
}

func TestWaiting(t *testing.T) {
	r := newRig()
	db := &fakeDatabase{waiting: OutboxWaiting{Rows: 3}}
	r.svc.deps.Database = db
	got, ok, err := r.svc.Waiting(ctx, postgresInput())
	require.NoError(t, err)
	assert.True(t, ok)
	assert.EqualValues(t, 3, got.Rows)
	_, ok, err = r.svc.Waiting(ctx, input())
	require.NoError(t, err)
	assert.False(t, ok)
	db.refuse = errBoom
	_, _, err = r.svc.Waiting(ctx, postgresInput())
	assert.ErrorIs(t, err, errBoom)
}

// TestCheckConnection (#3491): what a new source needs is made under a name of
// its own and taken away, whatever came of it.
func TestCheckConnection(t *testing.T) {
	r := newRig()
	require.NoError(t, r.svc.CheckConnection(ctx, "scratch"))
	assert.Equal(t, 1, r.tables.created)
	assert.Equal(t, 1, r.tables.dropped)
	assert.Empty(t, r.sources.rows)
	assert.Empty(t, r.regs.rows)
	require.NoError(t, r.svc.CanStore("scratch"))

	r.tables.err["probe"] = errBoom
	require.ErrorIs(t, r.svc.CheckConnection(ctx, "scratch"), ErrUnusable)
	r.tables.err["create"] = errBoom
	require.ErrorIs(t, r.svc.CheckConnection(ctx, "scratch"), ErrUnusable)
	assert.Equal(t, 3, r.tables.dropped)
	r.tables.err["target"] = errBoom
	require.ErrorIs(t, r.svc.CheckConnection(ctx, "scratch"), errBoom)
	require.ErrorIs(t, r.svc.CanStore("scratch"), errBoom)
	assert.Equal(t, 3, r.tables.dropped, "a refused connection is asked nothing")
}

func TestDatabaseTablesAndLook(t *testing.T) {
	r := newRig()
	_, _, err := r.svc.DatabaseTables(ctx, "orders")
	require.ErrorIs(t, err, whsource.ErrInvalid)
	_, err = r.svc.Look(ctx, imapInput())
	require.Error(t, err)

	r.svc.deps.Database = &fakeDatabase{}
	r.svc.deps.Mailbox = &fakeMailbox{look: whimap.Look{Folders: []imapmail.Folder{{Name: "INBOX"}}}}
	tables, more, err := r.svc.DatabaseTables(ctx, "orders")
	require.NoError(t, err)
	assert.True(t, more)
	assert.Len(t, tables, 1)
	look, err := r.svc.Look(ctx, imapInput())
	require.NoError(t, err)
	assert.Len(t, look.Folders, 1)
	r.svc.deps.Database = &fakeDatabase{refuse: errBoom}
	_, _, err = r.svc.DatabaseTables(ctx, "orders")
	require.ErrorIs(t, err, errBoom)
}

// TestWithinLimits (#3491): a value past the highest one is refused, and one
// that was saved before there was a highest one may stay.
func TestWithinLimits(t *testing.T) {
	r := newRig()
	src := input()
	days := 40_000
	src.Config.CompactedRetentionDays = &days
	_, err := r.svc.Create(ctx, src)
	require.ErrorContains(t, err, "at most 36500")

	ok, err := r.svc.Create(ctx, input())
	require.NoError(t, err)
	old := r.sources.rows[ok.Name]
	old.Config.RateLimitPerMinute, old.Config.RawRetentionDays = 2_000_000, 5000
	r.sources.rows[ok.Name] = old
	_, err = r.svc.Update(ctx, ok.Name, Update{Auth: old.Auth, Config: old.Config})
	require.NoError(t, err)
	old.Config.RateLimitPerMinute++
	_, err = r.svc.Update(ctx, ok.Name, Update{Auth: old.Auth, Config: old.Config})
	require.ErrorContains(t, err, "rate_limit_per_minute")
	old.Config.RateLimitPerMinute, old.Config.RawRetentionDays = 0, 5001
	_, err = r.svc.Update(ctx, ok.Name, Update{Auth: old.Auth, Config: old.Config})
	require.ErrorContains(t, err, "raw_retention_days")
}

func TestSameMailbox(t *testing.T) {
	at := func(host, ca string) whsource.Source {
		src := whsource.Source{Auth: whsource.Auth{Username: "inbox@example.com"}}
		src.Config.Input, src.Config.IMAP = whsource.InputIMAP, &whsource.IMAP{Host: host, TLSCABundlePEM: ca}
		return src
	}
	assert.True(t, SameMailbox(at("mail.example.com", " pem\n"), at("MAIL.example.com.", "pem")))
	assert.True(t, SameMailbox(at("mail.example.com", "pem"), at("mail.example.com", "")), "only public ones are trusted then")
	assert.False(t, SameMailbox(at("mail.example.com", ""), at("mail.example.com", "pem")))
	assert.False(t, SameMailbox(at("mail.example.com", ""), at("ma\u0130l.example.com", "")))
}
