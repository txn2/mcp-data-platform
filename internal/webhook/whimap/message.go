package whimap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/mailtrust"
	"github.com/txn2/mcp-data-platform/internal/untrusted"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// EventType is the event_type of every message an imap source files.
const EventType = "mail"

// Payload is one message as its event's payload: what the platform read of it
// and, under External, everything its sender wrote.
type Payload struct {
	Folder      string `json:"folder"`
	UID         uint32 `json:"uid"`
	UIDValidity uint32 `json:"uid_validity"`
	MessageID   string `json:"message_id,omitempty"`
	InReplyTo   string `json:"in_reply_to,omitempty"`
	// References are the thread's earlier Message-IDs.
	References []string `json:"references,omitempty"`
	Date       string   `json:"date,omitempty"`
	Arrived    string   `json:"arrived"`
	// FromAddress is the sender's address as the From header names it, and
	// SenderAuth what the receiving server recorded of it.
	FromAddress string `json:"from_address"`
	SenderAuth  string `json:"sender_auth"`
	Size        int64  `json:"size"`
	BodyFormat  string `json:"body_format"`
	// BodySkipped says why the body was not read, or not all of it, empty when
	// it all was.
	BodySkipped string       `json:"body_skipped,omitempty"`
	Attachments []Attachment `json:"attachments"`
	External    External     `json:"external"`
	Notice      string       `json:"notice"`
}

