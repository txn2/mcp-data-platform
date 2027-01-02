package chat

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/chat/asker"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"
)

// Draft is a message to send.
type Draft struct {
	// Text is Markdown.
	Text string
	// Files is what Upload answered, or in a project's chat files of Resources that
	// the caller can open.
	Files []string
	// ReplyTo is the message it answers in a thread, "" for none.
	ReplyTo string
	// Key names the message among those its sender writes: sending one again under
	// the same key sends nothing.
	Key string
}

const maxKey = 100

func (d *Draft) check() error {
	d.Text = strings.TrimSpace(d.Text)
	switch {
	case d.Key == "" || len(d.Key) > maxKey:
		return refused(http.StatusBadRequest, "key names the message, in at most 100 characters")
	case d.Text == "" && len(d.Files) == 0:
		return refused(http.StatusBadRequest, "write something or add a file")
	case utf8.RuneCountInString(d.Text) > MaxText:
		return errTooLong
	case len(d.Files) > MaxFiles:
		return refused(http.StatusBadRequest, fmt.Sprintf("a message takes at most %d files", MaxFiles))
	case hasTwice(d.Files):
		return refused(http.StatusBadRequest, "a file is named twice")
	}
	return nil
}

var errTooLong = refused(http.StatusBadRequest, "a message has at most 20,000 characters")

func hasTwice(of []string) bool {
	of = slices.Sorted(slices.Values(of))
	return len(slices.Compact(of)) != len(of)
}

// sending is a message on its way into a chat.
type sending struct {
	c     Caller
	o     *opened
	d     Draft
	id    string
	body  string
	files []File
	// named is who the message names of those who can open the chat.
	named   []string
	notices []notice
}

// Send writes a message. created is false for one that was sent before under the
// same key, which is answered as it is now.
func (s *Service) Send(r *http.Request, c Caller, chat string, d Draft) (m *Message, created bool, err error) {
	ctx := r.Context()
	if err := d.check(); err != nil {
		return nil, false, err
	}
	o, err := s.writable(ctx, c, chat)
	if err != nil {
		return nil, false, err
	}
	// One that was sent before is answered however much was sent since.
	if sent, err := s.sentAs(ctx, s.cfg.DB, c, o.id, d.Key); err != nil || sent != "" {
		return s.again(ctx, c, o, sent, err)
	}
	if !s.rate.Allow(c.Email) {
		return nil, false, errTooFast
	}
	m0 := sending{c: c, o: o, d: d, id: newID("msg_")}
	if err := s.prepare(r, &m0); err != nil {
		return nil, false, err
	}
	sent, err := s.commit(ctx, &m0)
	if err != nil || sent != m0.id {
		return s.again(ctx, c, o, sent, err)
	}
	s.stopsWriting(ctx, o.id, c.Email)
	m, err = s.single(ctx, c, o, sent)
	return m, true, err
}

// stopsWriting ends that somebody writes in the chat: their message is sent. When it
// cannot be told, the others read it for some seconds more.
func (s *Service) stopsWriting(ctx context.Context, chat, email string) {
	w := s.cfg.Writing
	if w == nil || !slices.Contains(w.In(chat), email) {
		return
	}
	if err := w.Stop(ctx, chat, email); err != nil {
		slog.Debug("chat: telling that somebody stopped writing", "error", logsan.SanitizeForLog(err.Error()))
	}
}

var errTooFast = refused(http.StatusTooManyRequests, "that is a lot at once; wait a moment and send it again")

func (s *Service) again(ctx context.Context, c Caller, o *opened, id string, err error) (*Message, bool, error) {
	if err != nil {
		return nil, false, err
	}
	m, err := s.single(ctx, c, o, id)
	return m, false, err
}

