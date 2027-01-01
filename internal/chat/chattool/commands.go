package chattool

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/chat/chathttp"
)

// chats is list's answer.
type chats struct {
	Chats []summary `json:"chats"`
	// Total is how many there are, which can be more than are answered.
	Total int `json:"total"`
	// NoDirect is why there are no direct chats among them.
	NoDirect string `json:"no_direct_chats,omitempty"`
	Note     string `json:"note"`
}

func (t *Tool) list(ctx context.Context, in Input) (any, error) {
	all, err := get[chathttp.List](ctx, t, chatsPath)
	if err != nil {
		return nil, err
	}
	out := chats{Chats: []summary{}, NoDirect: all.Direct.Why, Note: note}
	for i := range all.Chats {
		if in.New && all.Chats[i].Unread == 0 {
			continue
		}
		out.Total++
		if len(out.Chats) < limited(in.Limit) {
			out.Chats = append(out.Chats, t.summaryOf(&all.Chats[i]))
		}
	}
	return out, nil
}

// found is search's answer.
type found struct {
	Messages []hit  `json:"messages"`
	More     bool   `json:"more,omitempty"`
	Note     string `json:"note"`
}

// hit is a message that was found, by the words around what was looked for.
type hit struct {
	Chat     string  `json:"chat"`
	ChatName string  `json:"chat_name"`
	Excerpt  string  `json:"excerpt"`
	Message  message `json:"message"`
}

// excerpted is how much of a message that was found is answered beside its excerpt.
const excerpted = 500

func (t *Tool) search(ctx context.Context, in Input) (any, error) {
	q := url.Values{"q": {in.Query}}
	if in.names() {
		c, err := t.named(ctx, in, false)
		if err != nil {
			return nil, err
		}
		q.Set(kChat, c.ID)
	}
	got, err := get[chathttp.SearchResult](ctx, t, chatsPath+"/search?"+q.Encode())
	if err != nil {
		return nil, err
	}
	out := found{Messages: []hit{}, More: got.More, Note: note}
	for i := range got.Messages {
		if len(out.Messages) == limited(in.Limit) {
			out.More = true
			break
		}
		f := &got.Messages[i]
		out.Messages = append(out.Messages, hit{Chat: f.Chat.ID, ChatName: f.Chat.Name, Excerpt: f.Excerpt, Message: messageOf(&f.Message, excerpted)})
	}
	return out, nil
}

// sent is what a command answers that wrote or changed a message: to whom it went, so
// that the assistant can say so.
type sent struct {
	Chat      string   `json:"chat"`
	ChatName  string   `json:"chat_name"`
	People    []person `json:"people,omitempty"`
	Message   message  `json:"message"`
	PortalURL string   `json:"portal_url,omitempty"`
}

func (t *Tool) sentIn(c *chat.Chat, m *chat.Message) sent {
	return sent{Chat: c.ID, ChatName: c.Name, People: peopleOf(c.People), Message: messageOf(m, excerpted), PortalURL: t.link(c.ID, m.ID)}
}

func (t *Tool) send(ctx context.Context, in Input) (any, error) {
	c, err := t.named(ctx, in, true)
	if err != nil {
		return nil, err
	}
	m, err := put[chat.Message](ctx, t, http.MethodPost, at(c.ID, messagesPath), chathttp.SendRequest{
		Text: in.Text, Files: in.Files, ReplyTo: in.ReplyTo, Key: uuid.NewString(),
	})
	if err != nil {
		return nil, err
	}
	return t.sentIn(c, &m), nil
}

// one is the chat and the message that a command is about.
func (t *Tool) one(ctx context.Context, in Input) (*chat.Chat, error) {
	if in.Message == "" {
		return nil, say("message is the id of the message that " + in.Command + " is about")
	}
	return t.named(ctx, in, false)
}

func (t *Tool) edit(ctx context.Context, in Input) (any, error) {
	c, err := t.one(ctx, in)
	if err != nil {
		return nil, err
	}
	m, err := put[chat.Message](ctx, t, http.MethodPatch, at(c.ID, messagesPath, in.Message), chathttp.EditRequest{Text: in.Text})
	if err != nil {
		return nil, err
	}
	return t.sentIn(c, &m), nil
}

func (t *Tool) remove(ctx context.Context, in Input) (any, error) {
	c, err := t.one(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := t.do(ctx, http.MethodDelete, at(c.ID, messagesPath, in.Message), nil); err != nil {
		return nil, err
	}
	return map[string]string{kChat: c.ID, "deleted": in.Message}, nil
}

func (t *Tool) react(ctx context.Context, in Input) (any, error) {
	c, err := t.one(ctx, in)
	if err != nil {
		return nil, err
	}
	on := in.On == nil || *in.On
	return put[chathttp.Reactions](ctx, t, http.MethodPut, at(c.ID, messagesPath, in.Message, "reaction"), chathttp.ReactRequest{Reaction: in.Reaction, On: on})
}

func (t *Tool) markRead(ctx context.Context, in Input) (any, error) {
	c, err := t.named(ctx, in, false)
	if err != nil {
		return nil, err
	}
	if len(in.People) > 0 && in.Seq == nil {
		// Only the chat itself says what its notices are about.
		if c, err = get[*chat.Chat](ctx, t, at(c.ID)); err != nil {
			return nil, err
		}
	}
	seq := max(endOf(c), c.Told)
	if in.Seq != nil {
		seq = *in.Seq
	}
	if err := t.do(ctx, http.MethodPut, at(c.ID, "read"), chathttp.ReadRequest{Seq: seq}); err != nil {
		return nil, err
	}
	return map[string]any{kChat: c.ID, "read_seq": seq}, nil
}

// endOf is the place of the newest message of a chat.
func endOf(c *chat.Chat) int64 {
	if c.Last == nil {
		return 0
	}
	return c.Last.Seq
}

// about is about's answer.
type about struct {
	Chat   summary  `json:"chat"`
	People []person `json:"people"`
	// Files is the latest that stand in the chat.
	Files []shared `json:"files"`
	// Work is the work items that are named in it.
	Work []string `json:"work_items"`
}

type shared struct {
	file
	By      string `json:"by"`
	Message string `json:"message"`
}

func (t *Tool) about(ctx context.Context, in Input) (any, error) {
	c, err := t.named(ctx, in, false)
	if err != nil {
		return nil, err
	}
	got, err := get[chat.About](ctx, t, at(c.ID, "about"))
	if err != nil {
		return nil, err
	}
	out := about{Chat: t.summaryOf(c), People: peopleOf(got.People), Files: []shared{}, Work: got.Work}
	for _, f := range got.Files {
		out.Files = append(out.Files, shared{fileOf(f.File), f.By.Name, f.Message})
	}
	return out, nil
}
