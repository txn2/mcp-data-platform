package whadmin

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// TestReread (#3096): a re-read of a folder the mailbox source reads, from a
// day within the last 365, is recorded for a poller with who asked; every
// other is refused with what to change, and one under way refuses another.
func TestReread(t *testing.T) {
	r := newRig()
	mb := &fakeMailbox{}
	r.svc.deps.Mailbox = mb
	_, err := r.svc.Create(ctx, imapInput())
	require.NoError(t, err)
	_, err = r.svc.Create(ctx, input())
	require.NoError(t, err)

	day := now.AddDate(0, 0, -14).Truncate(24 * time.Hour)
	got, err := r.svc.Reread(ctx, "inbox", RereadRequest{Folder: "INBOX", Since: day.Add(15 * time.Hour), By: "admin@example.com"})
	require.NoError(t, err)
	assert.Equal(t, whimap.RereadWaiting, got.State)
	require.Len(t, mb.started, 1)
	assert.Equal(t, whimap.Reread{Source: "inbox", Folder: "INBOX", Since: day.Format(time.DateOnly), StartedBy: "admin@example.com"}, mb.started[0],
		"only the day counts, and who asked is kept")

	_, err = r.svc.Reread(ctx, "inbox", RereadRequest{Folder: "INBOX", Since: now})
	require.NoError(t, err, "today is a day within the last 365")
	_, err = r.svc.Reread(ctx, "inbox", RereadRequest{Folder: "INBOX", Since: now.AddDate(0, 0, -365)})
	require.NoError(t, err, "365 days back is the bound")

	for name, req := range map[string]RereadRequest{
		"tomorrow":   {Folder: "INBOX", Since: now.AddDate(0, 0, 1)},
		"a year ago": {Folder: "INBOX", Since: now.AddDate(0, 0, -366)},
		"no day":     {Folder: "INBOX"},
		"no folder":  {Folder: "Archive", Since: now},
	} {
		_, err := r.svc.Reread(ctx, "inbox", req)
		assert.ErrorIs(t, err, whsource.ErrInvalid, name)
	}
	_, err = r.svc.Reread(ctx, "inbox", RereadRequest{Folder: "Archive", Since: now})
	assert.ErrorContains(t, err, "INBOX", "the refusal names the folders the source reads")
	_, err = r.svc.Reread(ctx, "esp", RereadRequest{Folder: "INBOX", Since: now})
	assert.ErrorContains(t, err, "only a mailbox source", "an http source is not re-read")
	_, err = r.svc.Reread(ctx, "nope", RereadRequest{Folder: "INBOX", Since: now})
	assert.ErrorIs(t, err, ErrNotFound)

	off := imapInput()
	off.Name, off.Enabled = "off", false
	r.sources.rows["off"] = off
	_, err = r.svc.Reread(ctx, "off", RereadRequest{Folder: "INBOX", Since: now})
	assert.ErrorContains(t, err, "turned off")

	mb.running = whimap.ErrRereadRunning
	_, err = r.svc.Reread(ctx, "inbox", RereadRequest{Folder: "INBOX", Since: now})
	assert.ErrorIs(t, err, ErrRereadRunning)

	r.svc.deps.Mailbox = nil
	_, err = r.svc.Reread(ctx, "inbox", RereadRequest{Folder: "INBOX", Since: now})
	assert.ErrorIs(t, err, whsource.ErrInvalid, "a deployment with no mailbox input")
}

// TestLatestReread reads through the mailbox, and none without one.
func TestLatestReread(t *testing.T) {
	r := newRig()
	got, err := r.svc.LatestReread(ctx, "inbox")
	require.NoError(t, err)
	assert.Nil(t, got)
	want := &whimap.Reread{Folder: "INBOX"}
	r.svc.deps.Mailbox = &fakeMailbox{latest: want}
	got, err = r.svc.LatestReread(ctx, "inbox")
	require.NoError(t, err)
	assert.Same(t, want, got)
}
