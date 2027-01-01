package feedbackapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

const (
	paramTargetType      = "target_type"
	paramAssetID         = "asset_id"
	paramCollectionID    = "collection_id"
	paramPromptID        = "prompt_id"
	paramKnowledgePageID = "knowledge_page_id"
	paramProjectID       = "project_id"
	paramKind            = "kind"
	paramStatus          = "status"
	paramIDs             = "ids"

	paramValidationState    = "validation_state"
	paramRequiresResolution = "requires_resolution"

	maxThreadCountIDs = 200

	errThreadNotFound = "thread not found"
	errThreadScope    = "specify target_type=standalone or exactly one of asset_id, collection_id, prompt_id"
	// errTopicElsewhere refuses what only the routes of topics do.
	errTopicElsewhere = "a topic of a project is started with POST /api/v1/portal/projects/{id}/topics and changed with PATCH /api/v1/portal/projects/{id}/topics/{topic}; manage_feedback does both, with project_id"
)

// --- request/response types ---

type createThreadRequest struct {
	// Kind is what the thread is; it sets the type of its first event.
	Kind string `json:"kind" enums:"comment,question,correction,rating,approval,rejection,suggestion" example:"comment"`
	// TargetType names the one target the thread hangs off; standalone is the
	// general channel and carries no id.
	TargetType         string          `json:"target_type" enums:"asset,collection,prompt,knowledge_page,standalone" example:"asset"`
	AssetID            string          `json:"asset_id"`
	CollectionID       string          `json:"collection_id"`
	PromptID           string          `json:"prompt_id"`
	KnowledgePageID    string          `json:"knowledge_page_id"`
	Anchor             json.RawMessage `json:"anchor" swaggertype:"object"`
	TargetVersion      int             `json:"target_version"`
	Title              string          `json:"title"`
	RequiresResolution bool            `json:"requires_resolution"`
	Body               string          `json:"body"`
	Rating             *int            `json:"rating"`
	// Visibility is internal (the default) or shared (#2227). A thread a
	// person of an external persona opens is shared whatever this says.
	Visibility string `json:"visibility" enums:"internal,shared" example:"internal"`
	messageExtras
}

// messageExtras is what a message is written with beside its text.
type messageExtras struct {
	// Format is markdown when the text is written as Markdown. A message
	// without it reads as plain text on an epic or a work item, and as Markdown
	// everywhere else.
	Format string `json:"format" enums:"markdown,plain" example:"markdown"`
	// Attachments are the files of a message on a page of a project (#3595), or
	// in one of its topics: the ids or references (mcp:resource:<id>) of resources the writer can open. One
	// of another library is copied into the discussion's folder of the project.
	Attachments []string `json:"attachments" example:"mcp:resource:3f0c9a52d1e84b7a"`
}

type appendEventRequest struct {
	EventType     string `json:"event_type"`
	Body          string `json:"body"`
	Rating        *int   `json:"rating"`
	ParentEventID string `json:"parent_event_id"`
	// After is the newest event the writer has read. When somebody else wrote
	// or changed something since, nothing is written and 409 says what.
	After string `json:"after" example:"evt_01HK7R8Z"`
	messageExtras
}

type updateThreadRequest struct {
	Status             *string `json:"status"`
	RequiresResolution *bool   `json:"requires_resolution"`
	ValidationState    *string `json:"validation_state"`
	// Visibility makes the thread internal or shared (#2227); recorded on its
	// timeline. A person of an external persona cannot change it.
	Visibility *string `json:"visibility" example:"shared"`
	// After is the newest event the caller has read, as for a message.
	After string `json:"after" example:"evt_01HK7R8Z"`
}

// --- handlers ---

