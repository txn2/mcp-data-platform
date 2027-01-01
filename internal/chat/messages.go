package chat

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
)

const (
	// pageSize and maxPage are how many messages are read at once.
	pageSize = 50
	maxPage  = 100
	// maxReplies is how many replies a thread shows, the latest.
	maxReplies = 500
	// maxChanges is how many changes are read at once. Who has missed more reads the
	// chat again.
	maxChanges = 200
)

// Place is which messages of a chat are read. The zero value is the latest.
type Place struct {
	// Before and After are a message's seq, 0 for none.
	Before, After int64
	// Around is a message's id.
	Around string
	Limit  int
}

// Page is some of a chat's messages, the oldest first, without the replies.
type Page struct {
	Messages []Message `json:"messages"`
	// Earlier and Later are set where there are more on that side.
	Earlier bool `json:"earlier"`
	Later   bool `json:"later"`
	// Change is the newest change of the chat when they were read.
	Change int64 `json:"change"`
}

// Conversation is a message with its replies.
type Conversation struct {
	Message Message   `json:"message"`
	Replies []Message `json:"replies"`
}

// Changes is the messages that changed.
type Changes struct {
	Messages []Message `json:"messages"`
	// Again is set where too much changed: the chat is to be read again.
	Again bool `json:"again"`
	// Change is the newest change among them.
	Change int64 `json:"change"`
}

// stored is a message as its row has it.
type stored struct {
	id, parent, author, with, body, key, deletedBy string
	seq, change                                    int64
	at                                             time.Time
	edited, deleted                                sql.NullTime
}

const messageSQL = `
SELECT m.id, COALESCE(m.parent_id, ''), m.author, m.sent_with, m.body, m.client_key, m.deleted_by, m.seq, m.change, m.created_at, m.edited_at, m.deleted_at
  FROM chat_messages m
 WHERE m.chat_id = $1`

func (m *stored) into() []any {
	return []any{&m.id, &m.parent, &m.author, &m.with, &m.body, &m.key, &m.deletedBy, &m.seq, &m.change, &m.at, &m.edited, &m.deleted}
}

const (
	latestSQL = messageSQL + ` AND m.parent_id IS NULL ORDER BY m.seq DESC LIMIT $2`
	beforeSQL = messageSQL + ` AND m.parent_id IS NULL AND m.seq < $3 ORDER BY m.seq DESC LIMIT $2`
	afterSQL  = messageSQL + ` AND m.parent_id IS NULL AND m.seq > $3 ORDER BY m.seq LIMIT $2`
	threadSQL = messageSQL + ` AND m.parent_id = $3 ORDER BY m.seq DESC LIMIT $2`
	sinceSQL  = messageSQL + ` AND m.change > $3 ORDER BY m.change LIMIT $2`
	byIDsSQL  = messageSQL + ` AND m.id = ANY($2)`
)

func (s *Service) rows(ctx context.Context, query string, args ...any) ([]stored, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading the messages of a chat: %w", err)
	}
	var out []stored
	err = each(rows, func() error {
		var m stored
		err := scan(rows, m.into()...)
		out = append(out, m)
		return err
	})
	return out, err
}

// Messages is a page of a chat.
func (s *Service) Messages(ctx context.Context, c Caller, chat string, at Place) (*Page, error) {
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return nil, err
	}
	n := pageSize
	if at.Limit > 0 {
		n = min(at.Limit, maxPage)
	}
	page := Page{Change: o.change}
	var rows []stored
	switch {
	case at.Around != "":
		rows, err = s.around(ctx, chat, at.Around, n, &page)
	case at.After > 0:
		rows, err = s.rows(ctx, afterSQL, chat, n+1, at.After)
		rows, page.Later = upTo(rows, n)
		page.Earlier = true
	case at.Before > 0:
		rows, err = s.rows(ctx, beforeSQL, chat, n+1, at.Before)
		rows, page.Earlier = upTo(rows, n)
		slices.Reverse(rows)
		page.Later = true
	default:
		rows, err = s.rows(ctx, latestSQL, chat, n+1)
		rows, page.Earlier = upTo(rows, n)
		slices.Reverse(rows)
	}
	if err != nil {
		return nil, err
	}
	page.Messages, err = s.fill(ctx, c, o, rows)
	return &page, err
}

// upTo is the first n of rows, and whether there were more.
func upTo(rows []stored, n int) ([]stored, bool) {
	if len(rows) > n {
		return rows[:n], true
	}
	return rows, false
}

// errNoMessage answers a message that is not in the chat.
var errNoMessage = refused(http.StatusNotFound, "there is no such message in this chat")

const topOfSQL = `SELECT COALESCE(p.seq, m.seq) FROM chat_messages m LEFT JOIN chat_messages p ON p.id = m.parent_id WHERE m.chat_id = $1 AND m.id = $2`

