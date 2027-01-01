package chathttp

import (
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/chat"
)

// What is said in a chat.

// @Summary      Read messages of a chat
// @Description  Some of the chat's messages, the oldest first, without the replies, which the thread of each holds. Without a place, the latest. before and after are the seq of a message, and around is the ID of one, which is answered with what is around it; of a reply, the message it answers. earlier and later say whether there are more on that side. text is Markdown. A deleted message has no text, files or reactions any longer.
// @Tags         Chats
// @Produce      json
// @Param        id      path   string   true   "Chat ID"
// @Param        before  query  integer  false  "Messages before this seq"
// @Param        after   query  integer  false  "Messages after this seq"
// @Param        around  query  string   false  "Messages around this message ID"
// @Param        limit   query  integer  false  "How many, 50 without it"  minimum(1)  maximum(100)
// @Success      200  {object}  chat.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat or message, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/messages [get]
func (a *API) messages(r *http.Request, c chat.Caller) (answer, error) {
	at := chat.Place{Around: r.URL.Query().Get("around")}
	var limit int64
	for name, into := range map[string]*int64{"before": &at.Before, keyAfter: &at.After, "limit": &limit} {
		n, err := number(r, name)
		if err != nil {
			return answer{}, err
		}
		*into = n
	}
	at.Limit = int(min(limit, 1<<10)) // the service has its own limit
	out, err := a.Chats.Messages(r.Context(), c, chatOf(r), at)
	return answer{body: out}, err
}

// @Summary      Read a thread of a chat
// @Description  A message with the replies to it, the oldest first and at most the latest 500.
// @Tags         Chats
// @Produce      json
// @Param        id       path  string  true  "Chat ID"
// @Param        message  path  string  true  "ID of the message that starts the thread"
// @Success      200  {object}  chat.Conversation
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat or message, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/messages/{message}/thread [get]
func (a *API) thread(r *http.Request, c chat.Caller) (answer, error) {
	out, err := a.Chats.Thread(r.Context(), c, chatOf(r), messageOf(r))
	return answer{body: out}, err
}

// @Summary      Read what changed in a chat
// @Description  Every message and reply that was written, changed, reacted to or deleted after the change number since, as it is now. change is the number to ask from the next time. again says that too much changed to list, and the chat is to be read again.
// @Tags         Chats
// @Produce      json
// @Param        id     path   string   true   "Chat ID"
// @Param        since  query  integer  false  "The highest change number the caller has"
// @Success      200  {object}  chat.Changes
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/changes [get]
func (a *API) changes(r *http.Request, c chat.Caller) (answer, error) {
	since, err := number(r, "since")
	if err != nil {
		return answer{}, err
	}
	out, err := a.Chats.Since(r.Context(), c, chatOf(r), since)
	return answer{body: out}, err
}

// @Summary      Read what others said in a chat
// @Description  The messages and replies of others after the message with the seq after, the oldest first and at most 50. seq is the place to ask from the next time, and more says that there are more after it.
// @Tags         Chats
// @Produce      json
// @Param        id     path   string   true   "Chat ID"
// @Param        after  query  integer  false  "The seq of the last message the caller has"
// @Success      200  {object}  chat.News
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/new [get]
func (a *API) news(r *http.Request, c chat.Caller) (answer, error) {
	after, err := number(r, keyAfter)
	if err != nil {
		return answer{}, err
	}
	out, err := a.Chats.New(r.Context(), c, chatOf(r), after)
	return answer{body: out}, err
}

// Replies is the replies for the caller.
type Replies struct {
	Replies []chat.Reply `json:"replies"`
}

// @Summary      List the replies for the caller in the threads of a chat
// @Description  Where the replies of others stand after the message with the seq after, the newest first and at most 200: those that name the caller, that are in a thread they wrote in, or all where they hear of every message. A page of the chat does not have them, and leads to their threads.
// @Tags         Chats
// @Produce      json
// @Param        id     path   string   true   "Chat ID"
// @Param        after  query  integer  false  "The seq up to which the caller read"
// @Success      200  {object}  Replies
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/replies [get]
func (a *API) replies(r *http.Request, c chat.Caller) (answer, error) {
	after, err := number(r, keyAfter)
	if err != nil {
		return answer{}, err
	}
	out, err := a.Chats.Replies(r.Context(), c, chatOf(r), after)
	return answer{body: Replies{out}}, err
}

