package whimap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// file is a plain attachment of size bytes.
func file(name string, size int) string {
	return "Content-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"" + name + "\"\r\n\r\n" +
		strings.Repeat("x", size)
}

// large is a message from from, of a text body and the given attachments.
func large(id, from string, parts ...string) []byte {
	head := []string{
		"Authentication-Results: " + mx + "; dmarc=pass header.from=" + from[strings.Index(from, "@")+1:],
		"From: " + from, "Subject: Files", "Message-ID: <" + id + "@vendor.example>",
		`Content-Type: multipart/mixed; boundary="b"`, "", "--b", "Content-Type: text/plain", "", "The quarter's files.",
	}
	for _, p := range parts {
		head = append(head, "--b", p)
	}
	return mail(append(head, "--b--")...)
}

// limited is srv's source with the three limits set.
func limited(srv *server, message, attachment, total int64) whsource.Source {
	src := srv.source("app-pw")
	m := src.Config.IMAP
	m.MaxMessageBytes, m.MaxAttachmentBytes, m.MaxTotalBytes = message, attachment, total
	return src
}

// payloads decodes every event f holds, by event id.
func payloads(t *testing.T, f *fakes) map[string]Payload {
	t.Helper()
	out := map[string]Payload{}
	for _, e := range f.events(t) {
		var pl Payload
		require.NoError(t, json.Unmarshal(e.Payload, &pl))
		out[e.EventID] = pl
	}
	return out
}

// TestPoll_AMessageOverTheLimitIsReadByItsParts covers #3038: its body and
// every attachment that fits are kept, what is left out is named with the
// setting that left it out, and the addresses are the ones a second reading,
// or one with higher limits, gives.
func TestPoll_AMessageOverTheLimitIsReadByItsParts(t *testing.T) {
	msg := large("q3", "ap@vendor.example", file("a.bin", 4000), file("a.bin", 9000), file("a.bin", 4001))
	srv := startServer(t, msg)
	read := func(attachment, total int64) (Payload, *fakes) {
		f := newFakes(limited(srv, 1000, attachment, total))
		require.NoError(t, newPoller(f).Poll(context.Background(), f.sources[0]))
		return payloads(t, f)["q3@vendor.example"], f
	}

	all, f := read(10000, 1<<20)
	assert.Equal(t, "The quarter's files.", all.External.Body)
	assert.Empty(t, all.BodySkipped)
	require.Len(t, all.Attachments, 3)
	require.Len(t, f.files, 3)
	for i, size := range []int{4000, 9000, 4001} {
		assert.Empty(t, all.Attachments[i].Skipped)
		assert.Len(t, f.files[all.Attachments[i].URI], size)
	}

	one, f := read(5000, 1<<20)
	assert.Len(t, f.files, 2)
	assert.Equal(t, "over the source's max_attachment_bytes", one.Attachments[1].Skipped)
	assert.EqualValues(t, 9000, one.Attachments[1].Size)
	assert.Empty(t, one.Attachments[1].URI)
	assert.Equal(t, all.Attachments[2].URI, one.Attachments[2].URI, "one left out does not move the next one's address")

	total, f := read(10000, 10000)
	assert.Len(t, f.files, 2)
	assert.Equal(t, "the message reached the source's max_total_bytes", total.Attachments[1].Skipped)
	assert.Equal(t, all.Attachments[2].URI, total.Attachments[2].URI)
}

// TestPoll_AWithheldMessageIsNotFetched: the sender rules run on the header, so
// a large message from a sender they withhold has no part read and saves none.
func TestPoll_AWithheldMessageIsNotFetched(t *testing.T) {
	srv := startServer(t, large("spam", "x@elsewhere.example", file("a.bin", 4000)))
	f := newFakes(limited(srv, 1000, 10000, 1<<20))
	p := newPoller(f)
	fp := pollOf(t, p, f.sources[0])
	events, last, err := p.read(context.Background(), fp, []uint32{1})
	require.NoError(t, err)
	assert.Empty(t, events)
	assert.EqualValues(t, 1, last)
	assert.Zero(t, fp.received)
	assert.Empty(t, f.files)
}

// pollOf opens src's folder as a poll does.
func pollOf(t *testing.T, p *Poller, src whsource.Source) *folderPoll {
	t.Helper()
	s, err := p.cfg.Open(context.Background(), account(src))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	validity, _, err := s.Examine("Platform")
	require.NoError(t, err)
	return &folderPoll{s: s, src: src, folder: "Platform", validity: validity, policy: policyOf(*src.Config.IMAP), mark: &Mark{}}
}