// prepare works out what the message holds and who is told, before the chat is
// held for it.
func (s *Service) prepare(r *http.Request, m *sending) (err error) {
	ctx := r.Context()
	if m.d.ReplyTo != "" {
		if m.d.ReplyTo, err = s.answered(ctx, m.o.id, m.d.ReplyTo); err != nil {
			return err
		}
	}
	if err := s.withFiles(r, m); err != nil {
		return err
	}
	if m.body, err = s.stow(m.o.direct(), m.o.id, m.id, m.d.Text); err != nil {
		return err
	}
	if m.named, err = s.namedIn(ctx, m.c, m.o, m.d.Text); err != nil {
		return err
	}
	m.notices, err = s.notices(ctx, m.c, m.o, m.named)
	return err
}

// withFiles finds the files the message names.
func (s *Service) withFiles(r *http.Request, m *sending) (err error) {
	switch {
	case len(m.d.Files) == 0:
		return nil
	case m.o.direct():
		return s.copied(r, m)
	case s.cfg.Library == nil:
		return errNoFiles
	}
	m.files, err = s.cfg.Library.Attach(r, m.o.id, m.d.Files)
	return err
}

const answeredSQL = `SELECT COALESCE(parent_id, id), deleted_at IS NOT NULL FROM chat_messages WHERE chat_id = $1 AND id = $2`

// answered is the message a reply belongs to: the one it names, or the one that
// this answers itself.
func (s *Service) answered(ctx context.Context, chat, id string) (string, error) {
	var top string
	var gone bool
	err := s.cfg.DB.QueryRowContext(ctx, answeredSQL, chat, id).Scan(&top, &gone)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errNoMessage
	}
	if err != nil {
		return "", fmt.Errorf("reading what is answered: %w", err)
	}
	if gone {
		return "", refused(http.StatusConflict, "the message you answer was deleted")
	}
	return top, nil
}

