// Package conversations is what the Inbox's Recent and General pages read
// (#3307, #3308): the conversations about what a person can open, and the
// General posts, with search, numbers and what is new to them.
//
// Who may call: anyone signed in whose persona has the Feedback area; the
// portal's gate decides that before a request comes here. A person is shown
// and counts the threads about what they have, what was shared with them, the
// knowledge pages they read and the projects they open, by the rules those
// items' own pages use; a
// person of an external persona only the shared ones among them. A thread they
// may not know of answers as one that is not there. When somebody last read a
// thread is told to nobody but them.
//
// Writing, answering and deleting are feedbackapi's routes.
package conversations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// API serves the pages.
type API struct {
	DB      *sql.DB
	Threads threads.ThreadStore
	// Reach decides who opens what a thread is about.
	Reach *threadreach.Reach
	// Discussion adds the files and the reactions of messages, nil for none.
	Discussion threads.Discussion
}

// filled is events with their files and reactions, as the caller may read them.
func (a *API) filled(r *http.Request, events []threads.ThreadEvent) ([]threads.ThreadEvent, error) {
	events = append([]threads.ThreadEvent{}, events...)
	if a.Discussion == nil {
		return events, nil
	}
	if err := a.Discussion.Fill(r, events); err != nil {
		return nil, fmt.Errorf("the files of a conversation: %w", err)
	}
	return events, nil
}

// Conversation is one thread with everything said in it, the oldest first.
type Conversation struct {
	Item
	Events []threads.ThreadEvent `json:"events"`
}

// PageTalk is a page of the conversations about one knowledge page, each with
// everything said in it.
type PageTalk struct {
	Items []Conversation `json:"items"`
	listquery.Counts
}

// Alike is the posts that are like a text.
type Alike struct {
	Items []Item `json:"items"`
}

// notRead is what a person reads when a list of conversations failed.
const notRead = "the conversations could not be read; try again"

const (
	recentPath  = "/api/v1/portal/threads/list"
	generalPath = "/api/v1/portal/threads/general"
	ofPagePath  = "/api/v1/portal/threads/of-page"
	onePath     = "/api/v1/portal/threads/{id}"
)

// Mount serves the pages behind wrap, the portal's authentication and areas.
func (a *API) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+recentPath, wrap(a.asked(a.recent)))
	mux.Handle("GET "+generalPath, wrap(a.asked(a.general)))
	mux.Handle("GET "+generalPath+"/alike", wrap(a.asked(a.alike)))
	mux.Handle("GET "+ofPagePath, wrap(a.asked(a.ofPage)))
	mux.Handle("GET "+namingPath, wrap(a.asked(a.namingMe)))
	mux.Handle("GET "+onePath+"/conversation", wrap(a.asked(a.one)))
	mux.Handle("POST "+onePath+"/read", wrap(a.asked(a.markRead)))
}

func (a *API) asked(next func(http.ResponseWriter, *http.Request, caller)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := access.GetUser(r.Context())
		if u == nil {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r, a.callerOf(r.Context(), u))
	})
}

func (a *API) callerOf(ctx context.Context, u *access.User) caller {
	return caller{
		reach:    portaldomain.NewReach(u.UserID, u.Email, portaldomain.CallerPersona(ctx), portaldomain.ScopeAll),
		email:    strings.ToLower(u.Email),
		external: a.Reach.Access().Portal(u).External,
	}
}

// recent answers a page of the conversations about items.
//
// @Summary      List the conversations about what I can open
// @Description  The feedback threads about the caller's assets, collections and prompts, the ones shared with them, the knowledge pages they read, and the topics of the projects they can open; General posts are not among them. The one written in last comes first. q searches every message, the names of the people who wrote, the name of the item and the kind. f.new=yes keeps those someone else wrote in since the caller last opened them, f.must=yes those somebody must still close, f.mine=yes those the caller wrote in; filters has the number of each. A thread about a deleted item stays, with about.gone.
// @Tags         Feedback
// @Produce      json
// @Param        q         query  string   false  "Words"
// @Param        f.new     query  string   false  "yes: new to the caller"
// @Param        f.must    query  string   false  "yes: somebody must close it"
// @Param        f.mine    query  string   false  "yes: the caller wrote in it"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "Conversations on a page (default 50, at most 200)"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/list [get]
func (a *API) recent(w http.ResponseWriter, r *http.Request, c caller) {
	a.list(w, r, c, c.recent(r.Context()))
}

