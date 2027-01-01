package chattool

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// WithNew is in how many chats of the caller there is something new, for the start of
// a session. Somebody who has no chats has 0, and a script is told of none.
func (t *Tool) WithNew(ctx context.Context) (int, error) {
	via := chat.Via{}
	pc := middleware.GetPlatformContext(ctx)
	if inScript(pc) {
		return 0, nil
	}
	if pc != nil {
		via.AuthType, via.KeyID = pc.AuthType, pc.APIKeyID
	}
	n, err := get[chat.Unread](chat.WithVia(ctx, via), t, chatsPath+"/unread")
	if _, refused := errors.AsType[*portalcall.RefusedError](err); refused {
		return 0, nil
	}
	return n.Chats, err
}