// @Summary      Wait for a message of a chat
// @Description  For manage_chat alone: answers as soon as somebody else said something after the message with the seq after, or when the time is over, which is five seconds at most. It says only whether there is something, which /new then reads.
// @Tags         Chats
// @Produce      json
// @Param        id     path   string   true   "Chat ID"
// @Param        after  query  integer  false  "The seq of the last message the caller has"
// @Param        ms     query  integer  false  "How long to wait in milliseconds, 5000 when omitted"
// @Success      200  {object}  chat.Waited
// @Failure      400  {object}  httpjson.ProblemDetail  "Not asked by manage_chat"
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/wait [get]
func (a *API) wait(r *http.Request, c chat.Caller) (answer, error) {
	after, err := number(r, keyAfter)
	if err != nil {
		return answer{}, err
	}
	ms, err := number(r, "ms")
	if err != nil {
		return answer{}, err
	}
	d := chat.MaxWait
	if ms > 0 {
		d = min(d, time.Duration(min(ms, chat.MaxWait.Milliseconds()))*time.Millisecond)
	}
	out, err := a.Chats.Wait(r.Context(), c, chatOf(r), after, d)
	return answer{body: out}, err
}

// SendRequest is a message to send.
type SendRequest struct {
	// Text is Markdown, at most 20,000 characters. It may be empty for a message with
	// files.
	Text string `json:"text" example:"The export is ready."`
	// Files is at most 20: the IDs that /files answered, or references of files in
	// Resources that the sender can open.
	Files []string `json:"files,omitempty"`
	// ReplyTo is the message that this one answers in a thread.
	ReplyTo string `json:"reply_to,omitempty"`
	// Key names the message among those the sender writes, such as a UUID.
	Key string `json:"key" validate:"required" example:"5f0c0ad5-6b0b-4f9e-8f0e-1d7d3f5d2a10"`
}

// @Summary      Send a message
// @Description  Writes a message into the chat, or with reply_to into the thread of one. Somebody is named with @local(domain), as in comments. Sending one again under the same key writes nothing and answers the message that is there with 200, so a send whose answer was lost is sent again safely. A chat of an archived project, or one in which nobody else is any longer, refuses with 409. Messages by assistants alone stop after 20 in a row until a person writes.
// @Tags         Chats
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "Chat ID"
// @Param        body  body  SendRequest  true  "The message"
// @Success      200  {object}  chat.Message  "It was sent before"
// @Success      201  {object}  chat.Message
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, message or file, or the caller cannot open it"
// @Failure      409  {object}  httpjson.ProblemDetail  "Nobody can write there, or the assistants are to wait for a person"
// @Failure      429  {object}  httpjson.ProblemDetail  "Too many at once"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/messages [post]
func (a *API) send(r *http.Request, c chat.Caller) (answer, error) {
	in, err := body[SendRequest](r)
	if err != nil {
		return answer{}, err
	}
	out, created, err := a.Chats.Send(r, c, chatOf(r), chat.Draft{Text: in.Text, Files: in.Files, ReplyTo: in.ReplyTo, Key: in.Key})
	if created {
		return answer{http.StatusCreated, out}, err
	}
	return answer{body: out}, err
}

// EditRequest is what a message is to say.
type EditRequest struct {
	Text string `json:"text" validate:"required"`
}

// @Summary      Change a message
// @Description  Replaces the text of a message that the caller wrote. It then says when it was changed. What it said before is not kept.
// @Tags         Chats
// @Accept       json
// @Produce      json
// @Param        id       path  string       true  "Chat ID"
// @Param        message  path  string       true  "Message ID"
// @Param        body     body  EditRequest  true  "The new text"
// @Success      200  {object}  chat.Message
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      403  {object}  httpjson.ProblemDetail  "Somebody else wrote it"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat or message, or the caller cannot open it"
// @Failure      409  {object}  httpjson.ProblemDetail  "Nobody can write there"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/messages/{message} [patch]
func (a *API) edit(r *http.Request, c chat.Caller) (answer, error) {
	in, err := body[EditRequest](r)
	if err != nil {
		return answer{}, err
	}
	out, err := a.Chats.Edit(r.Context(), c, chatOf(r), messageOf(r), in.Text)
	return answer{body: out}, err
}

