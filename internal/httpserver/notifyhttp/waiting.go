package notifyhttp

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// MentionSource is the unread mentions of the caller for the Inbox's Waiting
// on you (#2907): each stays there until it is read, which replying or
// marking it read from the Inbox does.
func (a *HistoryAPI) MentionSource() waiting.Source {
	return waiting.From(waiting.KindMention, a.waitingMentions)
}

func (a *HistoryAPI) waitingMentions(r *http.Request, _ *access.User, most int) (waiting.Found, error) {
	// A persona without the Feedback area reads no thread, so it is shown no
	// mention.
	if a.UserEmail == nil || !readsThreads(r.Context()) {
		return waiting.Found{}, nil
	}
	email := notification.NormalizeAddress(a.UserEmail(r))
	if email == "" {
		return waiting.Found{}, nil
	}
	filter := notification.HistoryFilter{Recipient: email, Category: notification.CategoryMention, Unread: true, Inbox: true, Opened: true}
	total, err := a.Store.Count(r.Context(), filter)
	if err != nil {
		return waiting.Found{}, fmt.Errorf("counting unread mentions: %w", err)
	}
	rows, err := waiting.Newest(most, notification.MaxHistoryLimit, func(limit, offset int) ([]notification.Notification, error) {
		filter.Limit, filter.Offset = limit, offset
		return a.Store.List(r.Context(), filter)
	})
	if err != nil {
		return waiting.Found{}, fmt.Errorf("reading unread mentions: %w", err)
	}
	out := make([]waiting.Entry, 0, len(rows))
	for _, n := range rows {
		item := historyItem(n)
		item.Unread = true
		out = append(out, waiting.Entry{
			Kind: waiting.KindMention, ID: strconv.FormatInt(n.ID, 10), Title: item.Subject, AskedBy: item.Actor,
			About: &waiting.About{Type: "thread", ID: item.ItemID, Title: item.ItemTitle},
			Since: item.ReceivedAt, Link: "/portal/feedback#thread-" + item.ItemID, Record: item,
			Thread: item.ItemID, Message: n.Payload.EventID,
		})
	}
	return waiting.Found{Entries: out, Total: total}, nil
}
