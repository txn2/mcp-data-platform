package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const (
	// shownAfter is how long a notice waits before the Inbox shows it. A page that
	// has the chat open reads the message before that, and nobody is told.
	shownAfter = 3 * time.Second
	// emailedAfter is how long a message stays unread before an email says so, once.
	emailedAfter = 15 * time.Minute
)

// notice is what one person is told of a message. It says who wrote and where, and
// not what.
type notice struct {
	to    string
	named bool
	notification.Notification
}

// louderSQL is who wants to hear of every message of a project's chat.
const louderSQL = `SELECT email FROM chat_reads WHERE chat_id = $1 AND level = 'all' AND email <> $2 ORDER BY email LIMIT 200`

const levelsSQL = `SELECT email, COALESCE(level, '') FROM chat_reads WHERE chat_id = $1 AND email = ANY($2)`

// notices is who is told of a message of the caller, and how each is told. It is
// worked out before the chat is held, as it asks for more connections.
func (s *Service) notices(ctx context.Context, c Caller, o *opened, named []string) ([]notice, error) {
	people, err := s.audience(ctx, c, o, named)
	if err != nil || len(people) == 0 {
		return nil, err
	}
	levels, err := s.levels(ctx, o.id, people)
	if err != nil {
		return nil, err
	}
	var out []notice
	for _, email := range people {
		level, isNamed := levelOr(levels[email], o.direct()), slices.Contains(named, email)
		if level == LevelNone || level == LevelMe && !isNamed {
			continue
		}
		n, tell, err := s.cfg.Notify.Prepare(ctx, email, notification.CategoryChat, s.payload(c, o, isNamed))
		if err != nil {
			return nil, fmt.Errorf("preparing a notice of a chat: %w", err)
		}
		if tell {
			out = append(out, notice{to: email, named: isNamed, Notification: n})
		}
	}
	return out, nil
}

// audience is who could be told: those named, the others of a chat between people,
// and whoever asked for every message of a project's chat and still opens it.
func (s *Service) audience(ctx context.Context, c Caller, o *opened, named []string) ([]string, error) {
	people := slices.Clone(named)
	if o.direct() {
		for _, p := range o.people {
			if p.Email != c.Email && !p.Left && !slices.Contains(people, p.Email) {
				people = append(people, p.Email)
			}
		}
		return people, nil
	}
	return s.withLouder(ctx, o.id, c.Email, people)
}

// withLouder adds to people whoever asked for every message and still opens the chat.
func (s *Service) withLouder(ctx context.Context, chat, sender string, people []string) ([]string, error) {
	loud, err := s.louder(ctx, chat, sender)
	if err != nil {
		return nil, err
	}
	for _, email := range loud {
		if slices.Contains(people, email) {
			continue
		}
		opens, err := s.cfg.Projects.Opens(ctx, email, chat)
		if err != nil {
			return nil, fmt.Errorf("reading who hears every message: %w", err)
		}
		if opens {
			people = append(people, email)
		}
	}
	return people, nil
}

// louder is who asked for every message of a project's chat, without the sender.
func (s *Service) louder(ctx context.Context, chat, but string) (out []string, err error) {
	rows, err := s.cfg.DB.QueryContext(ctx, louderSQL, chat, but)
	if err != nil {
		return nil, fmt.Errorf("reading who hears every message: %w", err)
	}
	err = each(rows, func() error {
		var email string
		err := scan(rows, &email)
		out = append(out, email)
		return err
	})
	return out, err
}

func (s *Service) levels(ctx context.Context, chat string, people []string) (map[string]string, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, levelsSQL, chat, pq.Array(people))
	if err != nil {
		return nil, fmt.Errorf("reading how loud a chat is: %w", err)
	}
	out := map[string]string{}
	return out, each(rows, func() error {
		var email, level string
		err := scan(rows, &email, &level)
		out[email] = level
		return err
	})
}

func (s *Service) payload(c Caller, o *opened, named bool) notification.Payload {
	p := notification.Payload{
		Kind: notification.KindChat, ItemID: o.id, Actor: c.Email, Link: notification.PortalLink(s.cfg.PortalBase, PagePath(o.id, "")),
		Chat: &notification.ChatNews{Named: named, Messages: 1, People: len(o.people)},
	}
	if !o.direct() {
		p.ItemTitle = o.project.Name
	}
	return p
}

// PagePath is a chat's page in the portal, at a message where one is named.
func PagePath(chat, message string) string {
	to := "/chat/" + url.PathEscape(chat)
	if message != "" {
		to += "#message-" + url.PathEscape(message)
	}
	return to
}

const (
	// waitingSQL is the notice of the chat a person did not read yet.
	waitingSQL = `SELECT id, payload FROM notifications WHERE category = 'chat' AND recipient = $1 AND payload ->> 'item_id' = $2 AND read_at IS NULL
		ORDER BY id DESC LIMIT 1 FOR UPDATE`
	// joinSQL has the computer of its reader alert once more, and never takes the
	// notice out of the Inbox again.
	joinSQL = `UPDATE notifications SET payload = $2, visible_at = CASE WHEN visible_at <= clock_timestamp() THEN clock_timestamp() ELSE visible_at END WHERE id = $1`
)

