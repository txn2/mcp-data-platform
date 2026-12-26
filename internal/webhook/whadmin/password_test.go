package whadmin

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// waitingInput is a mailbox source naming lee to set its password.
func waitingInput() whsource.Source {
	src := imapInput()
	src.Name, src.Enabled, src.Auth.Secret, src.Auth.SecretSetter = "team-inbox", false, "", "lee@example.com"
	return src
}

// TestWaitingMailbox pins #3129: a source waiting for its person's password
// opens no connection when saved, is listed for that person only, takes the
// password from them and nobody else, and is then enabled by an
// administrator.
func TestWaitingMailbox(t *testing.T) {
	r := newRig()
	mb := &fakeMailbox{}
	r.svc.deps.Mailbox = mb
	_, err := r.svc.Create(ctx, waitingInput())
	require.NoError(t, err)
	assert.Empty(t, mb.checked, "a source with no password opens no connection")

	enabled := true
	_, err = r.svc.Update(ctx, "team-inbox", Update{Enabled: &enabled, Auth: waitingInput().Auth, Config: waitingInput().Config})
	require.ErrorContains(t, err, "team-inbox has no password. lee@example.com sets it")

	mine, err := r.svc.PasswordsFor(ctx, "LEE@example.com")
	require.NoError(t, err)
	require.Len(t, mine, 1)
	none, err := r.svc.PasswordsFor(ctx, "pat@example.com")
	require.NoError(t, err)
	assert.NotNil(t, none)
	assert.Empty(t, none)

	at := time.Date(2026, 12, 16, 14, 2, 0, 0, time.UTC)
	_, err = r.svc.SetPassword(ctx, "team-inbox", Entered{Value: "app-password", By: "pat@example.com", At: at})
	require.ErrorIs(t, err, ErrNotSetter)
	_, err = r.svc.SetPassword(ctx, "none", Entered{Value: "app-password", By: "lee@example.com", At: at})
	require.ErrorIs(t, err, whsource.ErrNotFound)

	saved, err := r.svc.SetPassword(ctx, "team-inbox", Entered{Value: "app-password", By: "Lee@Example.com", At: at})
	require.NoError(t, err)
	assert.Equal(t, "lee@example.com", saved.Auth.SecretSetBy)
	assert.Equal(t, at, saved.Auth.SecretSetAt)
	assert.False(t, saved.Enabled, "setting it enables nothing")
	assert.Equal(t, "app-password", r.sources.rows["team-inbox"].Auth.Secret)

	_, err = r.svc.Update(ctx, "team-inbox", Update{Enabled: &enabled, Auth: waitingInput().Auth, Config: waitingInput().Config})
	require.NoError(t, err, "an administrator enables it once it has a password")
	kept := r.sources.rows["team-inbox"].Auth
	assert.Equal(t, "lee@example.com", kept.SecretSetBy, "who set it is kept by an update that carries no password")
	assert.Equal(t, []string{"mail.example.com"}, mb.checked, "enabling checks the mailbox with the password")

	r.svc.deps.NoEncryption = true
	_, err = r.svc.SetPassword(ctx, "team-inbox", Entered{Value: "other-password", By: "lee@example.com", At: at})
	require.ErrorIs(t, err, ErrCannotEncrypt)
	r.svc.deps.NoEncryption = false
	r.sources.err["update"] = errBoom
	_, err = r.svc.SetPassword(ctx, "team-inbox", Entered{Value: "other-password", By: "lee@example.com", At: at})
	require.ErrorIs(t, err, errBoom)
	r.sources.err["list"] = errBoom
	_, err = r.svc.PasswordsFor(ctx, "lee@example.com")
	require.ErrorIs(t, err, errBoom)
}

func TestSetter(t *testing.T) {
	assert.True(t, Setter(waitingInput().WithDefaults(), " lee@example.com "))
	assert.False(t, Setter(waitingInput().WithDefaults(), "pat@example.com"))
	assert.False(t, Setter(input(), "lee@example.com"), "an http source names no setter")
}

// TestAPasswordIsSetOnTheSourceThereIs: saving a password writes the whole
// record, and what an administrator saved in the same moment stays. A password
// goes to the server and the account it was entered for and to no other, and a
// person who is no longer asked sets nothing.
func TestAPasswordIsSetOnTheSourceThereIs(t *testing.T) {
	at := time.Date(2026, 12, 16, 14, 2, 0, 0, time.UTC)
	begin := func(edit func(*whsource.Source)) *rig {
		r := newRig()
		r.svc.deps.Mailbox = &fakeMailbox{}
		_, err := r.svc.Create(ctx, waitingInput())
		require.NoError(t, err)
		r.sources.meanwhile = func() {
			src := r.sources.rows["team-inbox"]
			edit(&src)
			src.UpdatedAt = src.UpdatedAt.Add(time.Second)
			r.sources.rows["team-inbox"] = src
		}
		return r
	}

	r := begin(func(src *whsource.Source) {
		moved := *src.Config.IMAP
		moved.Host = "new.example.com"
		src.Config.IMAP = &moved
	})
	in := Entered{Value: "app-password", By: "lee@example.com", At: at}
	_, err := r.svc.SetPassword(ctx, "team-inbox", in)
	require.ErrorIs(t, err, ErrMovedMailbox)
	assert.Equal(t, "new.example.com", r.sources.rows["team-inbox"].Config.IMAP.Host)
	assert.Empty(t, r.sources.rows["team-inbox"].Auth.Secret)

	in.Host = "mail.example.com"
	_, err = r.svc.SetPassword(ctx, "team-inbox", in)
	require.ErrorIs(t, err, ErrMovedMailbox, "nor is it kept when the page showed the old server")
	in.Host, in.Username = "new.example.com", "someone-else"
	_, err = r.svc.SetPassword(ctx, "team-inbox", in)
	require.ErrorIs(t, err, ErrMovedMailbox)
	in.Username = r.sources.rows["team-inbox"].Auth.Username
	_, err = r.svc.SetPassword(ctx, "team-inbox", in)
	require.NoError(t, err)

	r = begin(func(src *whsource.Source) { src.Config.RawRetentionDays = 7 })
	saved, err := r.svc.SetPassword(ctx, "team-inbox", Entered{Value: "app-password", By: "lee@example.com", At: at})
	require.NoError(t, err)
	assert.Equal(t, 7, saved.Config.RawRetentionDays, "another setting saved meanwhile stays")
	assert.Equal(t, "app-password", r.sources.rows["team-inbox"].Auth.Secret)

	r = begin(func(src *whsource.Source) { src.Auth.SecretSetter = "pat@example.com" })
	_, err = r.svc.SetPassword(ctx, "team-inbox", Entered{Value: "app-password", By: "lee@example.com", At: at})
	require.ErrorIs(t, err, ErrNotSetter)
	assert.Empty(t, r.sources.rows["team-inbox"].Auth.Secret)
	assert.Equal(t, "pat@example.com", r.sources.rows["team-inbox"].Auth.SecretSetter)
}
