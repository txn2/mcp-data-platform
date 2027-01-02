package chathttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/chat"
)

// The chats themselves: which there are, starting one, and how the caller reads it.

// List is the caller's chats.
type List struct {
	Chats []chat.Chat `json:"chats"`
	// Direct is whether the caller can have chats with people, and why not.
	Direct chat.Direct `json:"direct"`
}

// @Summary      List the caller's chats
// @Description  The chats of the caller, the one somebody wrote in last first and then those nobody wrote in, by name: General, which everyone is in and which comes first of these, one for each project whose team they are on, and those between people in which something was said. The chat of an archived project is not listed; it opens by the project's ID. Each has its newest message, how many messages of others the caller has not read (at most 1000) and whether one of those names them. A chat between people is listed for the people in it, signed in themselves or by an API key they made for themselves, and for nobody else, an administrator included. An administrator is listed the chats of the projects whose team they are on, and those they took part in; they open the others by the project's ID. A project says what it is in, as far as the caller opens it. direct says whether the caller can have chats with people, and why not.
// @Tags         Chats
// @Produce      json
// @Success      200  {object}  List
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      403  {object}  httpjson.ProblemDetail  "An automation or another tool, a sign-in without an address, or an external person"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats [get]
func (a *API) list(r *http.Request, c chat.Caller) (answer, error) {
	chats, err := a.Chats.List(r.Context(), c)
	return answer{body: List{Chats: chats, Direct: a.Chats.CanDirect(c)}}, err
}

// @Summary      Count the caller's new messages
// @Description  How many messages of others the caller has not read, and how many chats they are in, over every chat the caller is alerted about.
// @Tags         Chats
// @Produce      json
// @Success      200  {object}  chat.Unread
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/unread [get]
func (a *API) unread(r *http.Request, c chat.Caller) (answer, error) {
	n, err := a.Chats.Unread(r.Context(), c)
	return answer{body: n}, err
}

// @Summary      List who wrote to the caller
// @Description  Who wrote to the caller what they have not read yet, and in which chat, the latest first, at most 20: in chats between people, in messages that name them, and in the replies of threads they wrote in. Each says how many messages there are and when the newest was written, and nothing of what was written. Chats the caller wants no alerts from are left out. An assistant tells its person at the start of a session.
// @Tags         Chats
// @Produce      json
// @Success      200  {object}  chat.Senders
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/senders [get]
func (a *API) senders(r *http.Request, c chat.Caller) (answer, error) {
	out, err := a.Chats.Senders(r.Context(), c)
	return answer{body: out}, err
}

// StartRequest names who a chat is with.
type StartRequest struct {
	// People is the addresses of the others.
	People []string `json:"people" validate:"required" example:"dana@example.com"`
}

// @Summary      Open a chat with people
// @Description  Answers the chat between the caller and one to seven others, by their addresses. The same people always have the same chat: 200 where they have it already, and 201 for a new one. Nobody is told of it, and it is in nobody's list, until something is said. Somebody who never signed in, who has no account any longer or who is from outside the organization is refused by name. Messages, file names and files of a chat between people are stored encrypted, so a platform without an encryption key has none and refuses.
// @Tags         Chats
// @Accept       json
// @Produce      json
// @Param        body  body  StartRequest  true  "The people"
// @Success      200  {object}  chat.Chat
// @Success      201  {object}  chat.Chat
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      403  {object}  httpjson.ProblemDetail  "Not signed in as a person"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats [post]
func (a *API) start(r *http.Request, c chat.Caller) (answer, error) {
	in, err := body[StartRequest](r)
	if err != nil {
		return answer{}, err
	}
	out, created, err := a.Chats.Start(r.Context(), c, in.People)
	if created {
		return answer{http.StatusCreated, out}, err
	}
	return answer{body: out}, err
}

// @Summary      Read a chat
// @Description  One chat by its ID, or a project's chat by the project's ID, also one in which nothing was said yet.
// @Tags         Chats
// @Produce      json
// @Param        id  path  string  true  "Chat ID, or the ID of a project"
// @Success      200  {object}  chat.Chat
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id} [get]
func (a *API) one(r *http.Request, c chat.Caller) (answer, error) {
	out, err := a.Chats.One(r.Context(), c, chatOf(r))
	return answer{body: out}, err
}

