package chattool

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/chat/asker"
	"github.com/txn2/mcp-data-platform/internal/platform/notices"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// WithNew is what is new in the chats of the caller, for the start of a session: in how
// many of them, and who wrote to them by themselves. Somebody who has no chats has
// nothing new, and a script is told of nothing.
func (t *Tool) WithNew(ctx context.Context) (notices.ChatNews, error) {
	via := asker.Via{}
	pc := middleware.GetPlatformContext(ctx)
	if inScript(pc) {
		return notices.ChatNews{}, nil
	}
	if pc != nil {
		via.AuthType, via.KeyID = pc.AuthType, pc.APIKeyID
	}
	ctx = asker.WithVia(ctx, via)
	n, err := get[chat.Unread](ctx, t, chatsPath+"/unread")
	if _, refused := errors.AsType[*portalcall.RefusedError](err); refused {
		return notices.ChatNews{}, nil
	}
	if err != nil || n.Chats == 0 {
		return notices.ChatNews{}, err
	}
	out := notices.ChatNews{ChatsWithNew: n.Chats}
	wrote, err := get[chat.Senders](ctx, t, chatsPath+"/senders")
	if err != nil {
		return out, err
	}
	out.WroteToYouMore = wrote.More
	for _, s := range wrote.Senders {
		out.WroteToYou = append(out.WroteToYou, notices.ChatSender{
			From: s.From.Name, Email: s.From.Email, Chat: s.Chat, ChatKind: s.Kind, ChatName: s.Name, Messages: s.Messages, At: s.At,
		})
	}
	return out, nil
}
