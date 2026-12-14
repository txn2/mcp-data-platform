package imapmail

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
)

// A message too large to hold is read part by part (#3038): each part's MIME
// header, then its text, then one attachment at a time, each handed on before
// the next is fetched. What is read is bounded by what arrives. A size the
// server declares can have a part skipped and never has one read, so a server
// that declares a small size and sends a large part is cut off at the limit.

// maxParts is how many parts of one message are read; the attachments past it
// are listed and not read.
const maxParts = 500

// maxPartHeader bounds one part's MIME header.
const maxPartHeader = 16 << 10

// headersPerFetch is how many parts' MIME headers one FETCH asks for, which
// keeps the command line well inside what servers accept.
const headersPerFetch = 50

// Why an attachment was listed and not read.
var (
	// ErrPartTooLarge is an attachment over the limit on one.
	ErrPartTooLarge = errors.New("imapmail: the part is over the limit on one")
	// ErrTotalReached is an attachment that does not fit in what is left of
	// the limit on one message.
	ErrTotalReached = errors.New("imapmail: the message reached the limit on what is read of one")
	// ErrTooManyParts is an attachment past the parts read of one message.
	ErrTooManyParts = fmt.Errorf("imapmail: the message has more than the %d parts read of one", maxParts)
	// ErrPartUnreadable is an attachment the server did not return, or whose
	// header or content could not be decoded. It says no more: what failed to
	// decode is the sender's text.
	ErrPartUnreadable = errors.New("imapmail: the part could not be read")
)

// PartLimits bound what is read of one message.
type PartLimits struct {
	// Text is the most text kept, and Attachment the largest attachment read,
	// both as decoded.
	Text, Attachment int64
	// Total is the most read from the server, as sent.
	Total int64
	// parts is how many parts are read, maxParts when it is zero.
	parts int
}

// PartText is the readable text of a message read part by part.
type PartText struct {
	Text string
	// Format is as Body's.
	Format string
	// Stopped is why there is more text than is here, or none of it: the
	// reasons an attachment is not read. Nil when all of it is here.
	Stopped error
	// Received is how many bytes of the message's parts the server sent.
	Received int64
}

// FileFunc is handed one attachment: its bytes, or why they were not read.
type FileFunc func(a Attachment, data []byte, skipped error) error

// leaf is one part of a message's structure that holds content, as the server
// describes it.
type leaf struct {
	path []int
	// only is a message that is not multipart, whose one part has the
	// message's own header.
	only bool
	// size is the declared size of the part as sent.
	size       int64
	encoding   string
	attachment bool
	file       Attachment
}

