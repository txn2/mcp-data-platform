package chat

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/mdwords"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
)

// lineRunes is how long the line is that a list quotes of a message.
const lineRunes = 200

// hearsAll is whether the person whose row r is hears of every message of the chat c.
const hearsAll = `COALESCE(NULLIF(r.level, ''), CASE WHEN c.people_key IS NULL THEN 'me' ELSE 'all' END) = 'all'`

// reaches is a message m for the person $1: of somebody else, and where it answers
// another, in a thread they wrote in, naming them, or in a chat they hear all of.
const reaches = `m.author <> $1 AND m.deleted_at IS NULL
	AND (m.parent_id IS NULL OR ` + hearsAll + `
	     OR EXISTS (SELECT 1 FROM chat_messages o WHERE o.author = $1 AND (o.id = m.parent_id OR o.parent_id = m.parent_id))
	     OR EXISTS (SELECT 1 FROM chat_mentions n WHERE n.message_id = m.id AND n.email = $1))`

// isNew is one that they have not read.
const isNew = `m.chat_id = x.id AND m.seq > seen.seq AND ` + reaches

// newIn counts what is new to the person $1 in the chat x, up to a thousand.
const newIn = `(SELECT COUNT(*) FROM (SELECT 1 FROM chat_messages m WHERE ` + isNew + ` LIMIT 1000) n)`

// fromChats is the chats x for the person $1, and up to where they have seen each. That
// of a project has no row before somebody writes in it.
const fromChats = `
  FROM x
  LEFT JOIN chats c ON c.id = x.id
  LEFT JOIN projects p ON p.id = x.id
  LEFT JOIN chat_reads r ON r.chat_id = x.id AND r.email = $1
  CROSS JOIN LATERAL (SELECT GREATEST(COALESCE(r.read_seq, 0), CASE WHEN x.id = '` + GeneralID + `' THEN ` + before + ` ELSE 0 END) AS seq) seen`

const chatRowSQL = `
SELECT x.id, COALESCE(p.id, ''), COALESCE(p.name, ''), COALESCE(p.status, '') = 'archived', COALESCE(p.work_key, ''), p.created_at,
       COALESCE(up.id, ''), COALESCE(up.name, ''), COALESCE(top.id, ''), COALESCE(top.name, ''), COALESCE(c.last_change, 0),
       seen.seq, COALESCE(r.level, ''), ` + newIn + `,
       EXISTS (SELECT 1 FROM chat_mentions n JOIN chat_messages m ON m.id = n.message_id
                WHERE n.email = $1 AND n.chat_id = x.id AND n.seq > seen.seq AND m.deleted_at IS NULL AND m.author <> $1),
       l.id, l.seq, l.author, l.body, l.created_at, l.files` + fromChats + `
  LEFT JOIN projects up ON up.id = p.parent_id
  LEFT JOIN projects top ON top.id = up.parent_id
  LEFT JOIN LATERAL (
       SELECT m.id, m.seq, m.author, m.body, m.created_at, (SELECT COUNT(*) FROM chat_files f WHERE f.message_id = m.id) AS files
         FROM chat_messages m WHERE m.chat_id = x.id AND m.deleted_at IS NULL ORDER BY m.seq DESC LIMIT 1) l ON TRUE`

// listed is the chats that the list of the person $1 shows: General, those of the
// projects $2 and of any project they read or wrote in where $3, and those they are in
// where $4. The chat of an archived project is read in the project.
const listed = `
WITH x AS (
    SELECT '` + GeneralID + `' AS id
    UNION SELECT id FROM projects WHERE status <> 'archived'
             AND (id = ANY($2) OR $3 AND id IN (SELECT chat_id FROM chat_reads WHERE email = $1))
    UNION SELECT id FROM chats WHERE $4 AND people_key IS NOT NULL AND id IN (` + inDirect + `$1)
             AND (last_seq > 0 OR id IN (SELECT chat_id FROM chat_reads WHERE email = $1 AND level IS NOT NULL)))`

