package notices

import (
	"context"
	"fmt"
)

// ChatsSource counts the chats in which there is something new to the caller on ctx
// (#3605). What is said in them is for the tool that reads them.
type ChatsSource func(ctx context.Context) (int, error)

// SetChats sets where the chats are counted, before the first session is served. A nil
// Handle keeps none.
func (h *Handle) SetChats(src ChatsSource) {
	if h != nil {
		h.chats = src
	}
}

func (h *Handle) newChats(ctx context.Context) (int, error) {
	if h.chats == nil {
		return 0, nil
	}
	n, err := h.chats(ctx)
	if err != nil {
		return 0, fmt.Errorf("counting the chats with something new: %w", err)
	}
	return n, nil
}

// Chats is in how many chats there is something new, 0 for a nil digest.
func (d *Digest) Chats() int {
	if d == nil {
		return 0
	}
	return d.ChatsNew
}