// listThreads handles GET /api/v1/portal/threads. The caller must scope the
// query to a single target (an object id or target_type=standalone).
//
// @Summary      List feedback threads
// @Description  Lists feedback threads scoped to a single target (asset_id, collection_id, prompt_id, knowledge_page_id, project_id for the topics of a project, or target_type=standalone). Standalone threads and knowledge-page threads are visible to any authenticated user; other object threads require view access to the target. The MCP tool manage_feedback lists through this route with action=list and a target.
// @Tags         Feedback
// @Produce      json
// @Param        target_type    query  string  false  "Target type (use 'standalone' for the shared channel)"
// @Param        asset_id       query  string  false  "Asset target id"
// @Param        collection_id  query  string  false  "Collection target id"
// @Param        prompt_id      query  string  false  "Prompt target id"
// @Param        kind           query  string  false  "Filter by kind"
// @Param        status         query  string  false  "Filter by status"
// @Param        knowledge_page_id    query  string  false  "Knowledge page target id"
// @Param        project_id           query  string  false  "Project whose topics are listed, for whoever can open it"
// @Param        validation_state     query  string  false  "Filter by validation state (none, pending, validated, disputed)"
// @Param        requires_resolution  query  bool    false  "Filter by whether the thread needs resolution"
// @Param        messages       query  bool    false  "Answer each thread with its events, as GET /portal/threads/{id}/events does: at most 50 threads and 200 events a page"
// @Param        limit          query  int     false  "Page size"
// @Param        offset         query  int     false  "Page offset"
// @Success      200  {object}  pagedResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads [get]
func (h *Handler) listThreads(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	filter := threads.ThreadFilter{
		TargetType:         r.URL.Query().Get(paramTargetType),
		AssetID:            r.URL.Query().Get(paramAssetID),
		CollectionID:       r.URL.Query().Get(paramCollectionID),
		PromptID:           r.URL.Query().Get(paramPromptID),
		KnowledgePageID:    r.URL.Query().Get(paramKnowledgePageID),
		ProjectID:          r.URL.Query().Get(paramProjectID),
		Kind:               r.URL.Query().Get(paramKind),
		Status:             r.URL.Query().Get(paramStatus),
		ValidationState:    r.URL.Query().Get(paramValidationState),
		RequiresResolution: boolParam(r, paramRequiresResolution),
		Limit:              intParam(r, paramLimit, threads.DefaultThreadLimit),
		Offset:             intParam(r, paramOffset, 0),
		SharedOnly:         h.external(user),
	}

	target, ok := threadreach.Listed(filter)
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, errThreadScope)
		return
	}
	filter.TargetType = target.Kind
	withMessages := boolParam(r, paramMessages)
	if withMessages != nil && *withMessages {
		filter.Limit = min(filter.EffectiveLimit(), maxThreadsRead)
	}
	if !h.canAccessThreadTarget(w, r, user, target) {
		return
	}

	found, total, err := h.cfg.Threads.ListThreads(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list threads")
		return
	}
	if found == nil {
		found = []threads.ThreadWithMeta{}
	}
	if withMessages != nil && *withMessages {
		h.listWithMessages(w, r, found, pagedResponse{Total: total, Limit: filter.EffectiveLimit(), Offset: filter.Offset})
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, pagedResponse{
		Data: found, Total: total, Limit: filter.EffectiveLimit(), Offset: filter.Offset,
	})
}

// createThread handles POST /api/v1/portal/threads.
//
// @Summary      Create a feedback thread
// @Description  Opens a new feedback thread (and its first event) on an asset, collection, prompt, knowledge page, or the standalone channel. Anyone who can view the target may open one; the standalone channel and knowledge pages are open to every signed-in person. The author is the caller. kind is comment, question, correction, rating, approval, rejection or suggestion; visibility is internal (the default, the organization's own people) or shared (everyone who can open the target, external people included), and a thread a person of an external persona opens is shared whatever it says. The text is at most 20,000 characters, and Markdown with format=markdown; without format it reads as plain text on an epic or a work item. On a page of a project attachments takes at most 20 files, as resource ids or references the caller can open: one of the project's own library stays where it is, one from elsewhere is copied into the discussion's folder and scanned. A picture that stands in the text, ![name](mcp:resource:<id>), is attached the same way without being listed. Anywhere else attachments answers 400. An archived work item refuses it with 409. The MCP tool manage_feedback opens a thread through this route with action=create.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        body  body  createThreadRequest  true  "Thread to create"
// @Success      201  {object}  threads.Thread
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads [post]
func (h *Handler) createThread(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	var req createThreadRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !threads.ValidThreadKind(req.Kind) {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid kind")
		return
	}
	thread := threads.Thread{
		Kind:               req.Kind,
		TargetType:         req.TargetType,
		AssetID:            req.AssetID,
		CollectionID:       req.CollectionID,
		PromptID:           req.PromptID,
		KnowledgePageID:    req.KnowledgePageID,
		Anchor:             req.Anchor,
		TargetVersion:      req.TargetVersion,
		Title:              req.Title,
		RequiresResolution: req.RequiresResolution,
		Visibility:         threads.VisibilityInternal,
	}
	target, wrong := openedOn(&thread)
	if wrong != "" {
		httpjson.WriteError(w, http.StatusBadRequest, wrong)
		return
	}
	if tooLong(w, "message", req.Body) || !h.canAccessThreadTarget(w, r, user, target) {
		return
	}
	switch {
	case h.external(user):
		thread.Visibility = threads.VisibilityShared
	case req.Visibility == "":
	case threads.ValidVisibility(req.Visibility):
		thread.Visibility = req.Visibility
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "invalid visibility")
		return
	}
	if created := h.Open(w, r, thread, Message{Body: req.Body, Rating: req.Rating, messageExtras: req.messageExtras}); created != nil {
		httpjson.WriteJSON(w, http.StatusCreated, created)
	}
}

