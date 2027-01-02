// Package chat is the chats of the portal (#3602, #3603, #3611): General, one for each
// project, and those between two to eight people.
//
// Who opens a chat is decided in open.go and nowhere else, on every read, for every
// live event and before every email:
//
//   - General is open to everyone whom the portal shows chats, which its gate decides:
//     nobody of an external persona.
//   - A project's chat is open to whoever opens the project now.
//   - A chat between people is open to the people in it, signed in as themselves, by
//     a key they made for themselves or through manage_chat. Nobody else opens one:
//     no administrator, no automation, no key that somebody else made. The decision
//     is given no administrator to ask about.
//   - A chat somebody cannot open answers as one that is not there.
//
// The text, the file names and the files of a chat between people are stored
// encrypted and bound to the chat and the message. No error, log line, notice, event
// or audit record of this package holds what a message of any chat says.
package chat

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/chat/chatfile"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// Kinds of chats.
const (
	KindGeneral = "general"
	KindProject = "project"
	KindDirect  = "direct"
)

// General is the one chat that everyone is in: its id, and what it is called.
const (
	GeneralID   = libscope.GeneralID
	generalName = "General"
)

// How loud a chat is for a person: every message alerts them, only one that names
// them, or none.
const (
	LevelAll  = "all"
	LevelMe   = "me"
	LevelNone = "none"
)

// Limits.
const (
	// MaxPeople is how many people a chat between people has, the one who starts it
	// included.
	MaxPeople = 8
	// MaxText is how many characters a message has.
	MaxText = 20_000
	// MaxFiles is how many files a message has.
	MaxFiles = 20
	// PauseAfter is how many messages in a row assistants write in a chat before one
	// of them has to be told to go on.
	PauseAfter = 20
	// burst and perMinute are how many messages and files one person sends on one
	// replica, with what their assistants send.
	burst     = 30
	perMinute = 120
)

// RefusedError is a refusal in words for whoever asked.
type RefusedError struct {
	Status int
	Msg    string
}

func (e *RefusedError) Error() string { return e.Msg }

func refused(status int, msg string) error { return &RefusedError{Status: status, Msg: msg} }

// ErrNotFound answers a chat that the caller cannot open and one that is not there.
var ErrNotFound = refused(http.StatusNotFound, "there is no such chat, or you cannot open it")

// Sealer encrypts what a chat between people holds (fieldcrypt.RestFieldEncryptor).
type Sealer interface {
	Enabled() bool
	SealBound(binding, plaintext string) (string, error)
	OpenBound(binding, sealed string) (string, error)
}

// Config is what the chats of one server are built from.
type Config struct {
	DB *sql.DB
	// Seal encrypts the chats between people. Without a key there are none.
	Seal Sealer
	// Store keeps the files of chats between people; the zero value keeps none.
	Store Store
	// Library keeps the files of projects' chats in the projects' Resources; nil
	// keeps none.
	Library Library
	// People reads everyone who has signed in.
	People roster.Read
	// Projects says who opens and who is in a project.
	Projects Projects
	// Notify prepares notices, nil where there are none.
	Notify *notification.Enqueuer
	// PortalBase is the portal's address, "" for a notice without a link.
	PortalBase string
	// Writing says to every replica who is writing, and knows who is on this one.
	Writing Writing
	// KeptDays is how many days a message is kept, 0 for without limit.
	KeptDays int
}

// Service is the chats of one server.
type Service struct {
	cfg  Config
	rate *ratelimit.Limiter

	mu     sync.Mutex
	people *roster.Roster
	readAt time.Time
	files  *chatfile.Room
}

// New returns a Service over cfg, which Close ends.
func New(cfg Config) *Service {
	return &Service{
		cfg: cfg, files: chatfile.NewRoom(8*MaxFileBytes, 3*MaxFileBytes),
		rate: ratelimit.New(ratelimit.Config{RequestsPerMinute: perMinute, BurstSize: burst}),
	}
}

