package chat

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/chat/asker"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// directPrefix starts the id of a chat between people. A project's has the
// project's.
const directPrefix = "cht_"

// opened is a chat that its caller may open now.
type opened struct {
	id string
	// project is set for a project's chat, and for no other.
	project *ProjectRef
	// people is who a chat between people is between, the caller among them.
	people []Person
	// seq and change are the newest of the chat. stored is false for a project's
	// chat in which nobody did anything yet.
	seq, change int64
	stored      bool
	readSeq     int64
	level       string
}

func (o *opened) general() bool { return o.id == GeneralID }

// direct reports a chat between people, whose text and files are encrypted.
func (o *opened) direct() bool { return o.project == nil && !o.general() }

func (o *opened) kind() string {
	switch {
	case o.general():
		return KindGeneral
	case o.direct():
		return KindDirect
	}
	return KindProject
}

// name is what a chat is called that is not between people.
func (o *opened) name() string {
	if o.project != nil {
		return o.project.Name
	}
	return generalName
}

// whyNot is why nobody can write in it, "" where they can.
func (o *opened) whyNot(me string) string {
	if !o.direct() {
		if o.project != nil && o.project.Archived {
			return "archived"
		}
		return ""
	}
	if !slices.ContainsFunc(o.people, func(p Person) bool { return p.Email != me && !p.Left }) {
		return "left"
	}
	return ""
}

// Caller is who asks.
type Caller struct {
	asker.Asker
	// projects is the projects they open.
	projects knowledgepage.ProjectAccess
}

// opensProject reports whether the caller opens the project now.
func (c Caller) opensProject(id string) bool {
	return c.projects.All || slices.Contains(c.projects.Projects, id)
}

func (c Caller) leads(projectID string) bool {
	return c.projects.All || slices.Contains(c.projects.Leads, projectID)
}

const projectChatSQL = `
SELECT p.name, p.status = 'archived', c.id IS NOT NULL, COALESCE(c.last_seq, 0), COALESCE(c.last_change, 0), COALESCE(r.read_seq, 0), COALESCE(r.level, '')
  FROM projects p
  LEFT JOIN chats c ON c.id = p.id
  LEFT JOIN chat_reads r ON r.chat_id = p.id AND r.email = $2
 WHERE p.id = $1`

// before is the place in General of the last message from before the person $1 had an
// account. They have not missed what was said until then.
const before = `COALESCE((SELECT b.seq FROM chat_messages b WHERE b.chat_id = '` + GeneralID + `'
	AND b.created_at < (SELECT u.created_at FROM users u WHERE u.email = $1) ORDER BY b.created_at DESC LIMIT 1), 0)`

const generalChatSQL = `
SELECT c.last_seq, c.last_change, GREATEST(COALESCE(r.read_seq, 0), ` + before + `), COALESCE(r.level, '')
  FROM chats c
  LEFT JOIN chat_reads r ON r.chat_id = c.id AND r.email = $1
 WHERE c.id = '` + GeneralID + `'`

// inDirect is the chats between people that the person at the address $n is in, by
// who they are and not by the address: whoever is given it later is not in them.
const inDirect = `SELECT m.chat_id FROM chat_people m JOIN users u ON u.person_id = m.person_id WHERE u.email = `

const directChatSQL = `
SELECT c.last_seq, c.last_change, COALESCE(r.read_seq, 0), COALESCE(r.level, '')
  FROM chats c
  LEFT JOIN chat_reads r ON r.chat_id = c.id AND r.email = $2
 WHERE c.id = $1 AND c.people_key IS NOT NULL AND c.id IN (` + inDirect + `$2)`