// openedOn is what a thread about to be opened here is about, or what is wrong
// with it: a topic is started by its project's routes.
func openedOn(t *threads.Thread) (target threadreach.Target, wrong string) {
	if t.TargetType == portaldomain.TargetTypeProject {
		return target, errTopicElsewhere
	}
	target, ok := threadreach.TargetOf(t)
	if !ok || t.TargetType == "" {
		return target, errThreadScope
	}
	return target, ""
}

// Message is what a thread is opened with.
type Message struct {
	Body   string
	Rating *int
	messageExtras
}

// Written is a Message of a text, how it is read, and the files attached to it.
func Written(body, format string, attachments []string) Message {
	return Message{Body: body, Format: format, Attachments: attachments}
}

// Open opens a thread by the caller, who may write about its target, with its
// first message: the files are attached, the people it mentions recorded, and
// everyone it concerns told. It writes the refusal itself and answers nil on one.
func (h *Handler) Open(w http.ResponseWriter, r *http.Request, thread threads.Thread, m Message) *threads.Thread {
	user := access.GetUser(r.Context())
	thread.ID, thread.Status = threads.NewThreadID("thr"), threads.ThreadStatusOpen
	thread.AuthorID, thread.AuthorEmail = user.UserID, user.Email
	first := threads.ThreadEvent{
		ID:          threads.NewThreadID("evt"),
		ThreadID:    thread.ID,
		EventType:   threads.DeriveFirstEventType(thread.Kind),
		AuthorID:    user.UserID,
		AuthorEmail: user.Email,
		Body:        m.Body,
		Rating:      m.Rating,
		Metadata:    writtenBy(r.Context(), &thread),
	}
	if !h.complete(w, r, &first, thread.Place(), m.messageExtras) {
		return nil
	}
	mentions := h.resolveMentions(r.Context(), &thread, m.Body, user.Email)
	created, err := h.cfg.Threads.CreateThread(r.Context(), thread, stampMentions(first, mentions))
	if err != nil {
		failWrite(w, err, "failed to create thread")
		return nil
	}
	h.notifyThreadEvent(r.Context(), threads.MessageNotice{
		Thread: created, EventID: first.ID, ActorEmail: user.Email, Body: first.Body, Mentioned: mentions, Files: namesOf(first.Files), Opened: true,
	})
	return created
}

// writtenBy is what a message of a topic says about who typed it: an assistant,
// for the person it is written by. Nothing says so elsewhere.
func writtenBy(ctx context.Context, t *threads.Thread) json.RawMessage {
	if !t.IsTopic() || !access.ByAssistant(ctx) {
		return nil
	}
	return json.RawMessage(`{"` + threads.MetaAssistant + `": true}`)
}

// getThread handles GET /api/v1/portal/threads/{id}.
//
// @Summary      Get a feedback thread
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Thread ID"
// @Description  Returns the thread with permissions: what the caller may do with it (change its status, ask its author to validate, answer a validation request), the same decisions the routes that do those things make.
// @Success      200  {object}  threadView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id} [get]
func (h *Handler) getThread(w http.ResponseWriter, r *http.Request) {
	user, thread := h.loadThreadForRead(w, r)
	if thread == nil {
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, h.viewOf(r, user, thread))
}