// general answers a page of the General posts.
//
// @Summary      List the General posts
// @Description  The feedback threads that are about no item, the one written in last first. q searches every message, the names of the people who wrote and the kind. f.open=yes keeps those that are not settled (open, seen or answered), f.must=yes those somebody must still close; filters has the number of each. A person of an external persona is shown only the posts opened to them.
// @Tags         Feedback
// @Produce      json
// @Param        q         query  string   false  "Words"
// @Param        f.open    query  string   false  "yes: not settled"
// @Param        f.must    query  string   false  "yes: somebody must close it"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "Posts on a page (default 50, at most 200)"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/general [get]
func (a *API) general(w http.ResponseWriter, r *http.Request, c caller) {
	a.list(w, r, c, c.general())
}

func (a *API) list(w http.ResponseWriter, r *http.Request, c caller, l listquery.SQL) {
	req, err := listquery.Read(r, l.Fields())
	var out Page
	if err == nil {
		out, err = c.read(r.Context(), a.DB, l, req)
	}
	if err != nil {
		failed(w, r, notRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// alikeText is the most of a text that is compared: a post is longer, and the
// page sends how it begins.
const alikeText = 2000

// alike answers the General posts like a text.
//
// @Summary      Find General posts like a text
// @Description  At most 3 General posts whose first message shares two words or more with text, or its only one, the most alike first: what is shown to somebody while they write a post. A text of common words finds nothing.
// @Tags         Feedback
// @Produce      json
// @Param        text  query  string  true  "What is being written, its first 2,000 characters at most"
// @Success      200  {object}  Alike
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/general/alike [get]
func (a *API) alike(w http.ResponseWriter, r *http.Request, c caller) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" || utf8.RuneCountInString(text) > alikeText {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("text must have 1 to %d characters", alikeText))
		return
	}
	items, err := c.alike(r.Context(), a.DB, text)
	if err != nil {
		failed(w, r, "the posts could not be read", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Alike{Items: items})
}

// one answers a whole conversation.
//
// @Summary      Read a conversation
// @Description  One feedback thread as the lists show it, with everything said in it, its files and reactions among it, the oldest first. A deleted message keeps its place without its words. A thread about a deleted item can still be read by who could open the item, with about.gone, and takes no new answers. Reading it marks nothing; POST .../read does.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Thread ID"
// @Success      200  {object}  Conversation
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/conversation [get]
func (a *API) one(w http.ResponseWriter, r *http.Request, c caller) {
	it, ok := a.opened(w, r, c)
	if !ok {
		return
	}
	events, err := a.Threads.ListEvents(r.Context(), it.ID)
	if err == nil {
		events, err = a.filled(r, events)
	}
	if err != nil {
		failed(w, r, "the conversation could not be read; try again", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Conversation{Item: it, Events: events})
}

// ofPage answers the conversations about one knowledge page, whole.
//
// @Summary      Read the conversations about a page
// @Description  The feedback threads about one knowledge page, a project's work item or epic among them, each with everything said in it (#3320), its files and reactions among it, so a page that shows its comments asks once. The one written in last comes first; in each the oldest message does. A deleted message keeps its place without its words. f.open=yes keeps those that are not resolved, and filters has their number. A page the caller cannot open answers as one that is not there. Reading marks nothing.
// @Tags         Feedback
// @Produce      json
// @Param        knowledge_page_id  query  string   true   "The page, work item or epic, by id"
// @Param        f.open             query  string   false  "yes: not resolved"
// @Param        page               query  integer  false  "Page, from 1"
// @Param        per_page           query  integer  false  "Conversations on a page (default 50, at most 200)"
// @Success      200  {object}  PageTalk
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/of-page [get]
func (a *API) ofPage(w http.ResponseWriter, r *http.Request, c caller) {
	id := r.URL.Query().Get("knowledge_page_id")
	if id == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "knowledge_page_id names the page")
		return
	}
	switch a.Reach.Decide(r.Context(), access.GetUser(r.Context()), true, aboutPage, id) {
	case threadreach.Open:
	case threadreach.Failed:
		failed(w, r, notRead, errors.New("whether the page may be opened could not be checked"))
		return
	default:
		httpjson.WriteError(w, http.StatusNotFound, "this page was deleted or you do not have access to it")
		return
	}
	talk, err := a.talk(r, c, c.about(id))
	if err != nil {
		failed(w, r, notRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, talk)
}

// talk reads the page of l that r asks for, and what was said in it.
func (a *API) talk(r *http.Request, c caller, l listquery.SQL) (*PageTalk, error) {
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		return nil, fmt.Errorf("the conversations about a page: %w", err)
	}
	found, err := c.read(r.Context(), a.DB, l, req)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(found.Items))
	for i := range found.Items {
		ids[i] = found.Items[i].ID
	}
	events, err := threads.EventsOf(r.Context(), a.DB, ids)
	if err != nil {
		return nil, fmt.Errorf("the conversations about a page: %w", err)
	}
	out := &PageTalk{Items: make([]Conversation, len(ids)), Counts: found.Counts}
	// Filled as one list, so a page of conversations reads its files once.
	var all []threads.ThreadEvent
	for _, id := range ids {
		all = append(all, events[id]...)
	}
	if all, err = a.filled(r, all); err != nil {
		return nil, err
	}
	for i, id := range ids {
		n := len(events[id])
		out.Items[i] = Conversation{Item: found.Items[i], Events: all[:n:n]}
		all = all[n:]
	}
	return out, nil
}