// around is a page with the message in its middle, or the one it answers.
func (s *Service) around(ctx context.Context, chat, id string, n int, page *Page) ([]stored, error) {
	var seq int64
	err := s.cfg.DB.QueryRowContext(ctx, topOfSQL, chat, id).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoMessage
	}
	if err != nil {
		return nil, fmt.Errorf("finding a message of a chat: %w", err)
	}
	half := n/2 + 1
	earlier, err := s.rows(ctx, beforeSQL, chat, half+1, seq+1)
	if err != nil {
		return nil, err
	}
	later, err := s.rows(ctx, afterSQL, chat, half+1, seq)
	if err != nil {
		return nil, err
	}
	earlier, page.Earlier = upTo(earlier, half)
	later, page.Later = upTo(later, half)
	slices.Reverse(earlier)
	return append(earlier, later...), nil
}

// Thread is a message of a chat with the replies to it.
func (s *Service) Thread(ctx context.Context, c Caller, chat, message string) (*Conversation, error) {
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return nil, err
	}
	top, err := s.rows(ctx, byIDsSQL, chat, pq.Array([]string{message}))
	if err != nil {
		return nil, err
	}
	if len(top) == 0 || top[0].parent != "" {
		return nil, errNoMessage
	}
	replies, err := s.rows(ctx, threadSQL, chat, maxReplies, message)
	if err != nil {
		return nil, err
	}
	slices.Reverse(replies)
	all, err := s.fill(ctx, c, o, append(top, replies...))
	if err != nil {
		return nil, err
	}
	return &Conversation{Message: all[0], Replies: all[1:]}, nil
}

// Since is what changed in a chat after the change that is named.
func (s *Service) Since(ctx context.Context, c Caller, chat string, change int64) (*Changes, error) {
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx, sinceSQL, chat, maxChanges+1, change)
	if err != nil {
		return nil, err
	}
	if len(rows) > maxChanges {
		return &Changes{Messages: []Message{}, Again: true, Change: o.change}, nil
	}
	out := Changes{Change: change}
	for _, m := range rows {
		out.Change = max(out.Change, m.change)
	}
	out.Messages, err = s.fill(ctx, c, o, rows)
	return &out, err
}

// single is a message of a chat its caller opened.
func (s *Service) single(ctx context.Context, c Caller, o *opened, id string) (*Message, error) {
	rows, err := s.rows(ctx, byIDsSQL, o.id, pq.Array([]string{id}))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errNoMessage
	}
	out, err := s.fill(ctx, c, o, rows)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// fill is rows as the caller reads them: with their text, files, reactions and how
// much was answered.
func (s *Service) fill(ctx context.Context, c Caller, o *opened, rows []stored) ([]Message, error) {
	out := make([]Message, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	known, err := s.roster(ctx)
	if err != nil {
		return nil, err
	}
	var all, shown []string
	for i := range rows {
		m := s.message(c, o, known, &rows[i])
		all, out = append(all, m.ID), append(out, m)
		if m.Deleted == nil {
			shown = append(shown, m.ID)
		}
	}
	// A reply has no thread, so asking for the threads of all of them is right.
	answered, err := s.threadsOf(ctx, known, all)
	if err != nil {
		return nil, err
	}
	files, err := s.filesOf(ctx, o, shown)
	if err != nil {
		return nil, err
	}
	reactions, err := s.reactionsOf(ctx, shown)
	for i := range out {
		m := &out[i]
		m.Files = append(m.Files, files[m.ID]...)
		m.Reactions = append(m.Reactions, reactions[m.ID]...)
		m.Thread = answered[m.ID]
	}
	return out, err
}

// message is a row without what other tables hold.
func (s *Service) message(c Caller, o *opened, known *roster.Roster, row *stored) Message {
	m := Message{
		ID: row.id, Seq: row.seq, Chat: o.id, By: personIn(known, row.author), Mine: row.author == c.Email, SentWith: row.with,
		Files: []File{}, Reactions: []Reaction{}, At: row.at.UTC(), ReplyTo: row.parent, Change: row.change,
	}
	if m.Mine {
		m.Key = row.key
	}
	if row.deleted.Valid {
		m.Deleted = &Deleted{At: row.deleted.Time.UTC(), By: personIn(known, row.deletedBy)}
		return m
	}
	if row.edited.Valid {
		at := row.edited.Time.UTC()
		m.EditedAt = &at
	}
	m.Text = s.text(o.direct(), o.id, row.id, row.body)
	return m
}

const reactionsSQL = `
SELECT message_id, reaction, array_agg(email ORDER BY created_at, email)
  FROM chat_reactions WHERE message_id = ANY($1)
 GROUP BY message_id, reaction ORDER BY message_id, MIN(created_at), reaction`

func (s *Service) reactionsOf(ctx context.Context, ids []string) (map[string][]Reaction, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, reactionsSQL, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the reactions of a chat: %w", err)
	}
	out := map[string][]Reaction{}
	return out, each(rows, func() error {
		var id string
		var r Reaction
		if err := rows.Scan(&id, &r.Reaction, (*pq.StringArray)(&r.By)); err != nil {
			return fmt.Errorf("reading a reaction of a chat: %w", err)
		}
		out[id] = append(out[id], r)
		return nil
	})
}

