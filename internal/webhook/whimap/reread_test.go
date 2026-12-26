package whimap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// fakeRereads keeps the re-reads a poller records, by source.
type fakeRereads struct {
	mu        sync.Mutex
	owed      []Reread
	owedErr   error
	recordErr error
	recorded  map[string][]Reread
	// stopAfter stops a re-read once this many states were recorded.
	stopAfter int
}

func (f *fakeRereads) Owed(context.Context) ([]Reread, error) { return f.owed, f.owedErr }

func (f *fakeRereads) Record(_ context.Context, r Reread) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recorded == nil {
		f.recorded = map[string][]Reread{}
	}
	f.recorded[r.Source] = append(f.recorded[r.Source], r)
	return f.stopAfter > 0 && len(f.recorded[r.Source]) >= f.stopAfter, f.recordErr
}

func (f *fakeRereads) last(source string) Reread {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := f.recorded[source]
	if len(all) == 0 {
		return Reread{}
	}
	return all[len(all)-1]
}

// failingEvents lists a window and fails to read it.
type failingEvents struct{ windows []whstore.Window }

func (f failingEvents) Live(context.Context, string) ([]whstore.Window, error) { return f.windows, nil }

func (failingEvents) WindowEvents(context.Context, whsource.Source, whstore.Window) ([]whevent.Stored, error) {
	return nil, errors.New("bucket down")
}

// rereadPoller is a poller over f with a store of re-reads and the stored
// events events, logging to log.
func rereadPoller(f *fakes, rr *fakeRereads, events EventReader, log *bytes.Buffer) *Poller {
	return New(Config{
		Sources: f, Objects: f, Bucket: "resources", Recorder: f, RawWindows: f, Marks: f, Files: f,
		Lock: f.lock, Replica: "r1", Rereads: rr, Events: events,
		Logger: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
}

// today is the re-read's day: the day before today in UTC, which every
// message the test server holds arrived on or after in any time zone. The
// server stamps a message with the machine's local time, and IMAP's SINCE
// compares days, so today's UTC day misses every message when the local day
// is behind it.
func today() string { return time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly) }

// window is one live window holding events, covering now.
func window(events []whevent.Stored) *fakeEvents {
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Hour)
	return &fakeEvents{
		windows: []whstore.Window{{Start: start, Length: 3 * time.Hour}},
		events:  map[time.Time][]whevent.Stored{start: events},
	}
}

// TestReread_FilesWhatTheRulesAllowNow is #3096's first and second
// criteria at the unit: mail a poll held back because allow_senders did not
// name its sender is filed by a re-read once it does, the unauthenticated and
// the unnamed are held back still, the watermark stays, and a second re-read
// files nothing new.
func TestReread_FilesWhatTheRulesAllowNow(t *testing.T) {
	srv := startServer(t, invoice, forged, newsletter, noID)
	before := srv.source("app-pw")
	before.Config.IMAP.AllowSenders = []string{"@other.example"}
	f := newFakes(before)
	var log bytes.Buffer
	rr := &fakeRereads{}
	p := rereadPoller(f, rr, &fakeEvents{}, &log)
	require.NoError(t, p.Poll(context.Background(), before))
	require.Empty(t, f.events(t), "the poll files nothing from a sender allow_senders does not name")
	mark := f.marks["vendor-mail/Platform"]
	require.EqualValues(t, 4, mark.LastUID)

	after := srv.source("app-pw")
	got := p.Reread(context.Background(), after, Reread{Source: after.Name, Folder: "Platform", Since: today(), StartedBy: "admin@example.com"})
	assert.Equal(t, RereadFinished, got.State, got.Error)
	assert.Equal(t, RereadCounts{Filed: 2, NotAllowed: 1, Unauthenticated: 1}, got.Counts)
	assert.EqualValues(t, 4, got.Read)
	assert.False(t, got.Limited)
	assert.Len(t, f.events(t), 2, "the invoice and the message with no id are filed")
	assert.Len(t, f.files, 1, "the invoice's attachment is saved as a resource")
	assert.Equal(t, mark, f.marks["vendor-mail/Platform"], "the watermark and its counts are left where they were")
	last := rr.last(after.Name)
	assert.Equal(t, RereadFinished, last.State)
	require.NotNil(t, last.FinishedAt)
	assert.Equal(t, got.Counts, last.Counts, "the counts are recorded where the source's page reads them")

	again := rereadPoller(f, rr, window(f.events(t)), &log)
	second := again.Reread(context.Background(), after, Reread{Source: after.Name, Folder: "Platform", Since: today()})
	assert.Equal(t, RereadCounts{AlreadyFiled: 2, NotAllowed: 1, Unauthenticated: 1}, second.Counts,
		"a second re-read over the same days files nothing new")
	assert.Len(t, f.events(t), 2)
	assert.Contains(t, log.String(), "imap re-read finished")
}