// open is the chat by that id as the caller may open it now. It is the one decision
// of who reads and writes a chat.
func (s *Service) open(ctx context.Context, c Caller, id string) (*opened, error) {
	if id == GeneralID {
		o := opened{id: id}
		err := s.cfg.DB.QueryRowContext(ctx, generalChatSQL, c.Email).Scan(&o.seq, &o.change, &o.readSeq, &o.level)
		o.stored = true
		return &o, notThere(err)
	}
	if strings.HasPrefix(id, directPrefix) {
		return s.openDirect(ctx, c, id)
	}
	if id == "" || !c.opensProject(id) {
		return nil, ErrNotFound
	}
	o := opened{id: id, project: &ProjectRef{ID: id}}
	err := s.cfg.DB.QueryRowContext(ctx, projectChatSQL, id, c.Email).
		Scan(&o.project.Name, &o.project.Archived, &o.stored, &o.seq, &o.change, &o.readSeq, &o.level)
	return &o, notThere(err)
}

func (s *Service) openDirect(ctx context.Context, c Caller, id string) (*opened, error) {
	if !c.Themselves || !s.sealed() {
		return nil, ErrNotFound
	}
	o := opened{id: id, stored: true}
	err := s.cfg.DB.QueryRowContext(ctx, directChatSQL, id, c.Email).Scan(&o.seq, &o.change, &o.readSeq, &o.level)
	if err := notThere(err); err != nil {
		return nil, err
	}
	in, err := s.peopleOf(ctx, []string{id})
	o.people = in[id]
	return &o, err
}

// notThere is ErrNotFound for a read that found no chat.
func notThere(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("reading a chat: %w", err)
	}
	return nil
}

// sealed reports whether this deployment can encrypt, without which there are no
// chats between people.
func (s *Service) sealed() bool { return s.cfg.Seal != nil && s.cfg.Seal.Enabled() }

// writable is open for somebody who writes.
func (s *Service) writable(ctx context.Context, c Caller, id string) (*opened, error) {
	o, err := s.open(ctx, c, id)
	if err != nil {
		return nil, err
	}
	switch o.whyNot(c.Email) {
	case "archived":
		return nil, refused(http.StatusConflict, "this project is archived: its chat can be read and not written in")
	case "left":
		return nil, refused(http.StatusConflict, "nobody else is in this chat any longer: it can be read and not written in")
	}
	return o, nil
}

// MayHear reports whether the caller on ctx may know that a chat changed. It is the
// rule the chat is opened by. The stream that asks is open to more people than the
// routes of the chats, so what their gate asks is asked here.
func (s *Service) MayHear(ctx context.Context, id string) (bool, error) {
	if id == GeneralID && !knowledgepage.Projects(ctx).Chats {
		return false, nil
	}
	c, err := s.CallerOf(ctx)
	if err == nil {
		_, err = s.open(ctx, c, id)
	}
	if _, no := errors.AsType[*RefusedError](err); no {
		return false, nil
	}
	return err == nil, err
}

const chatPeopleSQL = `
SELECT m.chat_id, m.email, m.name, u.email IS NULL, COALESCE(h.seen_at > NOW() - INTERVAL '75 seconds', FALSE)
  FROM chat_people m
  LEFT JOIN users u ON u.person_id = m.person_id
  LEFT JOIN portal_here h ON h.email = m.email
 WHERE m.chat_id = ANY($1)
 ORDER BY m.chat_id, LOWER(m.name), m.email`

// peopleOf is who chats between people are between.
func (s *Service) peopleOf(ctx context.Context, chats []string) (map[string][]Person, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, chatPeopleSQL, array(chats))
	if err != nil {
		return nil, fmt.Errorf("reading who is in a chat: %w", err)
	}
	type in struct {
		chat string
		Person
	}
	var all []in
	if err := each(rows, func() error {
		var p in
		if err := rows.Scan(&p.chat, &p.Email, &p.Name, &p.Left, &p.Here); err != nil {
			return fmt.Errorf("reading who is in a chat: %w", err)
		}
		all = append(all, p)
		return nil
	}); err != nil {
		return nil, err
	}
	known, err := rosterWith(ctx, s, all, func(p in) string {
		if p.Left {
			return ""
		}
		return p.Email
	})
	if err != nil {
		return nil, err
	}
	out := map[string][]Person{}
	for _, p := range all {
		out[p.chat] = append(out[p.chat], p.as(known))
	}
	return out, nil
}

