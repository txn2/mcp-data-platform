package chattool

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// page is read's answer.
type page struct {
	Chat     summary   `json:"chat"`
	Messages []message `json:"messages"`
	// Earlier is set where there are earlier ones, and More where there are later ones.
	Earlier bool `json:"earlier,omitempty"`
	More    bool `json:"more,omitempty"`
	// Seq is what to give as after the next time.
	Seq  int64  `json:"seq"`
	Note string `json:"note"`
}

const nothingCame = "Nobody else wrote anything in that time."

func (t *Tool) read(ctx context.Context, in Input) (any, error) {
	c, err := t.named(ctx, in, false)
	if err != nil {
		return nil, err
	}
	switch {
	case in.Message != "":
		return t.thread(ctx, c, in)
	case in.WaitSeconds > 0:
		return t.wait(ctx, c, in)
	case in.After != nil:
		return t.after(ctx, c, *in.After, in)
	}
	q := url.Values{"limit": {strconv.Itoa(limited(in.Limit))}}
	if in.Before > 0 {
		q.Set("before", fmt.Sprint(in.Before))
	}
	got, err := get[chat.Page](ctx, t, at(c.ID, messagesPath)+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// Where to read on is the newest message as it was before these were read: one that
	// came between is answered twice and never left out.
	return page{Chat: t.summaryOf(c), Messages: messagesOf(got.Messages, textShown), Earlier: got.Earlier, More: got.Later, Seq: endOf(c), Note: note}, nil
}

// thread is a message with its replies, with all of their text.
func (t *Tool) thread(ctx context.Context, c *chat.Chat, in Input) (any, error) {
	got, err := get[chat.Conversation](ctx, t, at(c.ID, messagesPath, in.Message, "thread"))
	if err != nil {
		return nil, err
	}
	replies, more := newest(got.Replies, limited(in.Limit))
	return page{
		Chat: t.summaryOf(c), Messages: messagesOf(append([]chat.Message{got.Message}, replies...), 0), Earlier: more, Seq: endOf(c), Note: note,
	}, nil
}

// after is what others wrote after a place.
func (t *Tool) after(ctx context.Context, c *chat.Chat, seq int64, in Input) (any, error) {
	got, err := get[chat.News](ctx, t, at(c.ID, "new")+"?after="+fmt.Sprint(seq))
	if err != nil {
		return nil, err
	}
	out := page{Chat: t.summaryOf(c), More: got.More, Seq: got.Seq, Note: note}
	said := got.Messages
	if n := limited(in.Limit); len(said) > n {
		said, out.More, out.Seq = said[:n], true, said[n-1].Seq
	}
	out.Messages = messagesOf(said, textShown)
	return out, nil
}

// wait answers what others write after a place, as soon as there is something. Each
// request of it waits a few seconds and is judged anew, and what is answered is read
// by one more.
func (t *Tool) wait(ctx context.Context, c *chat.Chat, in Input) (any, error) {
	seq := c.ReadSeq
	if in.After != nil {
		seq = *in.After
	}
	end := time.Now().Add(time.Duration(min(in.WaitSeconds, maxWait)) * time.Second)
	isNew := false
	for left := time.Until(end); !isNew && left > 0; left = time.Until(end) {
		ms := min(left, chat.MaxWait).Milliseconds()
		got, err := get[chat.Waited](ctx, t, fmt.Sprintf("%s?after=%d&ms=%d", at(c.ID, "wait"), seq, max(ms, 1)))
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("the wait was ended: %w", ctx.Err())
		}
		isNew = got.New
	}
	if !isNew {
		return page{Chat: t.summaryOf(c), Messages: []message{}, Seq: seq, Note: nothingCame}, nil
	}
	return t.after(ctx, c, seq, in)
}

const (
	// maxText is how much of a file's text is answered, and maxPicture how large a
	// picture is that is shown to the assistant.
	maxText    = 50_000
	maxPicture = 4 << 20
)

// content is a file as read_file answers it.
type content struct {
	Name string `json:"name"`
	Size int    `json:"size"`
	Text string `json:"text,omitempty"`
	Cut  bool   `json:"cut,omitempty"`
	Note string `json:"note"`
}

// readFile is a file of a direct chat: its text, or the picture it is.
func (t *Tool) readFile(ctx context.Context, in Input) (any, error) {
	if in.File == "" {
		return nil, say("file is the id of a file, from a message of the chat")
	}
	c, err := t.named(ctx, in, false)
	if err != nil {
		return nil, err
	}
	if c.Kind != chat.KindDirect {
		return nil, say("a file of a project's chat is in the project's Resources: open it with fetch or manage_resource, by the reference that stands beside it in the message")
	}
	caller, _ := mcpcontext.GetCaller(ctx)
	got, err := portalcall.Serve(ctx, t.Portal.Handler, caller, portalcall.Request{Method: http.MethodGet, Path: at(c.ID, "files", in.File), Most: chat.MaxFileBytes})
	if err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}
	if got.Status != http.StatusOK {
		return nil, say(portalcall.Reason(got.Body))
	}
	_, named, _ := mime.ParseMediaType(got.Header.Get("Content-Disposition"))
	out := content{Name: named["filename"], Size: len(got.Body), Note: note}
	if kind := got.Header.Get("Content-Type"); strings.HasPrefix(kind, "image/") && len(got.Body) <= maxPicture {
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: out.Name + "\n" + note}, &mcp.ImageContent{Data: got.Body, MIMEType: kind},
		}}, nil
	}
	if !isText(got.Body) {
		out.Note = "This file is not text. The person you work for opens it in the portal" + where(t.link(c.ID, "")) + "."
		return out, nil
	}
	out.Text = string(got.Body)
	if r := []rune(out.Text); len(r) > maxText {
		out.Text, out.Cut = string(r[:maxText]), true
	}
	return out, nil
}

func where(link string) string {
	if link == "" {
		return ""
	}
	return ": " + link
}

// isText reports whether a file is text to read.
func isText(data []byte) bool {
	return utf8.Valid(data) && !strings.ContainsRune(string(data), 0)
}