// listThreadEvents handles GET /api/v1/portal/threads/{id}/events.
//
// @Summary      List thread events
// @Description  Returns a thread's event timeline (oldest first), each message with its format, reactions and files: a file is named by its resource id and read by its library's own rule, and one the caller cannot open, or that was deleted, has unavailable and no type or size.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Thread ID"
// @Success      200  {object}  map[string][]threads.ThreadEvent
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/events [get]
func (h *Handler) listThreadEvents(w http.ResponseWriter, r *http.Request) {
	_, thread := h.loadThreadForRead(w, r)
	if thread == nil {
		return
	}
	events, err := h.cfg.Threads.ListEvents(r.Context(), thread.ID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list events")
		return
	}
	if events == nil {
		events = []threads.ThreadEvent{}
	}
	if !h.fill(w, r, events) {
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, map[string]any{"data": events})
}

// threadChainChangeset is the changeset view surfaced on a thread's chain.
type threadChainChangeset struct {
	ID         string    `json:"id"`
	TargetURN  string    `json:"target_urn"`
	ChangeType string    `json:"change_type"`
	CreatedAt  time.Time `json:"created_at"`
	RolledBack bool      `json:"rolled_back"`
}

// threadChainResponse is the resolved knowledge chain for a thread: the insight
// it was captured into and the changeset(s) that applied that insight.
type threadChainResponse struct {
	ThreadID   string                 `json:"thread_id"`
	InsightID  string                 `json:"insight_id,omitempty"`
	Changesets []threadChainChangeset `json:"changesets"`
}