const (
	// The list holds the latest 2000, and then those nobody wrote in by name.
	listSQL   = listed + chatRowSQL + ` ORDER BY l.created_at DESC NULLS LAST, x.id <> '` + GeneralID + `', LOWER(p.name), x.id LIMIT 2000`
	oneSQL    = `WITH x AS (SELECT $2::TEXT AS id)` + chatRowSQL
	theseSQL  = `WITH x AS (SELECT DISTINCT unnest($2::TEXT[]) AS id)` + chatRowSQL
	unreadSQL = listed + `
SELECT COALESCE(SUM(n), 0), COUNT(*) FILTER (WHERE n > 0) FROM (SELECT ` + newIn + ` AS n` + fromChats + `
 WHERE c.last_seq > seen.seq AND COALESCE(r.level, '') <> 'none') new`
)

// reach is the arguments of listed. An administrator opens every project, and
// their list holds those whose team they are on and those they read or wrote in.
func (s *Service) reach(ctx context.Context, c Caller) ([]any, error) {
	projects := c.projects.Projects
	if c.projects.All {
		var err error
		if projects, err = s.cfg.Projects.On(ctx, c.Email); err != nil {
			return nil, fmt.Errorf("reading the projects of a person: %w", err)
		}
	}
	return []any{c.Email, array(projects), c.projects.All, c.Themselves && s.sealed()}, nil
}

// List is the channels of the caller, General and their projects', also where nobody
// wrote yet, and their chats with people: the one somebody wrote in last first.
func (s *Service) List(ctx context.Context, c Caller) ([]Chat, error) {
	args, err := s.reach(ctx, c)
	if err != nil {
		return nil, err
	}
	return s.chats(ctx, c, listSQL, args...)
}

// Unread is what is new to a person over all of their chats but those they silenced.
type Unread struct {
	Messages int `json:"unread"`
	// Chats is how many chats they are in.
	Chats int `json:"chats"`
}

// Unread counts what is new to the caller.
func (s *Service) Unread(ctx context.Context, c Caller) (Unread, error) {
	args, err := s.reach(ctx, c)
	if err != nil {
		return Unread{}, err
	}
	var n Unread
	if err := s.cfg.DB.QueryRowContext(ctx, unreadSQL, args...).Scan(&n.Messages, &n.Chats); err != nil {
		return Unread{}, fmt.Errorf("counting what is new in the chats: %w", err)
	}
	return n, nil
}

// Sender is somebody who wrote to the caller in one chat what they have not read.
type Sender struct {
	From Person `json:"from"`
	// Chat is the chat's id, and Kind and Name are as its list has them.
	Chat string `json:"chat" example:"prj_0d6c1f"`
	Kind string `json:"kind" enums:"general,project,direct"`
	Name string `json:"name" example:"Website"`
	// Messages is how many there are, and At when the newest was written.
	Messages int       `json:"messages"`
	At       time.Time `json:"at"`
}

// Senders is who wrote to the caller, the latest first.
type Senders struct {
	Senders []Sender `json:"senders"`
	// More is set where there are more of them.
	More bool `json:"more"`
}

// maxSenders is how many senders are answered.
const maxSenders = 20

// sendersSQL finds what is addressed to the person $1 of what is new to them: what is
// said between people, what names them, and the replies in threads they wrote in. A
// chat they silenced is left out, as it is where the new messages are counted.
const sendersSQL = listed + `
SELECT x.id, m.author, COUNT(*), MAX(m.created_at)` + fromChats + `
  JOIN chat_messages m ON ` + isNew + `
 WHERE c.last_seq > seen.seq AND COALESCE(r.level, '') <> 'none'
   AND (c.people_key IS NOT NULL
        OR EXISTS (SELECT 1 FROM chat_messages o WHERE o.author = $1 AND (o.id = m.parent_id OR o.parent_id = m.parent_id))
        OR EXISTS (SELECT 1 FROM chat_mentions n WHERE n.message_id = m.id AND n.email = $1))
 GROUP BY x.id, m.author ORDER BY MAX(m.created_at) DESC, x.id, m.author LIMIT $5`