// Close ends what the service keeps running.
func (s *Service) Close() { s.rate.Close() }

// Projects says who opens which project.
type Projects interface {
	// Opens reports whether the person at an address opens the project now, and for
	// GeneralID whether chats are open to them at all.
	Opens(ctx context.Context, email, projectID string) (bool, error)
	// On is the projects whose team, or that of one above, the caller on ctx is on.
	On(ctx context.Context, email string) ([]string, error)
	// Team is the lines of the team of a project and of those above it.
	Team(ctx context.Context, projectID string) ([]project.Member, error)
}

// Writing says who is writing in a chat now.
type Writing interface {
	// Say tells every replica that the person is writing in the chat.
	Say(ctx context.Context, chat, email string) error
	// Stop tells every replica that they no longer are.
	Stop(ctx context.Context, chat, email string) error
	// In is who is writing in it, as this replica heard.
	In(chat string) []string
}

// Person is somebody in a chat.
type Person struct {
	Email string `json:"email" example:"dana@example.com"`
	Name  string `json:"name" example:"Dana Ruiz"`
	// Here is set where they have the portal open now.
	Here bool `json:"here,omitempty"`
	// Left is set where they have no account any longer, or may not open the portal
	// as somebody of the organization.
	Left bool `json:"left,omitempty"`
}

// Chat is a chat as its list says it.
type Chat struct {
	ID   string `json:"id" example:"prj_0d6c1f"`
	Kind string `json:"kind" enums:"general,project,direct"`
	// Name is General, the project's, or the other people's.
	Name string `json:"name" example:"Website"`
	// People is the others of a chat between people, and empty for any other.
	People []Person `json:"people"`
	// PeopleCount is how many people are in it, the caller included. The list leaves
	// it 0 for General and for a project's chat.
	PeopleCount int         `json:"people_count"`
	Project     *ProjectRef `json:"project,omitempty"`
	Last        *Last       `json:"last,omitempty"`
	// Unread is how many messages of others the caller has not read, at most 1000.
	Unread int `json:"unread"`
	// Named is set where one of those names the caller.
	Named   bool  `json:"named"`
	ReadSeq int64 `json:"read_seq"`
	Change  int64 `json:"change"`
	// Told is the place of the newest message that an unread notice of the caller is
	// about. Only one chat that is asked for has it.
	Told  int64  `json:"told,omitempty"`
	Level string `json:"level" enums:"all,me,none"`
	Can   Can    `json:"can"`
	// WhyNot is why nobody can write: archived, or left, where nobody else is there
	// any longer.
	WhyNot string `json:"why_not,omitempty" enums:"archived,left"`
}

// ProjectRef is the project of a chat.
type ProjectRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
	// Key starts the numbers of its work items. With Created it tells two projects of
	// one name apart, which have the same key unless somebody gave one of them another.
	Key     string     `json:"key,omitempty" example:"WEB"`
	Created *time.Time `json:"created_at,omitempty"`
	// Parent is the project it is in, and In the names of those above it, the topmost
	// first. Both leave out what the caller does not open.
	Parent string   `json:"parent,omitempty" example:"prj_3a90"`
	In     []string `json:"in,omitempty" example:"Stores"`
}

// Can is what the caller may do in a chat.
type Can struct {
	Write bool `json:"write"`
	// Moderate is deleting what others wrote.
	Moderate bool `json:"moderate"`
}

// Last is the newest message of a chat.
type Last struct {
	Seq  int64  `json:"seq"`
	By   Person `json:"by"`
	Mine bool   `json:"mine"`
	// Text is how it starts, in one line and without its formatting. It is empty for
	// a message with files alone.
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
	Files int       `json:"files"`
}