const threadsSQL = `
SELECT parent_id, COUNT(*), MAX(created_at), MAX(seq), array_agg(DISTINCT author)
  FROM chat_messages WHERE parent_id = ANY($1) AND deleted_at IS NULL GROUP BY parent_id`

// threadPeople is how many of those who wrote in a thread are named.
const threadPeople = 3

func (s *Service) threadsOf(ctx context.Context, known *roster.Roster, ids []string) (map[string]*Thread, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, threadsSQL, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the threads of a chat: %w", err)
	}
	out := map[string]*Thread{}
	return out, each(rows, func() error {
		var id string
		var t Thread
		var wrote pq.StringArray
		if err := rows.Scan(&id, &t.Count, &t.LastAt, &t.LastSeq, &wrote); err != nil {
			return fmt.Errorf("reading a thread of a chat: %w", err)
		}
		t.LastAt = t.LastAt.UTC()
		for _, email := range wrote[:min(len(wrote), threadPeople)] {
			t.People = append(t.People, personIn(known, email))
		}
		out[id] = &t
		return nil
	})
}

// An assistant waits for the next message (#3605). One request waits a few seconds
// and says only that there is one. The message is read by a request after it, which
// is judged anew: who was taken out of a chat meanwhile reads nothing of it.

// MaxWait is how long one request waits.
const MaxWait = 5 * time.Second

// lookEvery is how often a request that waits looks.
var lookEvery = 500 * time.Millisecond

// News is what others said in a chat after a place in it, replies included, the
// oldest first.
type News struct {
	Messages []Message `json:"messages"`
	// More is set where there are more after the last of them.
	More bool `json:"more"`
	// Seq is the place to ask from the next time.
	Seq int64 `json:"seq"`
}

// Waited is how a wait ended.
type Waited struct {
	// New is set where somebody else said something after the place.
	New bool `json:"new"`
}

const (
	newsSQL  = messageSQL + ` AND m.seq > $3 AND m.author <> $4 AND m.deleted_at IS NULL ORDER BY m.seq LIMIT $2`
	isNewSQL = `SELECT EXISTS (SELECT 1 FROM chat_messages m WHERE m.chat_id = $1 AND m.seq > $2 AND m.author <> $3 AND m.deleted_at IS NULL)`
)

// New is what others said in a chat after the message at seq.
func (s *Service) New(ctx context.Context, c Caller, chat string, seq int64) (*News, error) {
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx, newsSQL, chat, pageSize+1, seq, c.Email)
	if err != nil {
		return nil, err
	}
	var out News
	rows, out.More = upTo(rows, pageSize)
	out.Seq = readOnFrom(max(seq, o.seq), rows, out.More)
	out.Messages, err = s.fill(ctx, c, o, rows)
	return &out, err
}

// readOnFrom is the place after rows, where end was the newest before they were read.
// One that came between is among them, and is not answered again.
func readOnFrom(end int64, rows []stored, more bool) int64 {
	if len(rows) == 0 {
		return end
	}
	last := rows[len(rows)-1].seq
	if more {
		return last
	}
	return max(end, last)
}

var errWaitsAlone = refused(http.StatusBadRequest, "only manage_chat waits for a message; a page is told of one by the stream of live updates")

// Wait waits until somebody else says something in a chat after the message at seq,
// at most for d.
func (s *Service) Wait(ctx context.Context, c Caller, chat string, seq int64, d time.Duration) (Waited, error) {
	if !c.assistant() {
		return Waited{}, errWaitsAlone
	}
	if _, err := s.open(ctx, c, chat); err != nil {
		return Waited{}, err
	}
	end := time.Now().Add(min(d, MaxWait))
	isNew, err := s.isNew(ctx, chat, seq, c.Email)
	for left := time.Until(end); err == nil && !isNew && left > 0 && bgloop.Sleep(ctx, min(lookEvery, left)); left = time.Until(end) {
		isNew, err = s.isNew(ctx, chat, seq, c.Email)
	}
	return Waited{New: isNew}, err
}

func (s *Service) isNew(ctx context.Context, chat string, seq int64, me string) (bool, error) {
	var is bool
	if err := s.cfg.DB.QueryRowContext(ctx, isNewSQL, chat, seq, me).Scan(&is); err != nil {
		return false, fmt.Errorf("waiting for a message of a chat: %w", err)
	}
	return is, nil
}