// Senders is who wrote to the caller what they have not read, and where. It holds
// nothing of what was written.
func (s *Service) Senders(ctx context.Context, c Caller) (*Senders, error) {
	args, err := s.reach(ctx, c)
	if err != nil {
		return nil, err
	}
	rows, err := s.cfg.DB.QueryContext(ctx, sendersSQL, append(args, maxSenders+1)...)
	if err != nil {
		return nil, fmt.Errorf("reading who wrote to a person: %w", err)
	}
	out := Senders{Senders: []Sender{}}
	if err := each(rows, func() error {
		var f Sender
		err := scan(rows, &f.Chat, &f.From.Email, &f.Messages, &f.At)
		out.Senders = append(out.Senders, f)
		return err
	}); err != nil || len(out.Senders) == 0 {
		return &out, err
	}
	if len(out.Senders) > maxSenders {
		out.Senders, out.More = out.Senders[:maxSenders], true
	}
	return &out, s.nameSenders(ctx, c, out.Senders)
}

// nameSenders adds what the chats and the people are called.
func (s *Service) nameSenders(ctx context.Context, c Caller, of []Sender) error {
	known, err := rosterWith(ctx, s, of, func(f Sender) string { return f.From.Email })
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(of))
	for _, f := range of {
		ids = append(ids, f.Chat)
	}
	chats, err := s.chats(ctx, c, theseSQL, c.Email, array(ids))
	if err != nil {
		return err
	}
	for i := range of {
		f := &of[i]
		f.From, f.At = personIn(known, f.From.Email), f.At.UTC()
		if at := slices.IndexFunc(chats, func(ch Chat) bool { return ch.ID == f.Chat }); at >= 0 {
			f.Kind, f.Name = chats[at].Kind, chats[at].Name
		}
	}
	return nil
}

// One is a chat, a project's in which nobody wrote yet among them.
func (s *Service) One(ctx context.Context, c Caller, id string) (*Chat, error) {
	o, err := s.open(ctx, c, id)
	if err != nil {
		return nil, err
	}
	out := Chat{ID: o.id, Kind: o.kind(), People: []Person{}, Project: o.project, Level: o.level}
	if o.stored {
		found, err := s.chats(ctx, c, oneSQL, c.Email, id)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			return nil, ErrNotFound
		}
		out = found[0]
	} else {
		s.complete(&out, c, nil)
	}
	if err := s.cfg.DB.QueryRowContext(ctx, toldSQL, c.Email, id).Scan(&out.Told); err != nil {
		return nil, fmt.Errorf("reading what somebody was told of a chat: %w", err)
	}
	if !o.direct() {
		people, err := s.everyoneIn(ctx, o)
		if err != nil {
			return nil, err
		}
		out.PeopleCount = len(people)
	}
	return &out, nil
}

// toldSQL is the place of the newest message that an unread notice is about.
const toldSQL = `SELECT COALESCE(MAX((payload #>> '{chat,seq}')::BIGINT), 0) FROM notifications
	WHERE category = 'chat' AND read_at IS NULL AND recipient = $1 AND payload ->> 'item_id' = $2`

// Reply is where a reply is.
type Reply struct {
	// Thread is the message it answers.
	Thread  string `json:"thread" example:"msg_9f31"`
	Message string `json:"message" example:"msg_a210"`
	Seq     int64  `json:"seq" example:"41"`
}

// repliesSQL stops at 200 replies, the newest.
const repliesSQL = `SELECT m.parent_id, m.id, m.seq FROM chat_messages m JOIN chats c ON c.id = m.chat_id
  LEFT JOIN chat_reads r ON r.chat_id = c.id AND r.email = $1
 WHERE m.chat_id = $2 AND m.parent_id IS NOT NULL AND m.seq > $3 AND ` + reaches + ` ORDER BY m.seq DESC LIMIT 200`