// TestReread_SkipsASecondCopyItFiled: the same message twice in a folder is
// filed once by one re-read.
func TestReread_SkipsASecondCopyItFiled(t *testing.T) {
	srv := startServer(t, invoice, invoice)
	src := srv.source("app-pw")
	f := newFakes(src)
	got := rereadPoller(f, &fakeRereads{}, nil, &bytes.Buffer{}).
		Reread(context.Background(), src, Reread{Source: src.Name, Folder: "Platform", Since: today()})
	assert.Equal(t, RereadCounts{Filed: 1, AlreadyFiled: 1}, got.Counts)
}

// TestReread_FailuresSayNothingOfTheSignIn: a refused login, a folder the
// server does not have and stored events that cannot be read each end the
// re-read failed with a sentence of the platform's, and neither the record
// nor the log line holds the password or the username, in any encoding.
func TestReread_FailuresSayNothingOfTheSignIn(t *testing.T) {
	const secret = "S3cret-Mailbox-Pass!"
	srv := startServer(t, invoice)
	cases := map[string]struct {
		src    func() whsource.Source
		events EventReader
		folder string
		say    string
	}{
		"refused": {src: func() whsource.Source { return srv.source(secret) }, folder: "Platform", say: stopSignIn},
		"folder": {src: func() whsource.Source {
			s := srv.source("app-pw")
			s.Auth.PreviousSecret = secret
			return s
		}, folder: "Nope", say: stopAnswer},
		"stored": {
			src: func() whsource.Source { return srv.source("app-pw") }, folder: "Platform", say: stopStored,
			events: failingEvents{windows: []whstore.Window{{Start: time.Now().Add(-time.Hour), Length: 3 * time.Hour}}},
		},
		"unreachable": {src: func() whsource.Source {
			s := srv.source(secret)
			s.Config.IMAP.Port = 1
			return s
		}, folder: "Platform", say: stopReach},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src := c.src()
			f := newFakes(src)
			var log bytes.Buffer
			rr := &fakeRereads{}
			got := rereadPoller(f, rr, c.events, &log).
				Reread(context.Background(), src, Reread{Source: src.Name, Folder: c.folder, Since: today()})
			assert.Equal(t, RereadFailed, got.State)
			assert.Equal(t, c.say, got.Error)
			assert.Equal(t, c.say, rr.last(src.Name).Error)
			assert.Contains(t, log.String(), "imap re-read stopped")
			for _, form := range secretForms(secret) {
				assert.NotContains(t, log.String(), form, "the log line holds the password")
				assert.NotContains(t, got.Error, form)
			}
			assert.NotContains(t, log.String(), "as platform", "the log line names the account")
		})
	}
}

// secretForms is a secret as written, base64, hex, and URL- and JSON-escaped.
func secretForms(s string) []string {
	return []string{s, base64.StdEncoding.EncodeToString([]byte(s)), hex.EncodeToString([]byte(s)), url.QueryEscape(s), strings.ReplaceAll(s, "!", `!`)}
}

// TestRereads_TakeUpUnderTheLock: a pass takes up a waiting re-read of a
// source it can lock and runs it in the background; a source another holds
// is left, and a re-read that can never run is failed with why.
func TestRereads_TakeUpUnderTheLock(t *testing.T) {
	srv := startServer(t, invoice)
	src := srv.source("app-pw")
	off := srv.source("app-pw")
	off.Name, off.Enabled = "off-mail", false
	rr := &fakeRereads{owed: []Reread{
		{Source: src.Name, Folder: "Platform", Since: today()},
		{Source: "off-mail", Folder: "Platform", Since: today()},
		{Source: "gone", Folder: "Platform", Since: today()},
	}}
	f := newFakes(src, off)
	f.locked = true
	p := rereadPoller(f, rr, nil, &bytes.Buffer{})
	require.NoError(t, p.rereads(context.Background(), f.sources))
	p.wg.Wait()
	assert.Empty(t, rr.last(src.Name).State, "a source another replica holds is left for a later pass")
	assert.Equal(t, stopTurnOff, rr.last("off-mail").Error)
	assert.Equal(t, stopNotIMAP, rr.last("gone").Error)

	f.locked = false
	rr.owed = rr.owed[:1]
	require.NoError(t, p.Pass(context.Background()))
	p.wg.Wait()
	assert.Equal(t, RereadFinished, rr.last(src.Name).State)
	assert.EqualValues(t, 1, rr.last(src.Name).Counts.Filed)

	moved := srv.source("app-pw")
	moved.Config.IMAP.Folders = []string{"Other"}
	assert.Equal(t, stopNoFolder, rereadRefusal(moved, true, "Platform"))

	rr.owedErr = errors.New("db down")
	assert.Error(t, p.rereads(context.Background(), f.sources))
	assert.NoError(t, newPoller(f).rereads(context.Background(), f.sources), "a poller with no store takes up none")
}