// getThreadChain handles GET /api/v1/portal/threads/{id}/chain.
//
// @Summary      Resolve a thread's knowledge chain
// @Description  Returns the insight a thread was captured into and the changeset(s) that applied it (thread -> insight -> changeset -> target_urn), one entry for each place a changeset wrote.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Thread ID"
// @Success      200  {object}  threadChainResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/chain [get]
func (h *Handler) getThreadChain(w http.ResponseWriter, r *http.Request) {
	_, thread := h.loadThreadForRead(w, r)
	if thread == nil {
		return
	}
	resp := threadChainResponse{
		ThreadID:   thread.ID,
		InsightID:  thread.InsightID,
		Changesets: []threadChainChangeset{},
	}
	if thread.InsightID != "" && h.cfg.Changesets != nil {
		changesets, _, err := h.cfg.Changesets.ListChangesets(r.Context(),
			knowledge.ChangesetFilter{SourceInsightID: thread.InsightID})
		if err != nil {
			httpjson.WriteError(w, http.StatusInternalServerError, "failed to load changesets")
			return
		}
		// One row for each place a changeset wrote, so the chain names them all.
		for i := range changesets {
			cs := &changesets[i]
			for _, place := range cs.Places() {
				resp.Changesets = append(resp.Changesets, threadChainChangeset{
					ID: cs.ID, TargetURN: place.TargetURN, ChangeType: place.ChangeType, CreatedAt: cs.CreatedAt, RolledBack: cs.RolledBack,
				})
			}
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, resp)
}

// appendedEvent is a message as it was stored, and the status it left the
// thread with.
type appendedEvent struct {
	*threads.ThreadEvent
	ThreadStatus string `json:"thread_status" example:"answered"`
}

// appendThreadEvent handles POST /api/v1/portal/threads/{id}/events.
//
// @Summary      Add a thread event
// @Description  Appends a conversational event (comment, rating, approval, rejection) to a thread, its text at most 20,000 characters. A comment by someone other than the thread's author makes an open thread answered, unless it must be closed (requires_resolution): that one stays open. A topic of a project stays open too, and one that is closed refuses a message with 409. With after, the id of the newest event the writer has read, a message somebody else wrote since refuses it with 409: its body is that event, and sending without after writes the message beside it. The text is Markdown with format=markdown; without format it reads as plain text on an epic or a work item. On a page of a project attachments takes at most 20 files, as resource ids or references the caller can open: one of the project's own library stays where it is, one from elsewhere is copied into the discussion's folder and scanned. A picture that stands in the text, ![name](mcp:resource:<id>), is attached the same way without being listed. Anywhere else attachments answers 400.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "Thread ID"
// @Param        body  body  appendEventRequest  true  "Event to append"
// @Success      201  {object}  appendedEvent
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/events [post]
func (h *Handler) appendThreadEvent(w http.ResponseWriter, r *http.Request) {
	user, thread := h.loadThreadForRead(w, r)
	if thread == nil {
		return
	}

	var req appendEventRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	eventType := req.EventType
	if eventType == "" {
		eventType = threads.EventTypeComment
	}
	if !validAppendEventType(eventType) {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid event_type")
		return
	}
	if tooLong(w, "message", req.Body) {
		return
	}

	event := threads.ThreadEvent{
		ID:            threads.NewThreadID("evt"),
		ThreadID:      thread.ID,
		EventType:     eventType,
		AuthorID:      user.UserID,
		AuthorEmail:   user.Email,
		Body:          req.Body,
		Rating:        req.Rating,
		ParentEventID: req.ParentEventID,
		Metadata:      writtenBy(r.Context(), thread),
	}
	if !h.complete(w, r, &event, thread.Place(), req.messageExtras) {
		return
	}
	mentions := h.resolveMentions(r.Context(), thread, req.Body, user.Email)
	created, err := h.readUpTo(user, req.After).AppendEvent(r.Context(), stampMentions(event, mentions))
	if err != nil {
		failWrite(w, err, "failed to append event")
		return
	}
	h.notifyThreadEvent(r.Context(), threads.MessageNotice{
		Thread: thread, EventID: created.ID, ActorEmail: user.Email, Body: event.Body, Mentioned: mentions, Files: namesOf(event.Files),
	})
	out := appendedEvent{ThreadEvent: created, ThreadStatus: thread.Status}
	if now, err := h.cfg.Threads.GetThread(r.Context(), thread.ID); err == nil && now != nil {
		out.ThreadStatus = now.Status
	}
	httpjson.WriteJSON(w, http.StatusCreated, out)
}

// updateThread handles PATCH /api/v1/portal/threads/{id} (status/resolution).
//
// @Summary      Update a feedback thread
// @Description  Changes a thread's status, requires_resolution, or visibility. A status change records a timeline event, and its notice reaches the thread's author and participants who can open it when the 10-minute undo window closes; status_notice says who it reaches and when, and undo takes it back until then. With after, the id of the newest event the caller has read, a change somebody else made since refuses it with 409. Allowed for the thread author, target owner/editor, or an admin; on a page of a project everybody who can open it resolves and reopens a thread, and only its author, a lead or an administrator changes the rest; on a General thread a person on the General feedback list changes its status and nothing else. validation_state is refused: it is asked for with POST .../validation-request and answered with POST .../validation. A topic of a project is changed with PATCH /portal/projects/{id}/topics/{topic}, and refused here with 400.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        id    path  string               true  "Thread ID"
// @Param        body  body  updateThreadRequest  true  "Fields to update"
// @Success      200  {object}  threadUpdateResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id} [patch]
func (h *Handler) updateThread(w http.ResponseWriter, r *http.Request) {
	user, thread := h.loadThreadForStatus(w, r)
	if thread == nil {
		return
	}

	var req updateThreadRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Status != nil && !threads.ValidThreadStatus(*req.Status) {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid status")
		return
	}
	// validation_state is owned by the validation lifecycle (#603): it carries an
	// author-only gate, a validation_result event, and re-open-on-dispute. The
	// generic moderator PATCH must not set it directly, or an owner/editor who is
	// not the feedback author could self-validate with none of those invariants.
	if req.ValidationState != nil {
		httpjson.WriteError(w, http.StatusBadRequest,
			"validation_state cannot be set here; ask with POST /api/v1/portal/threads/{id}/validation-request, answer with POST /api/v1/portal/threads/{id}/validation")
		return
	}
	if !h.statusOnly(w, r, user, thread, req) {
		return
	}
	if req.Visibility != nil {
		if !threads.ValidVisibility(*req.Visibility) {
			httpjson.WriteError(w, http.StatusBadRequest, "invalid visibility")
			return
		}
		if h.external(user) {
			httpjson.WriteError(w, http.StatusForbidden, "an external account cannot change who sees a thread")
			return
		}
	}

	update := threads.ThreadUpdate{Status: req.Status, RequiresResolution: req.RequiresResolution, Visibility: req.Visibility}
	changed := req.Status != nil && *req.Status != thread.Status
	if changed {
		update.StatusEventID = threads.NewThreadID("evt")
	}
	err := h.readUpTo(user, req.After).UpdateThread(r.Context(), thread.ID, update, user.UserID, user.Email)
	if changed {
		h.auditThread(r, user, "status", map[string]any{
			auditKeyThread: thread.ID, "old_status": thread.Status, "new_status": *req.Status,
		}, err)
	}
	if err != nil {
		failWrite(w, err, "failed to update thread")
		return
	}

	updated, err := h.cfg.Threads.GetThread(r.Context(), thread.ID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load updated thread")
		return
	}
	resp := threadUpdateResponse{Thread: updated}
	if changed {
		resp.StatusNotice = h.tellStatus(r.Context(), user, updated, update.StatusEventID)
		resp.Undo = h.keepUndo(r.Context(), user, undoChange, deletedOf(thread, update.StatusEventID))
	}
	httpjson.WriteJSON(w, http.StatusOK, resp)
}

// deleteThreadResponse reports a deleted thread, and how to bring it back.
type deleteThreadResponse struct {
	Status string       `json:"status" example:"deleted"`
	Undo   *undo.Ticket `json:"undo,omitempty"`
}

// deleteThread handles DELETE /api/v1/portal/threads/{id}.
//
// @Summary      Delete a feedback thread
// @Description  Deletes a thread with its messages. Allowed for the thread author, target owner, or an admin. The answer's undo brings it back within 10 minutes, for whoever deleted it.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Thread ID"
// @Success      200  {object}  deleteThreadResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id} [delete]
func (h *Handler) deleteThread(w http.ResponseWriter, r *http.Request) {
	user, thread := h.loadThreadForModerate(w, r)
	if thread == nil {
		return
	}
	ticket, err := h.Delete(r.Context(), user, thread)
	if err != nil {
		failWrite(w, err, "failed to delete thread")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, deleteThreadResponse{Status: statusDeleted, Undo: ticket})
}

// Delete deletes a thread that user may delete, with its messages, and answers
// the way back.
func (h *Handler) Delete(ctx context.Context, user *access.User, thread *threads.Thread) (*undo.Ticket, error) {
	ticket := h.keepUndo(ctx, user, undoThread, deleted{Thread: thread.ID, TargetType: thread.TargetType, TargetID: thread.TargetID(), Mine: isThreadAuthor(user, thread)})
	if err := h.cfg.Threads.SoftDeleteThread(ctx, thread.ID); err != nil {
		return nil, fmt.Errorf("deleting a thread: %w", err)
	}
	return ticket, nil
}

// threadCounts handles GET /api/v1/portal/threads/counts, returning the number
// of open threads per target id for list-page badges. Results are scoped to the
// caller: non-admins receive counts only for objects they own, so the endpoint
// never discloses thread counts for objects the caller cannot see.
//
// @Summary      Count open threads per target
// @Description  Returns a map of target id to open-thread count for list-page badges. target_type is asset or collection. Non-admins receive counts only for objects they own.
// @Tags         Feedback
// @Produce      json
// @Param        target_type  query  string  true  "Target type (asset or collection)"
// @Param        ids          query  string  true  "Comma-separated target ids (max 200)"
// @Success      200  {object}  map[string]int
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/counts [get]
func (h *Handler) threadCounts(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	targetType := r.URL.Query().Get(paramTargetType)
	if targetType != portaldomain.TargetTypeAsset && targetType != portaldomain.TargetTypeCollection && targetType != portaldomain.TargetTypeKnowledgePage {
		httpjson.WriteError(w, http.StatusBadRequest, "target_type must be asset, collection, or knowledge_page")
		return
	}
	ids := splitIDs(r.URL.Query().Get(paramIDs))
	// Reject (rather than silently truncate) an oversized id list: truncation
	// would drop badges for owned items past the cap with no signal. The badge
	// caller sends one page of ids, so hitting this means the client is wrong.
	if len(ids) > maxThreadCountIDs {
		httpjson.WriteError(w, http.StatusBadRequest, "too many ids")
		return
	}
	// Knowledge pages are org-shared, so every authenticated user sees their
	// feedback counts; only the owner-scoped asset/collection counts are filtered.
	if !h.userIsAdmin(user) && targetType != portaldomain.TargetTypeKnowledgePage {
		ids = h.filterOwnedTargets(r, targetType, ids, user)
	}

	counts, err := h.cfg.Threads.CountOpenByTargets(r.Context(), targetType, ids, h.external(user))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to count threads")
		return
	}
	if counts == nil {
		counts = map[string]int{}
	}
	httpjson.WriteJSON(w, http.StatusOK, counts)
}