// Replies is the replies for the caller after a place in a chat, the newest first. They
// stand in their threads, so a page that shows the chat leads to them.
func (s *Service) Replies(ctx context.Context, c Caller, chat string, seq int64) ([]Reply, error) {
	if _, err := s.open(ctx, c, chat); err != nil {
		return nil, err
	}
	rows, err := s.cfg.DB.QueryContext(ctx, repliesSQL, c.Email, chat, seq)
	if err != nil {
		return nil, fmt.Errorf("reading the replies for somebody: %w", err)
	}
	out := []Reply{}
	err = each(rows, func() error {
		var r Reply
		err := scan(rows, &r.Thread, &r.Message, &r.Seq)
		out = append(out, r)
		return err
	})
	return out, err
}

// newest is the last message of a chat as it is stored.
type newest struct {
	id, author, body sql.NullString
	seq, files       sql.NullInt64
	at               sql.NullTime
}

// chats runs one of the statements that begin with chatRowSQL.
func (s *Service) chats(ctx context.Context, c Caller, query string, args ...any) ([]Chat, error) {
	known, err := s.roster(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.cfg.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading chats: %w", err)
	}
	out := []Chat{}
	var direct []string
	err = each(rows, func() error {
		var ch Chat
		var ref ProjectRef
		var up, top struct{ id, name string }
		var l newest
		if err := rows.Scan(&ch.ID, &ref.ID, &ref.Name, &ref.Archived, &ref.Key, &ref.Created, &up.id, &up.name, &top.id, &top.name, &ch.Change, &ch.ReadSeq, &ch.Level, &ch.Unread, &ch.Named,
			&l.id, &l.seq, &l.author, &l.body, &l.at, &l.files); err != nil {
			return fmt.Errorf("reading a chat: %w", err)
		}
		switch {
		case ref.ID != "":
			if top.id != "" && c.opensProject(top.id) {
				ref.In = append(ref.In, top.name)
			}
			if up.id != "" && c.opensProject(up.id) {
				ref.Parent, ref.In = up.id, append(ref.In, up.name)
			}
			ch.Kind, ch.Project = KindProject, &ref
		case ch.ID == GeneralID:
			ch.Kind = KindGeneral
		default:
			ch.Kind = KindDirect
			direct = append(direct, ch.ID)
		}
		if l.id.Valid {
			ch.Last = s.lastOf(&ch, l, c, known)
		}
		out = append(out, ch)
		return nil
	})
	if err != nil {
		return nil, err
	}
	people, err := s.peopleOf(ctx, direct)
	if err != nil {
		return nil, err
	}
	for i := range out {
		s.complete(&out[i], c, people[out[i].ID])
	}
	return out, nil
}

// lastOf is the newest message of a chat in one line.
func (s *Service) lastOf(ch *Chat, l newest, c Caller, known *roster.Roster) *Last {
	text := s.text(ch.Kind == KindDirect, ch.ID, l.id.String, l.body.String)
	return &Last{
		Seq: l.seq.Int64, By: personIn(known, l.author.String), Mine: l.author.String == c.Email,
		Text: mdwords.Start(text, lineRunes), At: l.at.Time.UTC().Truncate(time.Microsecond), Files: int(l.files.Int64),
	}
}

// complete adds what follows from who is in a chat and what the caller may do.
func (*Service) complete(ch *Chat, c Caller, people []Person) {
	o := opened{id: ch.ID, project: ch.Project, people: people}
	ch.People = []Person{}
	names := []string{}
	for _, p := range people {
		if p.Email != c.Email {
			ch.People = append(ch.People, p)
			names = append(names, p.Name)
		}
	}
	ch.WhyNot = o.whyNot(c.Email)
	ch.Can.Write = ch.WhyNot == ""
	ch.PeopleCount = len(people)
	ch.Level = levelOr(ch.Level, o.direct())
	if o.direct() {
		ch.Name = strings.Join(names, ", ")
		return
	}
	ch.Name = o.name()
	ch.Can.Moderate = c.leads(ch.ID)
}

// levelOr is how loud a chat is where the person chose nothing: every message of
// one between people, and in a project's those that name them.
func levelOr(level string, direct bool) string {
	switch {
	case level != "":
		return level
	case direct:
		return LevelAll
	}
	return LevelMe
}