// @Summary      Delete a message
// @Description  Takes a message away for everyone: its writer does, and in a project's chat a Lead. The chat says that one was deleted, and by whom. Its text and files are erased once the time of the Trash is over.
// @Tags         Chats
// @Param        id       path  string  true  "Chat ID"
// @Param        message  path  string  true  "Message ID"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      403  {object}  httpjson.ProblemDetail  "Somebody else wrote it, and the caller is no Lead"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat or message, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/messages/{message} [delete]
func (a *API) remove(r *http.Request, c chat.Caller) (answer, error) {
	return answer{}, a.Chats.Delete(r.Context(), c, chatOf(r), messageOf(r))
}

// ReactRequest gives or takes back one reaction.
type ReactRequest struct {
	Reaction string `json:"reaction" validate:"required" enums:"thumbs_up,celebrate,heart,smile,eyes,thanks" example:"thumbs_up"`
	// On gives the reaction; false takes it back.
	On bool `json:"on" example:"true"`
}

// Reactions are the reactions to one message.
type Reactions struct {
	Reactions []chat.Reaction `json:"reactions"`
}

// @Summary      React to a message of a chat
// @Description  Gives the caller's reaction to a message, or takes it back with on false, and answers every reaction to it. Giving one twice changes nothing, and nobody is notified.
// @Tags         Chats
// @Accept       json
// @Produce      json
// @Param        id       path  string        true  "Chat ID"
// @Param        message  path  string        true  "Message ID"
// @Param        body     body  ReactRequest  true  "Reaction"
// @Success      200  {object}  Reactions
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat or message, or the caller cannot open it"
// @Failure      409  {object}  httpjson.ProblemDetail  "Nobody can write there"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/messages/{message}/reaction [put]
func (a *API) react(r *http.Request, c chat.Caller) (answer, error) {
	in, err := body[ReactRequest](r)
	if err != nil {
		return answer{}, err
	}
	out, err := a.Chats.React(r.Context(), c, chatOf(r), messageOf(r), chat.Give{Reaction: in.Reaction, On: in.On})
	return answer{body: Reactions{out}}, err
}

// @Summary      Upload a file for a message
// @Description  Keeps a file for a message that the caller is about to send, whose ID a message then names in files. One that is not sent within a day is deleted. In a project's chat it goes into the discussions folder of the project's Resources, by its upload limits; in a chat between people it is stored encrypted, at most 25 MB.
// @Tags         Chats
// @Accept       mpfd
// @Produce      json
// @Param        id    path      string  true  "Chat ID"
// @Param        file  formData  file    true  "The file"
// @Success      201  {object}  chat.File
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Failure      409  {object}  httpjson.ProblemDetail  "Nobody can write there"
// @Failure      413  {object}  httpjson.ProblemDetail  "The file is too large"
// @Failure      422  {object}  httpjson.ProblemDetail  "The file scanner refused it"
// @Failure      503  {object}  httpjson.ProblemDetail  "This platform keeps no files"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/files [post]
func (a *API) upload(r *http.Request, c chat.Caller) (answer, error) {
	out, err := a.Chats.Upload(r, c, chatOf(r))
	return answer{http.StatusCreated, out}, err
}

// @Summary      Delete a file that was not sent
// @Description  Deletes a file the caller uploaded for a message and did not send.
// @Tags         Chats
// @Param        id    path  string  true  "Chat ID"
// @Param        file  path  string  true  "File ID"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat or file, or it was sent"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/files/{file} [delete]
func (a *API) discard(r *http.Request, c chat.Caller) (answer, error) {
	return answer{}, a.Chats.Discard(r, c, chatOf(r), r.PathValue("file"))
}