// markRead notes that the caller opened a conversation.
//
// @Summary      Mark a conversation read
// @Description  Notes that the caller opened the conversation now, so it is not new to them until someone else writes in it again.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Thread ID"
// @Success      200  {object}  httpjson.StatusResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/read [post]
func (a *API) markRead(w http.ResponseWriter, r *http.Request, c caller) {
	it, ok := a.opened(w, r, c)
	if !ok {
		return
	}
	// Nothing is new to a caller without an address, so there is nothing to note.
	if c.email == "" {
		httpjson.WriteJSON(w, http.StatusOK, httpjson.StatusResponse{Status: "ok"})
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO portal_thread_reads (reader, thread_id) VALUES ($1, $2)
		ON CONFLICT (reader, thread_id) DO UPDATE SET read_at = NOW()`, c.email, it.ID); err != nil {
		failed(w, r, "your message could not be saved; try again", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, httpjson.StatusResponse{Status: "ok"})
}

// opened reads the thread a request names when the caller may open it, and
// answers that it is not there when they may not.
func (a *API) opened(w http.ResponseWriter, r *http.Request, c caller) (Item, bool) {
	it, err := a.find(r.Context(), c, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		httpjson.WriteError(w, http.StatusNotFound, "this conversation was deleted or you do not have access to it")
		return it, false
	}
	if err != nil {
		failed(w, r, "the conversation could not be read; try again", err)
		return it, false
	}
	return it, true
}

// find reads one thread. What it is about is judged by the decision every
// thread route makes; that decision knows no deleted item, so a thread about
// one is judged as the list judges it.
func (a *API) find(ctx context.Context, c caller, id string) (Item, error) {
	it, err := a.row(ctx, c, id, c.visible())
	if err != nil {
		return it, err
	}
	if it.About.Gone {
		return a.row(ctx, c, id, c.itemsOf(ctx))
	}
	switch a.Reach.Decide(ctx, access.GetUser(ctx), true, it.About.Type, it.About.ID) {
	case threadreach.Open:
		return it, nil
	case threadreach.Failed:
		return it, errors.New("what the conversation is about could not be checked")
	default:
		return it, sql.ErrNoRows
	}
}

// failed answers a request the list refuses in its own words, and anything
// else as doing, its cause in the log.
func failed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
		return
	}
	reqlog.Failed(r, "conversations failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, doing)
}