// @Summary      List who is in a chat and its files
// @Description  Everyone who can open the chat, the caller included, with who has the portal open now; the files of its messages, the latest 200; and the references of the work items its latest messages name that the caller can open.
// @Tags         Chats
// @Produce      json
// @Param        id  path  string  true  "Chat ID"
// @Success      200  {object}  chat.About
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/about [get]
func (a *API) about(r *http.Request, c chat.Caller) (answer, error) {
	out, err := a.Chats.About(r.Context(), c, chatOf(r))
	return answer{body: out}, err
}

// ReadRequest says how far the caller has read.
type ReadRequest struct {
	// Seq is the newest message they read.
	Seq int64 `json:"seq" example:"120"`
}

// @Summary      Mark a chat as read
// @Description  Keeps how far the caller has read: up to the message with that seq. A lower one than before makes the later messages new again.
// @Tags         Chats
// @Accept       json
// @Param        id    path  string       true  "Chat ID"
// @Param        body  body  ReadRequest  true  "How far"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/read [put]
func (a *API) read(r *http.Request, c chat.Caller) (answer, error) {
	in, err := body[ReadRequest](r)
	if err != nil {
		return answer{}, err
	}
	return answer{}, a.Chats.Read(r.Context(), c, chatOf(r), in.Seq)
}

// Level is what a chat alerts the caller about.
type Level struct {
	Level string `json:"level" validate:"required" enums:"all,me,none" example:"me"`
}

// @Summary      Set what a chat alerts the caller about
// @Description  all alerts them about every message, me about those that name them or answer them, and none about nothing. Without a choice it is me in a project's chat and all in one between people.
// @Tags         Chats
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Chat ID"
// @Param        body  body  Level   true  "The level"
// @Success      200  {object}  Level
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/level [put]
func (a *API) level(r *http.Request, c chat.Caller) (answer, error) {
	in, err := body[Level](r)
	if err != nil {
		return answer{}, err
	}
	return answer{body: in}, a.Chats.SetLevel(r.Context(), c, chatOf(r), in.Level)
}

// Writers is who is writing.
type Writers struct {
	People []chat.Person `json:"people"`
}

// @Summary      List who is writing in a chat
// @Description  Who else said that they are writing in the last seconds.
// @Tags         Chats
// @Produce      json
// @Param        id  path  string  true  "Chat ID"
// @Success      200  {object}  Writers
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/writing [get]
func (a *API) writers(r *http.Request, c chat.Caller) (answer, error) {
	people, err := a.Chats.WhoWrites(r.Context(), c, chatOf(r))
	return answer{body: Writers{people}}, err
}

// @Summary      Say that the caller is writing
// @Description  Tells whoever has the chat open that the caller is writing in it, for the next six seconds. A page says it again every three.
// @Tags         Chats
// @Param        id  path  string  true  "Chat ID"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/writing [post]
func (a *API) writing(r *http.Request, c chat.Caller) (answer, error) {
	return answer{}, a.Chats.SayWriting(r.Context(), c, chatOf(r))
}

// SearchResult is the messages that hold the words.
type SearchResult struct {
	Messages []chat.Found `json:"messages"`
	// More is set where more hold them than are answered.
	More bool `json:"more"`
}

// @Summary      Search the caller's chats
// @Description  The messages of the chats the caller can open that hold every word of q, in any case and order, the latest first and at most 50, each with its chat and the words around them. q has at least two characters. chat searches one chat. Of a project the caller sees only as an administrator, the chat is searched where it is named. A search of chats between people decrypts at most the latest 100,000 messages of the caller, and more says when it stopped there.
// @Tags         Chats
// @Produce      json
// @Param        q     query  string  true   "What to search for"
// @Param        chat  query  string  false  "Chat ID"
// @Success      200  {object}  SearchResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/search [get]
func (a *API) search(r *http.Request, c chat.Caller) (answer, error) {
	q := r.URL.Query()
	found, more, err := a.Chats.Search(r.Context(), c, q.Get("q"), q.Get("chat"))
	return answer{body: SearchResult{found, more}}, err
}