// as is p, who is in a chat, by what the deployment knows of them now.
func (p Person) as(known *roster.Roster) Person {
	now, found := known.Known(p.Email)
	if p.Left = p.Left || !found || now.Out; p.Left {
		p.Here = false
	} else if now.Name != "" {
		p.Name = now.Name
	}
	p.Name = nameOr(p.Name, p.Email)
	return p
}

func nameOr(name, email string) string {
	if name == "" {
		return email
	}
	return name
}

// rosterKept is how long the people of the deployment are kept between two reads. It
// is what names are shown by; who opens a chat is asked of the database.
const rosterKept = 10 * time.Second

func (s *Service) roster(ctx context.Context) (*roster.Roster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.people != nil && time.Since(s.readAt) < rosterKept {
		return s.people, nil
	}
	return s.readRoster(ctx)
}

// rosterWith is the people, read anew where the kept list lacks one of these: somebody
// with an account whom it lacks came since it was read. The address is "" for whom it
// need not have.
func rosterWith[T any](ctx context.Context, s *Service, these []T, address func(T) string) (*roster.Roster, error) {
	known, err := s.roster(ctx)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(these, func(one T) bool { a := address(one); _, found := known.Known(a); return a != "" && !found }) {
		return s.freshRoster(ctx)
	}
	return known, nil
}

// freshRoster is the people as they are now.
func (s *Service) freshRoster(ctx context.Context) (*roster.Roster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readRoster(ctx)
}

func (s *Service) readRoster(ctx context.Context) (*roster.Roster, error) {
	all, err := s.cfg.People(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the people of a chat: %w", err)
	}
	s.people, s.readAt = roster.Of(all), time.Now()
	return s.people, nil
}

// personIn is somebody by their address, for what they wrote or did.
func personIn(known *roster.Roster, email string) Person {
	p, found := known.Known(email)
	return Person{Email: p.Email, Name: nameOr(p.Name, p.Email), Left: !found || p.Out}
}

// CallerOf is who makes the request on ctx, which the portal's gate admitted.
func (s *Service) CallerOf(ctx context.Context) (Caller, error) {
	who, err := asker.Of(ctx, s.cfg.DB)
	if errors.Is(err, asker.ErrNoAddress) || errors.Is(err, asker.ErrByTool) {
		return Caller{}, refused(http.StatusForbidden, err.Error())
	}
	if err != nil {
		return Caller{}, fmt.Errorf("reading who asks: %w", err)
	}
	c := Caller{Asker: who, projects: knowledgepage.Projects(ctx)}
	return c, c.projects.Err
}

// Direct says whether the caller can have chats with people here, and why not.
type Direct struct {
	On  bool   `json:"on"`
	Why string `json:"why,omitempty"`
}

// CanDirect is whether the caller can have chats with people.
func (s *Service) CanDirect(c Caller) Direct {
	switch {
	case !s.sealed():
		return Direct{Why: "Chats between people are stored encrypted, and this platform has no encryption key. An administrator sets ENCRYPTION_KEY to turn them on."}
	case !c.Themselves:
		return Direct{Why: "Chats between people open only for somebody who signed in themselves, or by an API key that they made for themselves."}
	}
	return Direct{On: true}
}