// filterOwnedTargets returns the subset of ids the user owns.
func (h *Handler) filterOwnedTargets(r *http.Request, targetType string, ids []string, user *access.User) []string {
	if len(ids) == 0 {
		return ids
	}
	return h.access.OwnedTargetIDs(r.Context(), targetType, ids, user)
}

// splitIDs splits a comma-separated id list, trimming blanks.
func splitIDs(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// failWrite answers a write the store did not make: a change to the discussion
// of an archived work item is refused with why (#3575), and anything else
// failed as msg says.
func failWrite(w http.ResponseWriter, err error, msg string) {
	if o, ok := errors.AsType[*threads.OvertakenError](err); ok {
		writeOvertaken(w, o)
		return
	}
	for _, refusal := range []error{threads.ErrArchived, threads.ErrTopicClosed, threads.ErrOpensTopic} {
		if errors.Is(err, refusal) {
			httpjson.WriteError(w, http.StatusConflict, refusal.Error())
			return
		}
	}
	if refused, ok := errors.AsType[*threads.RefusedError](err); ok {
		httpjson.WriteError(w, refused.Status, refused.Msg)
		return
	}
	httpjson.WriteError(w, http.StatusInternalServerError, msg)
}

// --- access helpers ---

// loadThreadForRead loads the thread named in the path and verifies the caller
// may view its target. Returns (nil, nil) and writes an error on failure.
func (h *Handler) loadThreadForRead(w http.ResponseWriter, r *http.Request) (*access.User, *threads.Thread) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return nil, nil
	}
	thread, err := h.cfg.Threads.GetThread(r.Context(), r.PathValue(pathKeyID))
	if err != nil || h.hiddenFrom(user, thread) {
		httpjson.WriteError(w, http.StatusNotFound, errThreadNotFound)
		return nil, nil
	}
	if status, msg := h.threadRefusal(r, user, thread); status != 0 {
		httpjson.WriteError(w, status, msg)
		return nil, nil
	}
	return user, thread
}

