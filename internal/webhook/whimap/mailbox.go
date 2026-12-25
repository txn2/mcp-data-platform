package whimap

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// Mailbox is what the admin service asks of an imap source: whether its
// mailbox can be read as configured, and how each folder's polls are going.
type Mailbox struct {
	marks   *Marks
	repairs *Repairs
	rereads *Rereads
	open    func(ctx context.Context, a imapmail.Account) (*imapmail.Session, error)
}

// NewMailbox returns the admin side of the imap input.
func NewMailbox(marks *Marks, repairs *Repairs) *Mailbox {
	return &Mailbox{marks: marks, repairs: repairs, open: imapmail.Open}
}

// WithRereads gives the admin side the store of re-reads (#3096), which a
// request writes and a poller takes up.
func (m *Mailbox) WithRereads(r *Rereads) *Mailbox {
	m.rereads = r
	return m
}

// ErrNoRereads refuses a re-read on a deployment with no store for one.
var ErrNoRereads = errors.New("this deployment keeps no re-reads")

// StartReread records a re-read for a poller to take up, refused with
// ErrRereadRunning while the source has one waiting or running.
func (m *Mailbox) StartReread(ctx context.Context, r Reread) (Reread, error) {
	if m.rereads == nil {
		return Reread{}, ErrNoRereads
	}
	return m.rereads.Start(ctx, r)
}

// StopReread ends the source's re-read, ErrNoReread when none is under way.
func (m *Mailbox) StopReread(ctx context.Context, source string) (Reread, error) {
	if m.rereads == nil {
		return Reread{}, ErrNoReread
	}
	return m.rereads.Stop(ctx, source)
}

// LatestReread is the source's latest re-read, nil when it has had none.
func (m *Mailbox) LatestReread(ctx context.Context, source string) (*Reread, error) {
	if m.rereads == nil {
		return nil, nil //nolint:nilnil // no store, no re-read
	}
	return m.rereads.Get(ctx, source)
}

// Repair is what the source's attachment repair did, nil until it has run
// (#2836).
func (m *Mailbox) Repair(ctx context.Context, source string) (*RepairRecord, error) {
	if m.repairs == nil {
		return nil, nil //nolint:nilnil // no store, no repair
	}
	return m.repairs.Get(ctx, source)
}

// Check logs in and opens each folder read-only, so a source whose login or
// folders are wrong is refused when it is saved rather than failing every poll.
func (m *Mailbox) Check(ctx context.Context, src whsource.Source) error {
	s, err := m.open(ctx, account(src))
	if err != nil {
		return fmt.Errorf("the mailbox did not accept the source's login: %w", err)
	}
	defer s.Close() //nolint:errcheck // logout after the check
	var missing []string
	for _, f := range src.Config.IMAP.Folders {
		if _, _, err := s.Examine(f); err != nil {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the mailbox has no folder %s", strings.Join(missing, ", "))
	}
	return nil
}

// Marks lists a source's folders as its polls left them.
func (m *Mailbox) Marks(ctx context.Context, source string) ([]Mark, error) {
	if m.marks == nil {
		return []Mark{}, nil
	}
	return m.marks.List(ctx, source)
}

// Look is what a sign-in to a mailbox finds (#3492): its folders with their
// messages, and the name its server signs its check of a sender with.
type Look struct {
	Folders []imapmail.Folder `json:"folders"`
	// More is set when the mailbox has more folders than are listed.
	More bool `json:"more_folders"`
	// Server is read from the newest messages of the first folder the source
	// reads, or of INBOX.
	Server imapmail.NameSeen `json:"server_name"`
}

// stopError is a sentence for the person who asked for the look.
type stopError string

func (e stopError) Error() string { return string(e) }

// Why a mailbox could not be looked into, without what its server said: that
// may name the account.
var (
	// ErrRefused is a sign-in the mailbox did not accept.
	ErrRefused error = stopError(stopSignIn)
	// ErrDown is a server that could not be reached, or stopped answering.
	ErrDown error = stopError(stopReach)
)

// Look signs in with src's settings and lists what is there. It changes
// nothing, in the mailbox or here.
func (m *Mailbox) Look(ctx context.Context, src whsource.Source) (Look, error) {
	s, err := m.session(ctx, src)
	if err != nil {
		return Look{}, err
	}
	defer func() { _ = s.Close() }()
	out := Look{}
	if out.Folders, out.More, err = s.Folders(); err != nil {
		return Look{}, ErrDown
	}
	folder := "INBOX"
	for _, f := range src.Config.IMAP.Folders {
		if slices.ContainsFunc(out.Folders, func(have imapmail.Folder) bool { return have.Name == f }) {
			folder = f
			break
		}
	}
	out.Server = nameIn(s, folder)
	return out, nil
}

// nameIn is the server's name as folder's messages show it, none when the
// folder does not open: the folders are what was looked for.
func nameIn(s *imapmail.Session, folder string) imapmail.NameSeen {
	if _, _, err := s.Examine(folder); err != nil {
		return imapmail.NameSeen{}
	}
	seen, err := s.ServerName()
	if err != nil {
		return imapmail.NameSeen{}
	}
	return seen
}

// CountSince is how many messages of folder arrived on day or later: what a
// re-read from that day would read (#3495).
func (m *Mailbox) CountSince(ctx context.Context, src whsource.Source, folder string, day time.Time) (int, error) {
	s, err := m.session(ctx, src)
	if err != nil {
		return 0, err
	}
	defer func() { _ = s.Close() }()
	if _, _, err := s.Examine(folder); err != nil {
		return 0, whsource.Refusal("the mailbox has no folder %s", folder)
	}
	uids, err := s.Search(imapmail.Criteria{Since: day})
	if err != nil {
		return 0, ErrDown
	}
	return len(uids), nil
}

func (m *Mailbox) session(ctx context.Context, src whsource.Source) (*imapmail.Session, error) {
	s, err := m.open(ctx, account(src))
	if errors.Is(err, imapmail.ErrLogin) {
		return nil, ErrRefused
	}
	if err != nil {
		return nil, ErrDown
	}
	return s, nil
}

// certain is how many of the newest messages must carry the same name before
// it is taken without a person looking at it.
const certain = 3

// Certain reports whether the name may be stored unseen: it is on top of every
// message read, and there were enough of them. A server that signs nothing
// leaves the sender's own header on top, which one message is no proof of.
func Certain(n imapmail.NameSeen) bool { return n.Name != "" && n.In == n.Of && n.Of >= certain }