// namedIn is whom a text names of those who can open the chat, without its writer.
func (s *Service) namedIn(ctx context.Context, c Caller, o *opened, text string) ([]string, error) {
	var out []string
	for _, email := range mention.Emails(mention.Scan(text)) {
		if email == c.Email {
			continue
		}
		in := slices.ContainsFunc(o.people, func(p Person) bool { return p.Email == email && !p.Left })
		if !o.direct() {
			var err error
			if in, err = s.cfg.Projects.Opens(ctx, email, o.id); err != nil {
				return nil, fmt.Errorf("reading who a message names: %w", err)
			}
		}
		if in {
			out = append(out, email)
		}
	}
	return out, nil
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// sentAs is the message its author sent under key, "" for none.
func (*Service) sentAs(ctx context.Context, db querier, c Caller, chat, key string) (id string, err error) {
	err = db.QueryRowContext(ctx, `SELECT id FROM chat_messages WHERE chat_id = $1 AND author = $2 AND client_key = $3`, chat, c.Email, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading whether a message was sent: %w", err)
	}
	return id, nil
}

const (
	beginChatSQL  = `INSERT INTO chats (id, project_id, created_by) VALUES ($1, $1, $2) ON CONFLICT (id) DO NOTHING`
	holdChatSQL   = `SELECT last_seq, last_change FROM chats WHERE id = $1 FOR UPDATE`
	changeChatSQL = `UPDATE chats SET last_seq = $2, last_change = $3 WHERE id = $1`
	insertSQL     = `INSERT INTO chat_messages (id, chat_id, seq, change, parent_id, author, sent_with, goes_on, body, client_key)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10)`
	wroteSQL = `INSERT INTO chat_reads (chat_id, email) VALUES ($1, $2) ON CONFLICT DO NOTHING`
	bumpSQL  = `UPDATE chat_messages SET change = $3 WHERE chat_id = $1 AND id = $2`
	nameSQL  = `INSERT INTO chat_mentions (message_id, chat_id, seq, email) SELECT $1, $2, $3, unnest($4::TEXT[]) ON CONFLICT DO NOTHING`
	// pausedSQL is whether the last messages of a chat, as many as $2, are all of
	// assistants that nobody told to go on.
	pausedSQL = `SELECT COUNT(*) >= $2 FROM (
		SELECT 1 FROM chat_messages
		 WHERE chat_id = $1 AND seq > COALESCE((SELECT MAX(seq) FROM chat_messages WHERE chat_id = $1 AND (sent_with = '' OR goes_on)), 0)
		   AND sent_with <> '` + asker.AProgram + `' LIMIT $2) a`
)

// held is a chat that one writer at a time changes, in their transaction.
type held struct {
	*sql.Tx
	chat        string
	seq, change int64
}

// hold runs change while nobody else writes in the chat.
func (s *Service) hold(ctx context.Context, c Caller, o *opened, change func(h *held) error) error {
	tx, err := s.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("changing a chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	h := held{Tx: tx, chat: o.id}
	if !o.stored {
		if err := h.exec(ctx, beginChatSQL, o.id, c.Email); err != nil {
			return err
		}
	}
	if err := tx.QueryRowContext(ctx, holdChatSQL, o.id).Scan(&h.seq, &h.change); err != nil {
		return notThere(err)
	}
	was := h
	if err := change(&h); err != nil {
		return err
	}
	if h.seq != was.seq || h.change != was.change {
		if err := h.exec(ctx, changeChatSQL, o.id, h.seq, h.change); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("changing a chat: %w", err)
	}
	return nil
}

func (h *held) exec(ctx context.Context, query string, args ...any) error {
	if _, err := h.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("changing a chat: %w", err)
	}
	return nil
}

// commit writes the message, and answers the id of the one there is under its key.
func (s *Service) commit(ctx context.Context, m *sending) (id string, err error) {
	id = m.id
	err = s.hold(ctx, m.c, m.o, func(h *held) error {
		sent, err := s.sentAs(ctx, h, m.c, h.chat, m.d.Key)
		if err != nil || sent != "" {
			id = sent
			return err
		}
		if err := h.paused(ctx, m.c); err != nil {
			return err
		}
		h.seq++
		h.change++
		return h.insert(ctx, m)
	})
	return id, err
}

// paused refuses an assistant where only assistants wrote for a while.
func (h *held) paused(ctx context.Context, c Caller) error {
	if !c.Assistant() || c.GoesOn {
		return nil
	}
	var paused bool
	if err := h.QueryRowContext(ctx, pausedSQL, h.chat, PauseAfter).Scan(&paused); err != nil {
		return fmt.Errorf("reading who wrote last in a chat: %w", err)
	}
	if !paused {
		return nil
	}
	return refused(http.StatusConflict, fmt.Sprintf("the last %d messages of this chat are all of assistants, so it waits for a person. Tell the person you work for, and send the message with go_on once they said to go on", PauseAfter))
}

func (h *held) insert(ctx context.Context, m *sending) error {
	if err := h.exec(ctx, insertSQL, m.id, h.chat, h.seq, h.change, m.d.ReplyTo, m.c.Email, m.c.With, m.c.GoesOn, m.body, m.d.Key); err != nil {
		return err
	}
	if m.d.ReplyTo != "" {
		if err := h.exec(ctx, bumpSQL, h.chat, m.d.ReplyTo, h.change); err != nil {
			return err
		}
	}
	if err := h.attach(ctx, m); err != nil {
		return err
	}
	if len(m.named) > 0 {
		if err := h.exec(ctx, nameSQL, m.id, h.chat, h.seq, pq.Array(m.named)); err != nil {
			return err
		}
	}
	if err := h.exec(ctx, wroteSQL, h.chat, m.c.Email); err != nil {
		return err
	}
	return h.tell(ctx, m.notices, m.id)
}

// writtenSQL is a message that is to be changed, held with its chat.
const writtenSQL = `
SELECT author, seq, COALESCE(parent_id, ''), deleted_at IS NOT NULL, EXISTS (SELECT 1 FROM chat_files f WHERE f.message_id = m.id)
  FROM chat_messages m WHERE chat_id = $1 AND id = $2`

// written is what a change reads of its message.
type written struct {
	id, author, parent string
	seq                int64
	deleted, files     bool
}

func (h *held) written(ctx context.Context, id string) (w written, err error) {
	w.id = id
	err = h.QueryRowContext(ctx, writtenSQL, h.chat, id).Scan(&w.author, &w.seq, &w.parent, &w.deleted, &w.files)
	if errors.Is(err, sql.ErrNoRows) {
		return w, errNoMessage
	}
	if err != nil {
		return w, fmt.Errorf("reading a message of a chat: %w", err)
	}
	return w, nil
}

const (
	// editSQL says what rewrote a message where its author did not do it themselves.
	editSQL = `UPDATE chat_messages SET body = $3, edited_at = NOW(), change = $4, sent_with = COALESCE(NULLIF($5, ''), sent_with) WHERE chat_id = $1 AND id = $2`
	// unnameSQL keeps those a changed text still names.
	unnameSQL = `DELETE FROM chat_mentions WHERE message_id = $1 AND NOT (email = ANY($2))`
	namedSQL  = `SELECT COALESCE(array_agg(email), '{}') FROM chat_mentions WHERE message_id = $1`
)

// paced is a chat the caller may write in, unless they do it too fast.
func (s *Service) paced(ctx context.Context, c Caller, chat string) (*opened, error) {
	o, err := s.writable(ctx, c, chat)
	if err == nil && !s.rate.Allow(c.Email) {
		return nil, errTooFast
	}
	return o, err
}

// Edit replaces the text of a message its caller wrote. The text it had is not kept.
func (s *Service) Edit(ctx context.Context, c Caller, chat, id, text string) (*Message, error) {
	if text = strings.TrimSpace(text); utf8.RuneCountInString(text) > MaxText {
		return nil, errTooLong
	}
	o, err := s.paced(ctx, c, chat)
	if err != nil {
		return nil, err
	}
	body, err := s.stow(o.direct(), chat, id, text)
	if err != nil {
		return nil, err
	}
	named, err := s.namedIn(ctx, c, o, text)
	if err != nil {
		return nil, err
	}
	notices, err := s.notices(ctx, c, o, named)
	if err != nil {
		return nil, err
	}
	err = s.hold(ctx, c, o, func(h *held) error {
		w, err := h.written(ctx, id)
		if err != nil {
			return err
		}
		if err := w.changes(c, text); err != nil {
			return err
		}
		h.change++
		if err := h.exec(ctx, editSQL, chat, id, body, h.change, c.With); err != nil {
			return err
		}
		return h.rename(ctx, w, named, notices)
	})
	if err != nil {
		return nil, err
	}
	return s.single(ctx, c, o, id)
}

// changes reports whether the message may get the text, and why not.
func (w written) changes(c Caller, text string) error {
	switch {
	case w.author != c.Email:
		return refused(http.StatusForbidden, "only who wrote a message can change it")
	case w.deleted:
		return errWasDeleted
	case text == "" && !w.files:
		return refused(http.StatusBadRequest, "a message needs a text; delete it instead")
	}
	return nil
}

var errWasDeleted = refused(http.StatusConflict, "this message was deleted")

// rename has the changed message name those that its text names now, and tells the
// ones it did not name before.
func (h *held) rename(ctx context.Context, w written, named []string, notices []notice) error {
	var before pq.StringArray
	if err := h.QueryRowContext(ctx, namedSQL, w.id).Scan(&before); err != nil {
		return fmt.Errorf("reading whom a message named: %w", err)
	}
	if err := h.exec(ctx, unnameSQL, w.id, pq.Array(named)); err != nil {
		return err
	}
	if err := h.exec(ctx, nameSQL, w.id, h.chat, w.seq, pq.Array(named)); err != nil {
		return err
	}
	notices = slices.DeleteFunc(notices, func(n notice) bool { return !n.named || slices.Contains(before, n.to) })
	return h.tell(ctx, notices, w.id)
}

const (
	deleteSQL = `UPDATE chat_messages SET deleted_at = NOW(), deleted_by = $3, change = $4 WHERE chat_id = $1 AND id = $2`
	forgetSQL = `DELETE FROM chat_mentions WHERE message_id = $1`
)

// Delete deletes a message: its author, or in a project's chat a Lead. Its text and
// its files are erased when the Trash period is over (sweep.go).
func (s *Service) Delete(ctx context.Context, c Caller, chat, id string) error {
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return err
	}
	return s.hold(ctx, c, o, func(h *held) error {
		w, err := h.written(ctx, id)
		switch {
		case err != nil:
			return err
		case w.author != c.Email && (o.direct() || !c.leads(chat)):
			return refused(http.StatusForbidden, "only who wrote a message can delete it, and in a project's chat a Lead of the project")
		case w.deleted:
			return nil
		}
		return h.delete(ctx, w, c.Email)
	})
}