// tell queues notices with the message, in its transaction. What a person has not
// read of one chat is one notice, and it is emailed once.
func (h *held) tell(ctx context.Context, notices []notice, message string) error {
	for _, n := range notices {
		n.Payload.Chat.Seq, n.Payload.EventID = h.seq, message
		joined, err := h.join(ctx, n)
		if err != nil {
			return err
		}
		if joined {
			continue
		}
		n.VisibleAt = time.Now().Add(shownAfter)
		if n.Status == notification.StatusPending && !n.Digest {
			n.ScheduledFor = time.Now().Add(emailedAfter)
		}
		if err := notifyqueue.EnqueueIn(ctx, h.Tx, n.Notification); err != nil {
			return fmt.Errorf("queuing a notice of a chat: %w", err)
		}
	}
	return nil
}

// join adds a message to the notice its reader has not read, which goes on saying
// that they were named where they were.
func (h *held) join(ctx context.Context, n notice) (bool, error) {
	rows, err := h.QueryContext(ctx, waitingSQL, n.Recipient, h.chat)
	if err != nil {
		return false, fmt.Errorf("reading the notice of a chat: %w", err)
	}
	var id int64
	var kept []byte
	if err := each(rows, func() error { return scan(rows, &id, &kept) }); err != nil {
		return false, fmt.Errorf("reading the notice of a chat: %w", err)
	}
	if id == 0 {
		return false, nil
	}
	var before notification.Payload
	if err := json.Unmarshal(kept, &before); err != nil {
		return false, fmt.Errorf("reading the notice of a chat: %w", err)
	}
	after := n.Payload
	if before.Chat != nil {
		if before.Chat.Named && !n.named {
			after = before
		}
		news := *after.Chat
		news.Messages, news.Seq = before.Chat.Messages+1, h.seq
		after.Chat = &news
	}
	payload, err := json.Marshal(after)
	if err != nil {
		return false, fmt.Errorf("writing the notice of a chat: %w", err)
	}
	return true, h.exec(ctx, joinSQL, id, payload)
}

// heardSQL takes a notice out of what is unread and is not emailed yet.
const heardSQL = `UPDATE notifications SET read_at = NOW(), status = CASE WHEN status = 'pending' THEN 'inbox' ELSE status END
	WHERE category = 'chat' AND read_at IS NULL AND payload ->> 'item_id' = $1`

const readNoticesSQL = heardSQL + ` AND recipient = $2 AND (payload #>> '{chat,seq}')::BIGINT <= $3`

// untellSQL counts anew what is unread for each person whose notice may have counted
// the deleted message of $3 at the place $2. A notice of nothing is taken back.
const untellSQL = `
WITH told AS (
    SELECT n.id, (SELECT COUNT(*) FROM chat_messages m WHERE m.chat_id = c.id AND m.deleted_at IS NULL AND m.author <> n.recipient
                     AND m.seq > COALESCE(r.read_seq, 0) AND m.seq <= (n.payload #>> '{chat,seq}')::BIGINT
                     AND (` + hearsAll + ` OR EXISTS (SELECT 1 FROM chat_mentions x WHERE x.message_id = m.id AND x.email = n.recipient))) AS unread
      FROM notifications n JOIN chats c ON c.id = $1 LEFT JOIN chat_reads r ON r.chat_id = c.id AND r.email = n.recipient
     WHERE n.category = 'chat' AND n.read_at IS NULL AND n.payload ->> 'item_id' = $1 AND n.recipient <> $3 AND COALESCE(r.read_seq, 0) < $2)
UPDATE notifications n SET
       payload = jsonb_set(n.payload, '{chat,messages}', to_jsonb(LEAST((n.payload #>> '{chat,messages}')::INT, GREATEST(told.unread, 1)))),
       read_at = CASE WHEN told.unread = 0 THEN NOW() END,
       status = CASE WHEN told.unread = 0 AND n.status = 'pending' THEN 'inbox' ELSE n.status END
  FROM told WHERE n.id = told.id`

// readNotices marks what a person was told of a chat as read, up to seq.
func (s *Service) readNotices(ctx context.Context, email, chat string, seq int64) error {
	if _, err := s.cfg.DB.ExecContext(ctx, readNoticesSQL, chat, email, seq); err != nil {
		return fmt.Errorf("marking the notices of a chat read: %w", err)
	}
	return nil
}

// untell leaves a deleted message out of what people are told of.
func (h *held) untell(ctx context.Context, w written) error {
	return h.exec(ctx, untellSQL, h.chat, w.seq, w.author)
}

// stillInSQL is whether the person at an address is in a chat between people now.
const stillInSQL = `SELECT $1 IN (` + inDirect + `$2)`

// MayTell reports whether a person may still be told of a chat, which is asked again
// before an email and before an alert. It answers true for what is no notice of one.
func (s *Service) MayTell(ctx context.Context, n notification.Notification) (bool, error) {
	if n.Payload.Kind != notification.KindChat {
		return true, nil
	}
	chat, email := n.Payload.ItemID, notification.NormalizeAddress(n.Recipient)
	if !strings.HasPrefix(chat, directPrefix) {
		opens, err := s.cfg.Projects.Opens(ctx, email, chat)
		if err != nil {
			return false, fmt.Errorf("reading who opens a chat: %w", err)
		}
		return opens, nil
	}
	known, err := s.freshRoster(ctx)
	if err != nil {
		return false, err
	}
	if who, found := known.Known(email); !found || who.Out {
		return false, nil
	}
	var in bool
	if err := s.cfg.DB.QueryRowContext(ctx, stillInSQL, chat, email).Scan(&in); err != nil {
		return false, fmt.Errorf("reading who is in a chat: %w", err)
	}
	return in, nil
}
