package chat

import (
	"context"
	"database/sql"
	"fmt"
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
const isNew = `m.chat_id = c.id AND m.seq > COALESCE(r.read_seq, 0) AND ` + reaches

// newIn counts what is new to the person $1 in the chat c, up to a thousand.
const newIn = `(SELECT COUNT(*) FROM (SELECT 1 FROM chat_messages m WHERE ` + isNew + ` LIMIT 1000) n)`

const fromChats = `
  FROM chats c
  LEFT JOIN projects p ON p.id = c.project_id
  LEFT JOIN chat_reads r ON r.chat_id = c.id AND r.email = $1`

const chatRowSQL = `
SELECT c.id, COALESCE(c.project_id, ''), COALESCE(p.name, ''), COALESCE(p.status, '') = 'archived', c.last_change,
       COALESCE(r.read_seq, 0), COALESCE(r.level, ''), ` + newIn + `,
       EXISTS (SELECT 1 FROM chat_mentions n JOIN chat_messages m ON m.id = n.message_id
                WHERE n.email = $1 AND n.chat_id = c.id AND n.seq > COALESCE(r.read_seq, 0) AND m.deleted_at IS NULL AND m.author <> $1),
       l.id, l.seq, l.author, l.body, l.created_at, l.files` + fromChats + `
  LEFT JOIN LATERAL (
       SELECT m.id, m.seq, m.author, m.body, m.created_at, (SELECT COUNT(*) FROM chat_files f WHERE f.message_id = m.id) AS files
         FROM chat_messages m WHERE m.chat_id = c.id AND m.deleted_at IS NULL ORDER BY m.seq DESC LIMIT 1) l ON TRUE`

// listedChats is the chats that the list of the person $1 shows: of the projects $2,
// of any project they read or wrote in where $3, and those they are in where $4.
const listedChats = `
 WHERE (c.project_id = ANY($2) OR ($3 AND c.project_id IS NOT NULL AND r.chat_id IS NOT NULL)
        OR ($4 AND c.people_key IS NOT NULL AND c.id IN (` + inDirect + `$1)))`

const (
	// The list holds the latest 500.
	listSQL = chatRowSQL + listedChats + `
   AND (c.last_seq > 0 OR r.level IS NOT NULL)
 ORDER BY COALESCE(l.created_at, c.created_at) DESC, c.id LIMIT 500`
	oneSQL    = chatRowSQL + ` WHERE c.id = $2`
	unreadSQL = `SELECT COALESCE(SUM(n), 0), COUNT(*) FILTER (WHERE n > 0) FROM (SELECT ` + newIn + ` AS n` + fromChats + listedChats + `
   AND c.last_seq > COALESCE(r.read_seq, 0) AND COALESCE(r.level, '') <> 'none') new`
)

// reach is the arguments of listedChats. An administrator opens every project, and
// their list holds those whose team they are on and those they read or wrote in.
func (s *Service) reach(ctx context.Context, c Caller) ([]any, error) {
	projects := c.projects.Projects
	if c.projects.All {
		var err error
		if projects, err = s.cfg.Projects.On(ctx, c.Email); err != nil {
			return nil, fmt.Errorf("reading the projects of a person: %w", err)
		}
	}
	return []any{c.Email, array(projects), c.projects.All, c.direct && s.sealed()}, nil
}

// List is the chats of the caller that anybody wrote in, the latest first, and those
// they chose a loudness for.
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
		people, err := s.inProject(ctx, o.id)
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
		var l newest
		if err := rows.Scan(&ch.ID, &ref.ID, &ref.Name, &ref.Archived, &ch.Change, &ch.ReadSeq, &ch.Level, &ch.Unread, &ch.Named,
			&l.id, &l.seq, &l.author, &l.body, &l.at, &l.files); err != nil {
			return fmt.Errorf("reading a chat: %w", err)
		}
		if ref.ID != "" {
			ch.Kind, ch.Project = KindProject, &ref
		} else {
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
	ch.Name = ch.Project.Name
	ch.Can.Moderate = c.leads(ch.Project.ID)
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