// Start is the chat between the caller and the people at these addresses: the one
// they have, or a new one.
func (s *Service) Start(ctx context.Context, c Caller, people []string) (ch *Chat, created bool, err error) {
	if can := s.CanDirect(c); !can.On {
		return nil, false, refused(http.StatusForbidden, can.Why)
	}
	others, err := addresses(c.Email, people)
	if err != nil {
		return nil, false, err
	}
	known, err := s.freshRoster(ctx)
	if err != nil {
		return nil, false, err
	}
	names := map[string]string{}
	for _, email := range append([]string{c.Email}, others...) {
		who, found := known.Known(email)
		if !found || who.Out {
			return nil, false, refused(http.StatusBadRequest, email+" has no account here that a chat can be with")
		}
		names[email] = who.Name
	}
	id, created, err := s.between(ctx, c, names)
	if err != nil {
		return nil, false, err
	}
	ch, err = s.One(ctx, c, id)
	return ch, created, err
}

// addresses is the others of a chat, each once.
func addresses(me string, people []string) ([]string, error) {
	var out []string
	for _, p := range people {
		p = strings.ToLower(strings.TrimSpace(p))
		if a, err := mail.ParseAddress(p); err != nil || a.Address != p {
			return nil, refused(http.StatusBadRequest, "people are named by their email addresses")
		}
		if p != me && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	switch {
	case len(out) == 0:
		return nil, refused(http.StatusBadRequest, "choose who the chat is with")
	case len(out) >= MaxPeople:
		return nil, refused(http.StatusBadRequest, fmt.Sprintf("a chat is between at most %d people, you included", MaxPeople))
	}
	return out, nil
}

const (
	newDirectSQL = `INSERT INTO chats (id, people_key, created_by) VALUES ($1, $2, $3) ON CONFLICT (people_key) DO NOTHING RETURNING id`
	addPeopleSQL = `INSERT INTO chat_people (chat_id, person_id, email, name) SELECT $1, * FROM unnest($2::TEXT[], $3::TEXT[], $4::TEXT[])`
)

// who is people as a chat keeps them.
type who struct{ ids, emails, names []string }

// key is one value for the same people in any order.
func (w who) key() string {
	sum := sha256.Sum256([]byte(strings.Join(slices.Sorted(slices.Values(w.ids)), "\n")))
	return hex.EncodeToString(sum[:])
}

const starting = "starting a chat: %w"

// between is the one chat between people, by their addresses.
func (s *Service) between(ctx context.Context, c Caller, names map[string]string) (id string, created bool, err error) {
	in, err := s.identify(ctx, names)
	if err != nil {
		return "", false, err
	}
	tx, err := s.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf(starting, err)
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, newDirectSQL, newID(directPrefix), in.key(), c.Email).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.QueryRowContext(ctx, `SELECT id FROM chats WHERE people_key = $1`, in.key()).Scan(&id); err != nil {
			return "", false, fmt.Errorf("finding a chat: %w", err)
		}
		return id, false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf(starting, err)
	}
	if _, err := tx.ExecContext(ctx, addPeopleSQL, id, pq.Array(in.ids), pq.Array(in.emails), pq.Array(in.names)); err != nil {
		return "", false, fmt.Errorf(starting, err)
	}
	if err := tx.Commit(); err != nil {
		return "", false, fmt.Errorf(starting, err)
	}
	return id, true, nil
}

func (s *Service) identify(ctx context.Context, names map[string]string) (who, error) {
	var in who
	emails := make([]string, 0, len(names))
	for email := range names {
		emails = append(emails, email)
	}
	rows, err := s.cfg.DB.QueryContext(ctx, `SELECT person_id, email FROM users WHERE email = ANY($1) ORDER BY email`, pq.Array(emails))
	if err != nil {
		return in, fmt.Errorf("reading who a chat is between: %w", err)
	}
	err = each(rows, func() error {
		var id, email string
		err := scan(rows, &id, &email)
		in.ids, in.emails, in.names = append(in.ids, id), append(in.emails, email), append(in.names, names[email])
		return err
	})
	if err != nil {
		return in, err
	}
	if len(in.ids) != len(names) {
		return in, refused(http.StatusBadRequest, "one of them has no account here any longer")
	}
	return in, nil
}