// TestPoll_StopsWhenItHasReadEnough: a poll files what it has and leaves the
// rest to the next one, once it has read as much as one does or used half of
// its session.
func TestPoll_StopsWhenItHasReadEnough(t *testing.T) {
	msgs := make([][]byte, 0, 3)
	for i := range 3 {
		msgs = append(msgs, large(fmt.Sprintf("m%d", i), "ap@vendor.example", file("a.bin", 10)))
	}
	srv := startServer(t, msgs...)
	f := newFakes(limited(srv, 100, 1000, 1<<20))
	p := newPoller(f)

	fp := pollOf(t, p, f.sources[0])
	fp.received = maxPollBytes
	fp.skipped = []imapmail.Unreadable{{UID: 1}, {UID: 3}}
	events, last, err := p.read(context.Background(), fp, []uint32{1, 2, 3})
	require.NoError(t, err)
	assert.Len(t, events, 1)
	assert.EqualValues(t, 1, last)
	assert.Equal(t, []imapmail.Unreadable{{UID: 1}}, fp.skipped, "one past the last message read is the next poll's to report")

	ctx, cancel := context.WithTimeout(context.Background(), sessionTimeout/4)
	defer cancel()
	for want := 1; want <= 3; want++ {
		require.NoError(t, p.Poll(ctx, f.sources[0]))
		assert.EqualValues(t, want, f.marks["vendor-mail/Platform"].LastUID)
		assert.Len(t, payloads(t, f), want, "each poll files one message and none is missed")
	}
}

// TestPoll_NoAttachmentNameReachesTheLogs: what a failed save logs, and what it
// leaves on the source's page, names the message by its number only.
func TestPoll_NoAttachmentNameReachesTheLogs(t *testing.T) {
	const name = "Quarter 3 & secret plan.pdf"
	srv := startServer(t, large("q3", "ap@vendor.example", file(name, 4000)))
	f := newFakes(limited(srv, 1000, 10000, 1<<20))
	f.fileErr = errors.New("storing mcp://persona/admin/f/Quarter%203%20&%20secret%20plan.pdf (" + name + "): bucket down")
	var logs bytes.Buffer
	p := newPoller(f)
	p.cfg.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	require.Error(t, p.Poll(context.Background(), f.sources[0]))
	for where, text := range map[string]string{"log": logs.String(), "mark": f.marks["vendor-mail/Platform"].LastError} {
		assert.Contains(t, text, "attachment 0 of message uid 1", where)
		assert.Contains(t, text, "bucket down", where)
		assert.NotContains(t, text, "secret", where)
		assert.NotContains(t, text, "quarter's files", where)
	}
	assert.Equal(t, "a bad name", (&unnamedError{err: errors.New("a bad name"), name: "a"}).Error(), "a name too short to say anything is left")
	require.ErrorIs(t, &unnamedError{err: context.Canceled, name: "report.pdf"}, context.Canceled, "what failed can still be told")
}

// TestMessage_WithoutItsPartsIsFiledWithTheReason: the server's list of the
// parts could not be read, so the message is its headers and why.
func TestMessage_WithoutItsPartsIsFiledWithTheReason(t *testing.T) {
	m := &message{
		src: whsource.Source{Name: "s", Config: whsource.Config{IMAP: &whsource.IMAP{}}},
		env: imapmail.Envelope{UID: 3, Size: 99, Arrived: time.Unix(1, 0)},
	}
	ev, err := m.event(context.Background(), newFakes(), "r1")
	require.NoError(t, err)
	var pl Payload
	require.NoError(t, json.Unmarshal(ev.Payload, &pl))
	assert.Contains(t, pl.BodySkipped, "the message is 99 bytes, over the source's max_message_bytes")
	assert.Equal(t, []Attachment{}, pl.Attachments)

	assert.Equal(t, "the message has more parts than are read of one", reason(imapmail.ErrTooManyParts))
	assert.Equal(t, "it could not be read", reason(imapmail.ErrPartUnreadable))
}

// smallFiles refuses a file over a limit, as the resource store does.
type smallFiles struct {
	*fakes
	limit int64
}

func (s *smallFiles) PutFile(ctx context.Context, src whsource.Source, f File) (uri, id string, err error) {
	if int64(len(f.Data)) > s.limit {
		return "", "", fmt.Errorf("saving: %w", &resource.UploadLimitError{Max: s.limit})
	}
	return s.fakes.PutFile(ctx, src, f)
}

// #3572: an attachment over the deployment's upload limit is left out with the
// setting named, the rest are kept, and the mailbox is read on.
func TestPoll_AnAttachmentOverTheUploadLimitIsSkipped(t *testing.T) {
	srv := startServer(t, large("q3", "ap@vendor.example", file("a.bin", 4000), file("b.bin", 9000)))
	f := newFakes(limited(srv, 1000, 10000, 1<<20))
	p := newPoller(f)
	p.cfg.Files = &smallFiles{fakes: f, limit: 5000}
	require.NoError(t, p.Poll(context.Background(), f.sources[0]))
	got := payloads(t, f)["q3@vendor.example"]
	require.Len(t, got.Attachments, 2)
	assert.Empty(t, got.Attachments[0].Skipped)
	assert.Contains(t, got.Attachments[1].Skipped, "Admin > Settings > Resources")
	assert.Empty(t, got.Attachments[1].URI)
	assert.Len(t, f.files, 1)
}