// threadRefusal is threadTargetRefusal for a thread that was named: about a page
// or a project the caller cannot open it reads as no thread at all.
func (h *Handler) threadRefusal(r *http.Request, user *access.User, t *threads.Thread) (status int, msg string) {
	target, _ := threadreach.TargetOf(t)
	status, msg = h.threadTargetRefusal(r, user, target)
	if status == http.StatusNotFound && t.Place() != "" {
		msg = errThreadNotFound
	}
	return status, msg
}

// loadThreadForModerate loads the thread and verifies the caller may moderate
// it (thread author, target owner/editor, or admin).
func (h *Handler) loadThreadForModerate(w http.ResponseWriter, r *http.Request) (*access.User, *threads.Thread) {
	return h.loadThreadWhere(w, r, h.canModerateThread)
}

// loadThreadWhere loads the thread named in the path and verifies the caller
// passes may, writing the error and returning nils when they do not.
func (h *Handler) loadThreadWhere(w http.ResponseWriter, r *http.Request, may func(context.Context, *access.User, *threads.Thread) bool) (*access.User, *threads.Thread) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return nil, nil
	}
	thread, err := h.cfg.Threads.GetThread(r.Context(), r.PathValue(pathKeyID))
	if err != nil || h.hiddenFrom(user, thread) || h.standing(r.Context(), thread).Closed {
		httpjson.WriteError(w, http.StatusNotFound, errThreadNotFound)
		return nil, nil
	}
	if !may(r.Context(), user, thread) {
		httpjson.WriteError(w, http.StatusForbidden, "only the author, target owner, or an admin can modify this thread")
		return nil, nil
	}
	return user, thread
}

// external reports whether the user's persona is external (#2092), whose
// people see only shared threads (#2227).
func (h *Handler) external(user *access.User) bool {
	return user != nil && h.access != nil && h.access.Portal(user).External
}

