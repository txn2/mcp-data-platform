package notices

import (
	"context"
	"fmt"
	"time"
)

// ChatNews is what is new to a person in their chats (#3605, #3611). What is said in
// them is for the tool that reads them.
type ChatNews struct {
	// ChatsWithNew is in how many of them there is something new.
	ChatsWithNew int `json:"chats_with_new_messages,omitempty"`
	// WroteToYou is who wrote to the person by themselves, the latest first: in a direct
	// chat, by naming them, or in a thread they wrote in. It is there in each session
	// until they have read it. WroteToYouMore says there are more of them.
	WroteToYou     []ChatSender `json:"wrote_to_you,omitempty"`
	WroteToYouMore bool         `json:"wrote_to_you_more,omitempty"`
}

// ChatSender is somebody who wrote to the caller in one chat what they have not read:
// in a direct chat, by naming them, or in a thread they wrote in.
type ChatSender struct {
	From  string `json:"from"`
	Email string `json:"email"`
	// Chat is the id that manage_chat reads the chat by.
	Chat string `json:"chat"`
	// ChatKind is general, project or direct, and ChatName what the chat is called.
	ChatKind string    `json:"chat_kind"`
	ChatName string    `json:"chat_name"`
	Messages int       `json:"messages"`
	At       time.Time `json:"at"`
}

// ChatsSource reads what is new in the chats of the caller on ctx.
type ChatsSource func(ctx context.Context) (ChatNews, error)

// SetChats sets where the chats are read, before the first session is served. A nil
// Handle keeps none.
func (h *Handle) SetChats(src ChatsSource) {
	if h != nil {
		h.chats = src
	}
}

func (h *Handle) newChats(ctx context.Context) (ChatNews, error) {
	if h.chats == nil {
		return ChatNews{}, nil
	}
	n, err := h.chats(ctx)
	if err != nil {
		return n, fmt.Errorf("reading what is new in the chats: %w", err)
	}
	return n, nil
}

// Chats is what is new in the caller's chats, nothing for a nil digest. It is told in
// each session until they have read it.
func (d *Digest) Chats() ChatNews {
	if d == nil {
		return ChatNews{}
	}
	return d.ChatsNew
}