// External is what the message's sender wrote, cleaned of invisible and
// reordering characters, hidden HTML removed from the body.
type External struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Cc      []string `json:"cc,omitempty"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
}

// Attachment is one file a message carried: the resource it was saved as, or
// why it was not.
type Attachment struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	URI         string `json:"uri,omitempty"`
	ResourceID  string `json:"resource_id,omitempty"`
	Skipped     string `json:"skipped,omitempty"`
}

// File is one attachment to save: the library folder it goes in, the name it
// is filed under, the name it arrived with, its type and bytes.
type File struct {
	Folder string
	// Name is the file's name in its folder: the attachment's name made safe
	// as an upload's is (resource.SanitizeFilename, #3119), so the address is
	// one every reader of it can parse.
	Name string
	// Given is the name the attachment arrived with, as its sender wrote it:
	// what a download offers it as and what the resource is titled.
	Given       string
	ContentType string
	Data        []byte
}

// Files saves an attachment as a managed resource in the source's library.
type Files interface {
	PutFile(ctx context.Context, src whsource.Source, f File) (uri, id string, err error)
}

// message is one message read from the server, before it is an event.
type message struct {
	src      whsource.Source
	folder   string
	validity uint32
	env      imapmail.Envelope
	headers  imapmail.Headers
	judgment mailtrust.Judgment
	// raw is the whole message, nil when it is over max_message_bytes and read
	// by its parts.
	raw []byte
	// parts reads the message by its parts.
	parts func(imapmail.PartLimits, imapmail.FileFunc) (imapmail.PartText, error)
	// received is how many bytes of the message were read from the server.
	received int64
}

// event turns a message into its event, saving its attachments first.
func (m *message) event(ctx context.Context, files Files, replica string) (whevent.Event, error) {
	arrived := arrivedAt(m.env, m.headers)
	p := Payload{
		Folder: m.folder, UID: m.env.UID, UIDValidity: m.validity,
		MessageID: untrusted.Line(m.headers.MessageID), InReplyTo: untrusted.Line(m.headers.InReplyTo),
		Arrived: arrived.Format(time.RFC3339), FromAddress: m.judgment.From, SenderAuth: m.judgment.Auth,
		Size: m.env.Size, BodyFormat: "none", Attachments: []Attachment{}, Notice: untrusted.Notice,
		External: External{
			From: untrusted.Line(m.headers.From), To: lines(m.headers.To), Cc: lines(m.headers.Cc),
			Subject: untrusted.Line(m.headers.Subject),
		},
	}
	for _, r := range m.headers.References {
		p.References = append(p.References, untrusted.Line(r))
	}
	if !m.headers.Date.IsZero() {
		p.Date = m.headers.Date.UTC().Format(time.RFC3339)
	}
	if err := m.readBody(ctx, files, &p, arrived); err != nil {
		return whevent.Event{}, err
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return whevent.Event{}, fmt.Errorf("encoding the message's payload: %w", err)
	}
	sum := sha256.Sum256(payload)
	return whevent.Event{
		ReceivedAt: arrived, EventID: m.id(), EventType: EventType, Key: m.folder,
		ContentHash: hex.EncodeToString(sum[:]), Replica: replica, Payload: payload,
	}, nil
}

// arrivedAt is when a message's event is received: when the server received
// it, or its Date header for a server that does not say. A poll and a re-read
// give one message the same time, so its event lands in the same window.
func arrivedAt(env imapmail.Envelope, h imapmail.Headers) time.Time {
	if arrived := env.Arrived.UTC(); !arrived.IsZero() {
		return arrived
	}
	return h.Date.UTC()
}

// id is the event's id: the Message-ID, so the same message read twice (a
// renumbered folder, a retried poll) is one event after compaction. A message
// with none is named by where it is.
func (m *message) id() string {
	return eventID(m.headers, m.folder, m.validity, m.env.UID)
}

// eventID is the id of the event a message is filed as.
func eventID(h imapmail.Headers, folder string, validity, uid uint32) string {
	if id := untrusted.Line(h.MessageID); id != "" {
		return id
	}
	return fmt.Sprintf("imap:%s:%d:%d", folder, validity, uid)
}

// readBody fills the body and saves the attachments, or says why it did not.
func (m *message) readBody(ctx context.Context, files Files, p *Payload, arrived time.Time) error {
	if m.raw == nil {
		return m.readParts(ctx, files, p, arrived)
	}
	body, err := imapmail.ReadBody(m.raw)
	if err != nil {
		p.BodySkipped = "the message could not be read: " + err.Error()
		return nil //nolint:nilerr // an unreadable message is filed with the reason, not retried forever
	}
	p.BodyFormat, p.External.Body = body.Format, body.Text
	file := m.filer(ctx, files, p, arrived)
	for _, a := range body.Attachments {
		var data []byte
		skipped := imapmail.ErrPartTooLarge
		if a.Size <= m.src.Config.IMAP.MaxAttachmentBytes {
			_, data, skipped = imapmail.ReadAttachment(m.raw, a.Index)
		}
		if err := file(a, data, skipped); err != nil {
			return err
		}
	}
	return nil
}

// readParts reads a message over max_message_bytes by its parts (#3038): as
// much of its text as the limit keeps, and each attachment that fits.
func (m *message) readParts(ctx context.Context, files Files, p *Payload, arrived time.Time) error {
	if !m.env.HasParts() {
		p.BodySkipped = fmt.Sprintf("the message is %d bytes, over the source's max_message_bytes, and the server's list of its parts could not be read", m.env.Size)
		return nil
	}
	lim := m.src.Config.IMAP
	text, err := m.parts(imapmail.PartLimits{
		Text: lim.MaxMessageBytes, Attachment: lim.MaxAttachmentBytes, Total: lim.MaxTotalBytes,
	}, m.filer(ctx, files, p, arrived))
	if err != nil {
		return err
	}
	m.received = text.Received
	p.BodyFormat, p.External.Body = text.Format, text.Text
	switch {
	case text.Stopped == nil:
	case errors.Is(text.Stopped, imapmail.ErrPartTooLarge):
		p.BodySkipped = fmt.Sprintf("the text is over the source's max_message_bytes; its first %d bytes are kept", lim.MaxMessageBytes)
	default:
		p.BodySkipped = reason(text.Stopped)
	}
	return nil
}

// reason is why part of a message was not read, naming the source's setting
// where one is why. It repeats nothing the sender wrote.
func reason(err error) string {
	switch {
	case errors.Is(err, imapmail.ErrPartTooLarge):
		return "over the source's max_attachment_bytes"
	case errors.Is(err, imapmail.ErrTotalReached):
		return "the message reached the source's max_total_bytes"
	case errors.Is(err, imapmail.ErrTooManyParts):
		return "the message has more parts than are read of one"
	case errors.Is(err, errTypeNotStored):
		return "files of this type are not stored"
	}
	return "it could not be read"
}

// filer lists each of a message's attachments in p, saving the ones that were
// read as resources under the source's attachments folder, in a folder of the
// message's own. An attachment is saved under its own name, made distinct
// within the message over all of them, so one left out does not move the
// others' addresses.
func (m *message) filer(ctx context.Context, files Files, p *Payload, arrived time.Time) imapmail.FileFunc {
	dt, _, _ := whlayout.PartitionValues(arrived)
	folder := AttachmentsFolder(m.src.Name) + "/" + dt + "/" + MessageFolder(m.id())
	names := newFileNames()
	return func(a imapmail.Attachment, data []byte, skipped error) error {
		out := Attachment{Name: a.Name, ContentType: a.ContentType, Size: a.Size}
		// The name is taken before anything is skipped, so one left out does not
		// move the others' addresses. A refused type never takes one, which is
		// as stable, since the refusal depends on the name alone.
		var name string
		stored, err := storedName(a.Name)
		if err == nil {
			name = names.next(stored)
		} else if skipped == nil {
			skipped = err
		}
		if skipped != nil {
			out.Skipped = reason(skipped)
			p.Attachments = append(p.Attachments, out)
			return nil
		}
		out.URI, out.ResourceID, err = files.PutFile(ctx, m.src, File{Folder: folder, Name: name, Given: a.Name, ContentType: a.ContentType, Data: data})
		if tooLarge, ok := errors.AsType[*resource.UploadLimitError](err); ok {
			// The event says why, as it does for one over the source's own
			// limit; the poll goes on.
			out.Skipped = tooLarge.Error()
			p.Attachments = append(p.Attachments, out)
			return nil
		}
		if err != nil {
			return fmt.Errorf("saving attachment %d of message uid %d: %w", a.Index, m.env.UID, &unnamedError{err: err, name: name, given: a.Name})
		}
		p.Attachments = append(p.Attachments, out)
		return nil
	}
}

// unnamedError is a failure to save an attachment, without the attachment's
// name in its text: the poll's error is logged and shown on the source's page,
// and the name is the sender's (#3038). Both the name it is filed under and
// the name it arrived with are taken out (#3119).
type unnamedError struct {
	err   error
	name  string
	given string
}

// minNameToHide is the shortest name taken out of an error: a shorter one says
// nothing, and is part of other words.
const minNameToHide = 4

func (e *unnamedError) Error() string {
	const instead = "(its name)"
	var pairs []string
	// The longer name first, so a name inside the other is not replaced in
	// part before the whole is.
	for _, n := range longestFirst(e.given, e.name) {
		if len(n) >= minNameToHide {
			pairs = append(pairs, n, instead, url.PathEscape(n), instead)
		}
	}
	if len(pairs) == 0 {
		return e.err.Error()
	}
	return strings.NewReplacer(pairs...).Replace(e.err.Error())
}

// longestFirst is a and b, the longer first.
func longestFirst(a, b string) []string {
	if len(b) > len(a) {
		return []string{b, a}
	}
	return []string{a, b}
}

func (e *unnamedError) Unwrap() error { return e.err }

// errTypeNotStored is an attachment whose extension the platform refuses to
// store, as it refuses the same file uploaded (resource.DeniedExtensions).
var errTypeNotStored = errors.New("the file's type is not stored")

// unnamedFile is the name an attachment is filed under when nothing of the
// name it arrived with is left once made safe, or it had none.
const unnamedFile = "attachment"

// storedName is the name an attachment is filed under (#3119): the name it
// arrived with made safe exactly as an upload's is (resource.SanitizeFilename:
// lowercase, no path, no space, nothing but letters, digits, dots, hyphens and
// underscores), so the address is one url.Parse and every reader accept,
// whatever a sender wrote. A name with no stem left keeps its extension after
// unnamedFile; a name with nothing left is unnamedFile. An extension on
// resource.DeniedExtensions is refused, as an upload of it is.
func storedName(sent string) (string, error) {
	name, ok := sanitized(sent)
	switch {
	case !ok && deniedType(sent):
		return "", errTypeNotStored
	case !ok:
		return unnamedFile, nil
	case strings.TrimSuffix(name, path.Ext(name)) == "":
		return unnamedFile + name, nil
	}
	return name, nil
}

// sanitized is sent as resource.SanitizeFilename makes it, and whether it
// could: a name it refuses is filed under another, so its reason is not kept.
func sanitized(sent string) (string, bool) {
	name, err := resource.SanitizeFilename(sent)
	return name, err == nil
}

// deniedType reports whether SanitizeFilename refused sent for its extension
// rather than for having nothing left: the name made safe with one more
// character, so the extension no longer matches, ends in an extension on
// resource.DeniedExtensions once the character is taken off again.
func deniedType(sent string) bool {
	const probe = "_"
	name, err := resource.SanitizeFilename(sent + probe)
	return err == nil && resource.DeniedExtensions[path.Ext(strings.TrimSuffix(name, probe))]
}

// AttachmentsFolder is the library folder every attachment a source saved
// sits under, removed with the source.
func AttachmentsFolder(source string) string {
	return "webhooks/" + source + "/attachments"
}

// messageFolderLen is how many hex characters of the identity's hash name a
// message's folder: 64 bits, so two messages of one day never share one.
const messageFolderLen = 16

// MessageFolder names the folder a message's attachments are saved in, from
// the message's event id (#2836): its Message-ID, or where it is for one with
// none. The server's numbering is not part of it, so a renumbered folder read
// again finds each attachment at the address it was saved at and records a
// new version there, instead of filing a second copy of the mailbox. It is a
// hash, so nothing a sender wrote reaches the path.
func MessageFolder(eventID string) string {
	sum := sha256.Sum256([]byte(eventID))
	return hex.EncodeToString(sum[:])[:messageFolderLen]
}

// fileNames makes the names of one message's attachments distinct: the second
// "report.pdf" is "report-2.pdf", the third "report-3.pdf", and a name already
// taken moves on to the next number. A message is read the same way each time,
// so each attachment keeps its name across re-reads.
type fileNames struct {
	seen map[string]int
	used map[string]bool
}

func newFileNames() *fileNames {
	return &fileNames{seen: map[string]int{}, used: map[string]bool{}}
}

// next is the name the next attachment called name is saved as.
func (f *fileNames) next(name string) string {
	for n := f.seen[name] + 1; ; n++ {
		candidate := name
		if n > 1 {
			ext := path.Ext(name)
			if ext == name {
				ext = ""
			}
			candidate = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext)
		}
		if !f.used[candidate] {
			f.seen[name], f.used[candidate] = n, true
			return candidate
		}
	}
}

func lines(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, untrusted.Line(s))
	}
	return out
}