// hiddenFrom reports whether a thread is one the user may not know exists: an
// internal thread, to a person of an external persona. It answers as a missing
// thread would.
func (h *Handler) hiddenFrom(user *access.User, t *threads.Thread) bool {
	return t.Visibility != threads.VisibilityShared && h.external(user)
}

// canAccessThreadTarget reports whether the user may read/author feedback on the
// given target, writing an HTTP error on denial. Standalone is open to any
// authenticated user; object targets require view access to the object. The
// decision is threadreach's, the same one that decides who a mention and a
// reply notify (#2512), so the two cannot disagree about who can open a target.
func (h *Handler) canAccessThreadTarget(w http.ResponseWriter, r *http.Request, user *access.User, t threadreach.Target) bool {
	status, msg := h.threadTargetRefusal(r, user, t)
	if status == 0 {
		return true
	}
	httpjson.WriteError(w, status, msg)
	return false
}

// threadTargetRefusal is the answer a caller who cannot reach the thread's
// target gets; status is 0 when the caller can reach it.
func (h *Handler) threadTargetRefusal(r *http.Request, user *access.User, t threadreach.Target) (status int, msg string) {
	outcome := h.reach.Decide(r.Context(), user, true, t.Kind, t.ID)
	if outcome == threadreach.Open {
		return 0, ""
	}
	return targetRefusal(t.Kind, outcome)
}

// targetRefusal is the answer a refused target read gets, by what the
// decision found and the kind of target it was about.
func targetRefusal(kind string, outcome threadreach.Outcome) (status int, msg string) {
	switch outcome {
	case threadreach.Missing:
		return http.StatusNotFound, missingTargetMsg[kind]
	case threadreach.Unavailable:
		return http.StatusServiceUnavailable, unavailableTargetMsg[kind]
	case threadreach.Failed:
		return http.StatusInternalServerError, "failed to check access to the target"
	case threadreach.BadTarget:
		return http.StatusBadRequest, errThreadScope
	default:
		return http.StatusForbidden, errAccessDenied
	}
}

var missingTargetMsg = map[string]string{
	portaldomain.TargetTypeAsset:         errAssetNotFound,
	portaldomain.TargetTypeCollection:    errCollectionNotFound,
	portaldomain.TargetTypePrompt:        "prompt not found",
	portaldomain.TargetTypeKnowledgePage: errKnowledgePageNotFoundMsg,
	portaldomain.TargetTypeProject:       "project not found",
}

var unavailableTargetMsg = map[string]string{
	portaldomain.TargetTypeAsset:         "assets not configured",
	portaldomain.TargetTypeCollection:    "collections not configured",
	portaldomain.TargetTypePrompt:        "prompts not configured",
	portaldomain.TargetTypeKnowledgePage: "knowledge pages not configured",
}

// canModerateThread reports whether the user may change a thread's status or
// delete it: the thread author, an admin, or an owner/editor of the target. On
// a page of a project, and in its topics, that is its author and the project's
// Leads (#3596): who writes knowledge elsewhere says nothing about its discussion.
func (h *Handler) canModerateThread(ctx context.Context, user *access.User, thread *threads.Thread) bool {
	if s := h.standing(ctx, thread); s.Closed || s.ProjectID != "" {
		return !s.Closed && (s.Leads || thread.AuthorID == user.UserID)
	}
	return h.access.CanModerateThread(ctx, user, thread)
}

func (h *Handler) userIsAdmin(user *access.User) bool {
	return h.access.IsAdmin(user)
}

// --- small helpers ---

// notATopic refuses, with true, what a topic is changed by elsewhere.
func notATopic(w http.ResponseWriter, t *threads.Thread) bool {
	if t.IsTopic() {
		httpjson.WriteError(w, http.StatusBadRequest, errTopicElsewhere)
	}
	return t.IsTopic()
}

// validAppendEventType limits client-authored events to conversational kinds;
// status/resolution and knowledge-link events are produced by the system.
func validAppendEventType(eventType string) bool {
	switch eventType {
	case threads.EventTypeComment, threads.EventTypeRating, threads.EventTypeApproval, threads.EventTypeRejection:
		return true
	default:
		return false
	}
}