// leavesOf lists the parts of a body structure that hold content, in order.
func leavesOf(bs imap.BodyStructure) []leaf {
	out := []leaf{}
	if bs == nil {
		return out
	}
	_, only := bs.(*imap.BodyStructureSinglePart)
	bs.Walk(func(path []int, p imap.BodyStructure) bool {
		sp, ok := p.(*imap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		name, disp := sp.Filename(), sp.Disposition()
		out = append(out, leaf{
			path: slices.Clone(path), only: only, size: int64(sp.Size), encoding: sp.Encoding,
			attachment: name != "" || (disp != nil && strings.EqualFold(disp.Value, "attachment")),
			file:       Attachment{Name: safeFilename(name, sp.MediaType()), ContentType: sp.MediaType(), Size: decodedSize(sp.Encoding, int64(sp.Size))},
		})
		return true
	})
	return out
}

// HasParts reports whether the server described the message's parts, so it can
// be read by them.
func (e Envelope) HasParts() bool { return len(e.leaves) > 0 }

// partReader reads one message's parts, counting what arrives.
type partReader struct {
	s        *Session
	uid      uint32
	limits   PartLimits
	received int64
}

// ReadParts reads a message part by part: its text, and then each attachment,
// which file is handed in order. An attachment that is not read is handed with
// the reason, under the name and at the position it has when it is read. An
// error is the session's, or file's own.
func (s *Session) ReadParts(env Envelope, limits PartLimits, file FileFunc) (PartText, error) {
	r := &partReader{s: s, uid: env.UID, limits: limits}
	leaves, beyond := env.leaves, []leaf(nil)
	if most := cmp.Or(limits.parts, maxParts); len(leaves) > most {
		leaves, beyond = leaves[:most], leaves[most:]
	}
	heads, err := r.describe(env.Header, leaves)
	if err != nil {
		return PartText{}, err
	}
	text, err := r.text(heads)
	if err != nil {
		return PartText{}, err
	}
	if err := r.hand(heads, beyond, file); err != nil {
		return PartText{}, err
	}
	text.Received = r.received
	return text, nil
}

// hand reads each attachment of heads and hands it to file, then hands those
// of beyond, the parts past the most one message is read by, unread.
func (r *partReader) hand(heads []head, beyond []leaf, file FileFunc) error {
	index := 0
	for _, h := range heads {
		if !h.attachment {
			continue
		}
		f, err := r.file(h)
		if err != nil {
			return err
		}
		f.Index = index
		index++
		if err := file(f.Attachment, f.data, f.skipped); err != nil {
			return err
		}
	}
	for _, l := range beyond {
		if !l.attachment {
			continue
		}
		l.file.Index = index
		index++
		if err := file(l.file, nil, ErrTooManyParts); err != nil {
			return err
		}
	}
	return nil
}

// head is a part with its MIME header read: its name, type and whether it is a
// file are the header's, decided as they are for a message read whole.
type head struct {
	leaf
	header []byte
	err    error
}

// describe reads the MIME header of each part. whole is the message's own
// header, which is the part's where the message is one part.
func (r *partReader) describe(whole []byte, leaves []leaf) ([]head, error) {
	heads := make([]head, 0, len(leaves))
	for group := range slices.Chunk(leaves, headersPerFetch) {
		headers, err := r.mimeHeaders(whole, group)
		if err != nil {
			return nil, err
		}
		for i, l := range group {
			heads = append(heads, headOf(l, headers[i]))
		}
	}
	return heads, nil
}

// mimeHeaders fetches the MIME header of each of group, nil for one the server
// did not return.
func (r *partReader) mimeHeaders(whole []byte, group []leaf) ([][]byte, error) {
	if group[0].only {
		return [][]byte{whole}, nil
	}
	sections := make([]*imap.FetchItemBodySection, len(group))
	for i, l := range group {
		sections[i] = &imap.FetchItemBodySection{Specifier: imap.PartSpecifierMIME, Part: l.path}
	}
	out, _, err := r.fetch(sections, maxPartHeader)
	return out, err
}

// headOf classifies a part by its MIME header, or by the server's account of it
// when the header cannot be read.
func headOf(l leaf, raw []byte) head {
	h := head{leaf: l, err: ErrPartUnreadable}
	if raw == nil || (!l.only && len(raw) > maxPartHeader) {
		return h
	}
	fields, err := textproto.ReadHeader(bufio.NewReader(bytes.NewReader(endHeader(raw))))
	if err != nil {
		return h
	}
	mh := message.Header{Header: fields}
	if mt, _, _ := mh.ContentType(); strings.HasPrefix(mt, "multipart/") {
		return h
	}
	p, err := decode(raw, nil, 1)
	if err != nil {
		return h
	}
	h.header, h.err = raw, nil
	h.encoding = strings.TrimSpace(mh.Get("Content-Transfer-Encoding"))
	h.attachment = p.attachment
	h.file = Attachment{Name: p.name, ContentType: p.contentType, Size: decodedSize(h.encoding, l.size)}
	return h
}

// endHeader is a header block ending in the blank line that closes one.
func endHeader(raw []byte) []byte {
	trimmed := bytes.TrimRight(raw, "\r\n")
	if len(trimmed) == 0 {
		return []byte("\r\n")
	}
	return append(slices.Clone(trimmed), "\r\n\r\n"...)
}

// text reads the message's text as ReadBody chooses it: the first text/plain
// part that holds any, else the first text/html part read as text.
func (r *partReader) text(heads []head) (PartText, error) {
	plain, stopped, err := r.firstText(heads, "text/plain")
	if err != nil {
		return PartText{}, err
	}
	var html string
	if strings.TrimSpace(plain) == "" {
		var htmlStopped error
		if html, htmlStopped, err = r.firstText(heads, "text/html"); err != nil {
			return PartText{}, err
		}
		if html != "" || stopped == nil {
			stopped = htmlStopped
		}
	}
	text, format := readable(plain, html)
	return PartText{Text: text, Format: format, Stopped: stopped}, nil
}

// firstText reads the first part of contentType that holds anything, as far as
// the limit on text.
func (r *partReader) firstText(heads []head, contentType string) (text string, stopped, err error) {
	for _, h := range heads {
		if h.err != nil || h.attachment || h.file.ContentType != contentType {
			continue
		}
		p, stopped, err := r.read(h, r.limits.Text, true)
		if err != nil {
			return "", nil, err
		}
		if len(p.data) > 0 || stopped != nil {
			return string(p.data), stopped, nil
		}
	}
	return "", nil, nil
}

// readFile is an attachment and its content, or why it was not read.
type readFile struct {
	Attachment
	data    []byte
	skipped error
}

// file reads one attachment, or says why it did not.
func (r *partReader) file(h head) (readFile, error) {
	f := readFile{Attachment: h.file}
	switch {
	case h.err != nil:
		f.skipped = h.err
	case h.size > encodedLimit(h.encoding, r.limits.Attachment):
		f.skipped = ErrPartTooLarge
	case h.size > r.limits.Total-r.received:
		f.skipped = ErrTotalReached
	default:
		return r.attachment(h)
	}
	return f, nil
}

// attachment reads one that its size says is within the limits.
func (r *partReader) attachment(h head) (readFile, error) {
	f, before := readFile{Attachment: h.file}, r.received
	p, skipped, err := r.read(h, r.limits.Attachment, false)
	if err != nil || skipped != nil {
		f.Size, f.skipped = max(f.Size, decodedSize(h.encoding, r.received-before)), skipped
		return f, err
	}
	f.Size, f.data = int64(len(p.data)), p.data
	return f, nil
}

// read fetches and decodes a part, up to limit bytes decoded. stopped is why
// the part is not all here; the start of it is returned with it only when
// partial asks for that.
func (r *partReader) read(h head, limit int64, partial bool) (p part, stopped, err error) {
	ask, bound := encodedLimit(h.encoding, limit), ErrPartTooLarge
	if left := r.limits.Total - r.received; left < ask {
		ask, bound = left, ErrTotalReached
	}
	if ask <= 0 {
		return part{}, bound, nil
	}
	got, whole, err := r.fetch([]*imap.FetchItemBodySection{{Part: h.path}}, ask)
	if err != nil {
		return part{}, nil, err
	}
	raw := got[0]
	switch {
	case raw == nil:
		return part{}, ErrPartUnreadable, nil
	case !whole && !partial:
		return part{}, bound, nil
	}
	p, derr := decode(h.header, raw[:min(int64(len(raw)), ask)], limit)
	switch {
	case !whole:
		return p, bound, nil
	case p.cut:
		return p, ErrPartTooLarge, nil
	case derr != nil:
		return p, ErrPartUnreadable, nil
	}
	return p, nil, nil
}

// fetch reads sections of the message, at most limit bytes of each and one
// more, which tells a section that ends at the limit from one that goes on;
// whole reports that none goes on. Nothing past that is held, whatever the
// server sends. An answer the client cannot parse is a section not returned.
func (r *partReader) fetch(sections []*imap.FetchItemBodySection, limit int64) (out [][]byte, whole bool, err error) {
	for _, sec := range sections {
		sec.Peek, sec.Partial = true, &imap.SectionPartial{Size: limit + 1}
	}
	out, whole = make([][]byte, len(sections)), true
	cmd := r.s.c.Fetch(imap.UIDSetNum(imap.UID(r.uid)), &imap.FetchOptions{UID: true, BodySection: sections})
	for msg := cmd.Next(); msg != nil; msg = cmd.Next() {
		for item := msg.Next(); item != nil; item = msg.Next() {
			if b, ok := item.(imapclient.FetchItemDataBodySection); ok && b.Literal != nil {
				whole = r.take(b, sections, out, limit) && whole
			}
		}
	}
	if err := cmd.Close(); err != nil {
		if err := r.s.fatal(err); err != nil {
			return nil, false, err
		}
		return make([][]byte, len(sections)), true, nil
	}
	return out, whole, nil
}

// take keeps what the server sent in out, at the place of the section it
// answers, and reports whether that section ends within limit. One nobody
// asked for, or sent twice, is dropped.
func (r *partReader) take(b imapclient.FetchItemDataBodySection, sections []*imap.FetchItemBodySection, out [][]byte, limit int64) bool {
	r.received += b.Literal.Size()
	i := slices.IndexFunc(sections, func(sec *imap.FetchItemBodySection) bool { return answers(b.Section, sec) })
	if i < 0 || out[i] != nil {
		return true
	}
	data, err := io.ReadAll(io.LimitReader(b.Literal, limit+1))
	if err != nil {
		return true // the connection failed, which Close reports
	}
	out[i] = append([]byte{}, data...)
	return int64(len(data)) <= limit
}

// answers reports whether got is the section asked for. A server that does not
// echo the partial it was asked for has sent the section from its start, which
// is where every one asked for here begins.
func answers(got, asked *imap.FetchItemBodySection) bool {
	return got.Specifier == asked.Specifier && slices.Equal(got.Part, asked.Part) &&
		len(got.HeaderFields) == 0 && len(got.HeaderFieldsNot) == 0 &&
		(got.Partial == nil || got.Partial.Offset == 0)
}

// decode reads one part from its MIME header and its content as sent, through
// the reading a whole message's parts get. What was decoded before an error is
// returned with it.
func decode(header, body []byte, limit int64) (part, error) {
	mr, err := mail.CreateReader(io.MultiReader(bytes.NewReader(endHeader(header)), bytes.NewReader(body)))
	if mr == nil {
		return part{}, fmt.Errorf("imapmail: reading part: %w", err)
	}
	defer mr.Close() //nolint:errcheck // reader over memory
	p, err := mr.NextPart()
	if err != nil {
		return part{}, fmt.Errorf("imapmail: reading part: %w", err)
	}
	return readPart(p, limit)
}

// The encodings that make a part larger as sent than as decoded.
const (
	encodingBase64          = "base64"
	encodingQuotedPrintable = "quoted-printable"
)

// Base64 sends three bytes as four characters, and quoted-printable one byte
// as at most three.
const (
	base64Bytes    = 3
	base64Chars    = 4
	quotedMaxChars = 3
	// One character in base64Ends, or quotedBreaks, is allowed for line ends.
	base64Ends   = 7
	quotedBreaks = 5
)

// encodedSlack is added to every encoded limit, for the line ends and padding
// of a small part.
const encodedSlack = 1 << 10

// encodedLimit is the most a part of limit bytes takes as sent. Base64 is four
// bytes for three and its line ends, a tenth being more than lines of 40
// characters need; quoted-printable is at most three for one and its soft
// breaks.
func encodedLimit(encoding string, limit int64) int64 {
	switch strings.ToLower(encoding) {
	case encodingBase64:
		return limit/base64Bytes*base64Chars + limit/base64Ends + encodedSlack
	case encodingQuotedPrintable:
		return limit*quotedMaxChars + limit/quotedBreaks + encodedSlack
	}
	return limit
}

// base64Line is a full line of base64 as sent, and base64LineBytes what it
// decodes to.
const (
	base64Line      = 78
	base64LineBytes = 57
)

// decodedSize is about what a part declared as size bytes as sent decodes to:
// exact but for a line's length for base64, the size itself otherwise.
func decodedSize(encoding string, size int64) int64 {
	if strings.EqualFold(encoding, encodingBase64) {
		return size/base64Line*base64LineBytes + size%base64Line*base64Bytes/base64Chars
	}
	return size
}