// TestReread_StoppedSentences: a time limit reached is said as such, and an
// error that is not a re-read's own is said as the mailbox stopping.
func TestReread_StoppedSentences(t *testing.T) {
	var stop *rereadError
	require.ErrorAs(t, stopped(stopAnswer, context.DeadlineExceeded), &stop)
	assert.Equal(t, stopTime, stop.say)
	assert.ErrorIs(t, stop, context.DeadlineExceeded)

	f := newFakes()
	rr := &fakeRereads{}
	p := rereadPoller(f, rr, nil, &bytes.Buffer{})
	r := Reread{Source: "s"}
	require.NoError(t, p.finish(context.Background(), &r, errors.New("plain")))
	assert.Equal(t, stopAnswer, r.Error)

	bad := Reread{Source: "s", Since: "not a day"}
	run := &rereadRun{p: p, src: whsource.Source{}, r: &bad}
	require.ErrorAs(t, run.read(context.Background()), &stop)
	assert.Equal(t, stopAnswer, stop.say)
}

// TestScrub takes the username and secrets out of an error's text, keeps
// what it wraps, and leaves a short name alone.
func TestScrub(t *testing.T) {
	run := &rereadRun{src: whsource.Source{Auth: whsource.Auth{Username: "mailer", Secret: "hunter22", PreviousSecret: "pw"}}}
	err := run.scrub(errors.Join(imapmail.ErrLogin, errors.New("logging in as mailer with hunter22 pw")))
	assert.Equal(t, "imapmail: logging in\nlogging in as (the source's sign-in) with (the source's sign-in) pw", err.Error())
	assert.ErrorIs(t, err, imapmail.ErrLogin)
}

// TestStoredIDs reads only the windows a message's time falls in, each
// once, and none ending before the day read from.
func TestStoredIDs(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	old := base.Add(-72 * time.Hour)
	events := &fakeEvents{
		windows: []whstore.Window{{Start: old, Length: time.Hour}, {Start: base, Length: time.Hour}},
		events:  map[time.Time][]whevent.Stored{base: {mailEvent(t, "<a@x>")}, old: {mailEvent(t, "<old@x>")}},
	}
	st, err := newStoredIDs(context.Background(), events, whsource.Source{Name: "s"}, base.Add(-storedSlack))
	require.NoError(t, err)
	require.Len(t, st.windows, 1, "a window ended before the day read from is not read")
	has, err := st.has(context.Background(), "<a@x>", base.Add(time.Minute))
	require.NoError(t, err)
	assert.True(t, has)
	has, err = st.has(context.Background(), "<b@x>", base.Add(2*time.Hour))
	require.NoError(t, err)
	assert.False(t, has, "no window holds the time")
	st.add("<b@x>")
	has, _ = st.has(context.Background(), "<b@x>", base)
	assert.True(t, has)

	_, err = newStoredIDs(context.Background(), &fakeEvents{err: errors.New("db down")}, whsource.Source{Name: "s"}, base)
	assert.Error(t, err)
}

// TestReread_AStoreThatCannotRecordStopsIt: progress that cannot be recorded
// stops the re-read after the batch it filed, and the log says so.
func TestReread_AStoreThatCannotRecordStopsIt(t *testing.T) {
	srv := startServer(t, invoice)
	src := srv.source("app-pw")
	f := newFakes(src)
	var log bytes.Buffer
	rr := &fakeRereads{recordErr: errors.New("db down")}
	got := rereadPoller(f, rr, nil, &log).Reread(context.Background(), src, Reread{Source: src.Name, Folder: "Platform", Since: today()})
	assert.Equal(t, RereadFailed, got.State)
	assert.Equal(t, stopFiling, got.Error)
	assert.EqualValues(t, 1, got.Counts.Filed, "the batch read before it stopped is filed and counted")
	assert.Contains(t, log.String(), "recording an imap re-read")

	f = newFakes(src)
	f.putErr = errors.New("bucket down")
	got = rereadPoller(f, &fakeRereads{}, nil, &log).Reread(context.Background(), src, Reread{Source: src.Name, Folder: "Platform", Since: today()})
	assert.Equal(t, stopFiling, got.Error, "a segment that cannot be written stops the re-read")
	assert.Zero(t, got.Counts.Filed)

	f = newFakes(src)
	f.fileErr = errors.New("library down")
	got = rereadPoller(f, &fakeRereads{}, nil, &log).Reread(context.Background(), src, Reread{Source: src.Name, Folder: "Platform", Since: today()})
	assert.Equal(t, stopFiling, got.Error, "an attachment that cannot be saved stops the re-read")
}