// Message is one message.
type Message struct {
	ID   string `json:"id" example:"msg_9f31"`
	Seq  int64  `json:"seq"`
	Chat string `json:"chat"`
	By   Person `json:"by"`
	Mine bool   `json:"mine"`
	// SentWith is what sent it for the person, such as Claude, and absent where they
	// wrote it in the portal.
	SentWith string `json:"sent_with,omitempty"`
	// Text is Markdown.
	Text      string     `json:"text"`
	Files     []File     `json:"files"`
	Reactions []Reaction `json:"reactions"`
	At        time.Time  `json:"at"`
	EditedAt  *time.Time `json:"edited_at,omitempty"`
	// Deleted is set for a message that was deleted, whose text and files are not
	// sent any longer.
	Deleted *Deleted `json:"deleted,omitempty"`
	ReplyTo string   `json:"reply_to,omitempty"`
	Thread  *Thread  `json:"thread,omitempty"`
	// Key is what the caller's page named it, on their own messages.
	Key string `json:"key,omitempty"`
	// Change is the number of its newest change, which rises for the whole chat.
	Change int64 `json:"change"`
}

// Deleted is when a message was deleted and by whom.
type Deleted struct {
	At time.Time `json:"at"`
	By Person    `json:"by"`
}

// Thread is the replies to a message.
type Thread struct {
	Count   int       `json:"count"`
	LastAt  time.Time `json:"last_at"`
	LastSeq int64     `json:"last_seq"`
	// People is who wrote in it, at most three.
	People []Person `json:"people"`
}

// Reaction is one reaction and the addresses of those who gave it.
type Reaction struct {
	Reaction string   `json:"reaction" enums:"thumbs_up,celebrate,heart,smile,eyes,thanks"`
	By       []string `json:"by"`
}

// File is a file of a message.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	// Picture is set for one that can be shown in place.
	Picture bool `json:"picture,omitempty"`
	// Href is where its content is read.
	Href string `json:"href"`
	// Resource is the file in the project's Resources, for a project's chat.
	Resource string `json:"resource,omitempty"`
}

func array(of []string) any { return pq.Array(of) }

// scan reads one row.
func scan(rows *sql.Rows, into ...any) error {
	if err := rows.Scan(into...); err != nil {
		return fmt.Errorf("reading a row of the chats: %w", err)
	}
	return nil
}

// each runs read for every row and closes them.
func each(rows *sql.Rows, read func() error) error {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := read(); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading chats: %w", err)
	}
	return nil
}

func newID(prefix string) string { return prefix + strings.ToLower(rand.Text()) }

// binding is what the value of a chat between people is encrypted for: a value moved
// to another message, file or chat does not open.
func binding(what, chat, id string) string { return "chat\x00" + what + "\x00" + chat + "\x00" + id }

const boundText = "text"

// stow is a message's text as it is stored.
func (s *Service) stow(direct bool, chat, id, text string) (string, error) {
	if !direct {
		return text, nil
	}
	out, err := s.cfg.Seal.SealBound(binding(boundText, chat, id), text)
	if err != nil {
		return "", fmt.Errorf("encrypting a message: %w", err)
	}
	return out, nil
}

// unreadable is what stands for a text or a name that does not decrypt. One of them
// keeps nobody from the rest of their chats.
const unreadable = "This cannot be read: it was encrypted with a key that the platform does not have any longer."

// text is a message's text as it was written.
func (s *Service) text(direct bool, chat, id, body string) string {
	if !direct || body == "" {
		return body
	}
	return s.opens(boundText, chat, id, body)
}

// opens decrypts what of id in chat.
func (s *Service) opens(what, chat, id, sealed string) string {
	out, err := s.cfg.Seal.OpenBound(binding(what, chat, id), sealed)
	if err != nil {
		slog.Warn("chat: something stored does not decrypt; was ENCRYPTION_KEY changed without ENCRYPTION_KEY_PREVIOUS?", "what", what, "id", id)
		return unreadable
	}
	return out
}