func (h *held) delete(ctx context.Context, w written, by string) error {
	h.change++
	if err := h.exec(ctx, deleteSQL, h.chat, w.id, by, h.change); err != nil {
		return err
	}
	if w.parent != "" {
		if err := h.exec(ctx, bumpSQL, h.chat, w.parent, h.change); err != nil {
			return err
		}
	}
	if err := h.exec(ctx, forgetSQL, w.id); err != nil {
		return err
	}
	return h.untell(ctx, w)
}

// reactions are the reactions there are, as under comments.
var reactions = []string{"thumbs_up", "celebrate", "heart", "smile", "eyes", "thanks"}

const (
	giveReactionSQL = `INSERT INTO chat_reactions (message_id, email, reaction) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
	takeReactionSQL = `DELETE FROM chat_reactions WHERE message_id = $1 AND email = $2 AND reaction = $3`
)

// Give is a reaction to give, or to take back where On is not set.
type Give struct {
	Reaction string
	On       bool
}

// React gives a message the caller's reaction or takes it back.
func (s *Service) React(ctx context.Context, c Caller, chat, id string, give Give) ([]Reaction, error) {
	if !slices.Contains(reactions, give.Reaction) {
		return nil, refused(http.StatusBadRequest, "reaction is one of "+strings.Join(reactions, ", "))
	}
	o, err := s.paced(ctx, c, chat)
	if err != nil {
		return nil, err
	}
	query := takeReactionSQL
	if give.On {
		query = giveReactionSQL
	}
	err = s.hold(ctx, c, o, func(h *held) error {
		w, err := h.written(ctx, id)
		if err != nil {
			return err
		}
		if w.deleted {
			return errWasDeleted
		}
		done, err := h.ExecContext(ctx, query, id, c.Email, give.Reaction)
		if err != nil {
			return fmt.Errorf("reacting in a chat: %w", err)
		}
		n, err := done.RowsAffected()
		if err != nil {
			return fmt.Errorf("reacting in a chat: %w", err)
		}
		if n == 0 {
			return nil
		}
		h.change++
		return h.exec(ctx, bumpSQL, chat, id, h.change)
	})
	if err != nil {
		return nil, err
	}
	all, err := s.reactionsOf(ctx, []string{id})
	return append([]Reaction{}, all[id]...), err
}

const (
	readSQL = `INSERT INTO chat_reads (chat_id, email, read_seq) VALUES ($1, $2, $3)
		ON CONFLICT (chat_id, email) DO UPDATE SET read_seq = EXCLUDED.read_seq`
	levelSQL = `INSERT INTO chat_reads (chat_id, email, level) VALUES ($1, $2, $3)
		ON CONFLICT (chat_id, email) DO UPDATE SET level = EXCLUDED.level`
)

// Read says up to where the caller read a chat. A lower place makes the later
// messages new again.
func (s *Service) Read(ctx context.Context, c Caller, chat string, seq int64) error {
	o, err := s.open(ctx, c, chat)
	if err != nil || !o.stored {
		return err
	}
	seq = min(max(seq, 0), o.seq)
	if _, err := s.cfg.DB.ExecContext(ctx, readSQL, chat, c.Email, seq); err != nil {
		return fmt.Errorf("keeping up to where a chat was read: %w", err)
	}
	return s.readNotices(ctx, c.Email, chat, seq)
}

// SetLevel says how loud a chat is for the caller.
func (s *Service) SetLevel(ctx context.Context, c Caller, chat, level string) error {
	if !slices.Contains([]string{LevelAll, LevelMe, LevelNone}, level) {
		return refused(http.StatusBadRequest, "level is all, me or none")
	}
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return err
	}
	return s.hold(ctx, c, o, func(h *held) error { return h.exec(ctx, levelSQL, chat, c.Email, level) })
}