// TestReread_StopsAndSaysWhereToGoOn (#3495): a re-read somebody stops keeps
// what it filed, one of a folder with more messages than it reads takes those
// that arrived first and names the day to go on from, and what it filed is
// counted by time as a posted request is.
func TestReread_StopsAndSaysWhereToGoOn(t *testing.T) {
	srv := startServer(t, invoice, noID)
	src := srv.source("app-pw")
	f := newFakes(src)
	counts := &countRecorder{}
	rr := &fakeRereads{stopAfter: 2}
	p := rereadPoller(f, rr, nil, &bytes.Buffer{})
	p.cfg.Counts = counts
	got := p.Reread(context.Background(), src, Reread{Source: src.Name, Folder: "Platform", Since: today()})
	assert.Equal(t, RereadStopped, got.State)
	assert.Empty(t, got.Error)
	assert.EqualValues(t, 2, got.Total)
	assert.EqualValues(t, 2, got.Counts.Filed)
	assert.Equal(t, map[string]int64{"accepted": 2}, counts.by)

	f = newFakes(src)
	rr = &fakeRereads{stopAfter: 1}
	got = rereadPoller(f, rr, nil, &bytes.Buffer{}).Reread(context.Background(), src, Reread{Source: src.Name, Folder: "Platform", Since: today()})
	assert.Empty(t, f.events(t), "one that is over before it starts reads nothing")
	assert.Zero(t, got.Total)

	p = rereadPoller(newFakes(src), &fakeRereads{}, nil, &bytes.Buffer{})
	p.maxReread = 1
	got = p.Reread(context.Background(), src, Reread{Source: src.Name, Folder: "Platform", Since: today()})
	assert.True(t, got.Limited)
	assert.EqualValues(t, 1, got.Read)
	assert.NotEmpty(t, got.ContinueFrom)
}

type countRecorder struct{ by map[string]int64 }

func (c *countRecorder) RecordCounts(_ context.Context, counts []whstore.Count) error {
	if c.by == nil {
		c.by = map[string]int64{}
	}
	for _, n := range counts {
		if n.Status != whstore.NoStatus {
			return errors.New("a mailbox answers nobody")
		}
		c.by[n.Outcome] += n.Count
	}
	return nil
}

// TestMailbox_LookAndCount (#3492, #3495): a sign-in lists the folders and the
// server's name, a wrong password and a server that is away say so in the
// platform's words, and the messages from a day on are counted.
func TestMailbox_LookAndCount(t *testing.T) {
	srv := startServer(t, invoice, forged, newsletter)
	m := NewMailbox(nil, nil)
	ctx := context.Background()
	src := srv.source("app-pw")
	got, err := m.Look(ctx, src)
	require.NoError(t, err)
	assert.Contains(t, got.Folders, imapmail.Folder{Name: "Platform", Messages: 3})
	assert.NotEmpty(t, got.Server.Name)

	n, err := m.CountSince(ctx, src, "Platform", time.Now().AddDate(0, 0, -2))
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	_, err = m.CountSince(ctx, src, "Nope", time.Now())
	require.ErrorIs(t, err, whsource.ErrInvalid)

	_, err = m.Look(ctx, srv.source("wrong"))
	assert.Equal(t, ErrRefused, err)
	src.Config.IMAP.Port = 1
	_, err = m.Look(ctx, src)
	assert.Equal(t, ErrDown, err)
}

func TestCertain(t *testing.T) {
	assert.True(t, Certain(imapmail.NameSeen{Name: "mx", In: 5, Of: 5}))
	assert.False(t, Certain(imapmail.NameSeen{Name: "mx", In: 1, Of: 1}), "one message may carry a header of its sender")
	assert.False(t, Certain(imapmail.NameSeen{Name: "mx", In: 4, Of: 5}), "a server that signs its check signs every message")
}
