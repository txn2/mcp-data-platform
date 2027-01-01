package feedbackapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi/feedbacktrail"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Editing and deleting a message (#2514). Only the author edits; the author,
// the target's owner or editor, and an administrator delete. Only a comment
// event -- an opening message of a comment, question, correction or
// suggestion thread, and every reply -- can be changed: every other event
// records a decision and is refused, so an edit can never move a sign-off.

const (
	pathKeyEventID = "eventID"
	// auditKeyThread is the audit parameter naming the thread something was
	// done to.
	auditKeyThread   = "thread_id"
	auditKeyEvent    = "event_id"
	errEventsUnavail = "editing messages is not available"
	errEventNotFound = "message not found"
)

// editEventRequest is the body of PATCH /threads/{id}/events/{eventID}.
type editEventRequest struct {
	Body string `json:"body" validate:"required"`
	// Attachments are files to add to the message on a page of a project, as in
	// a new one. The ones it has stay.
	Attachments []string `json:"attachments,omitempty" example:"mcp:resource:3f0c9a52d1e84b7a"`
}

// deleteEventResponse reports a deleted message, and whether the thread went
// with it (an opening message nothing else followed).
type deleteEventResponse struct {
	EventID       string `json:"event_id"`
	Deleted       bool   `json:"deleted"`
	ThreadDeleted bool   `json:"thread_deleted"`
	// Undo brings the message back, and the thread that went with it.
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// editThreadEvent handles PATCH /api/v1/portal/threads/{id}/events/{eventID}.
//
// @Summary      Edit a message
// @Description  Replaces the text of a message the caller wrote. Only comment events (the opening message of a comment, question, correction or suggestion thread, and every reply) can be edited; an approval, rejection, rating, status change or validation result cannot. The previous text is kept, and read with GET .../revisions. The message keeps its format. attachments adds files on a page of a project, and so does a picture put in the text; a picture taken out of the text is no longer one of its files, and stays in Resources. With If-Match, the version of the message that was read, a message changed since refuses it with 409 and says when. A person the new text mentions who was not mentioned before is notified; nobody else is.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        id       path  string            true  "Thread ID"
// @Param        eventID  path  string            true  "Event ID"
// @Param        body     body  editEventRequest  true  "New text"
// @Param        If-Match  header  string  false  "Version of the message the change began from"
// @Success      200  {object}  threads.ThreadEvent
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/events/{eventID} [patch]
func (h *Handler) editThreadEvent(w http.ResponseWriter, r *http.Request) {
	c := h.loadEventForChange(w, r)
	if c == nil {
		return
	}
	user, thread, event := c.user, c.thread, c.event
	var req editEventRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, errInvalidRequestBody)
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "body is required")
		return
	}
	// A longer one from before there was a limit is saved unchanged.
	if body != strings.TrimSpace(event.Body) && tooLong(w, "message", body) {
		return
	}
	if !isAuthor(event, user) {
		httpjson.WriteError(w, http.StatusForbidden, "only the author of a message can edit it")
		return
	}
	files, ok := h.refile(w, r, c, body, req.Attachments)
	if !ok {
		return
	}
	body = files.Body
	mentions := h.resolveMentions(r.Context(), thread, body, user.Email)
	metadata, err := mention.ReplaceMentions(event.Metadata, mentions)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to read the message")
		return
	}
	edited, err := c.editor.EditEvent(r.Context(), threads.EventEdit{
		ThreadID: thread.ID, EventID: event.ID, Body: body, Metadata: metadata, EditorEmail: user.Email,
		Files: files.Files, Dropped: files.dropped,
	})
	h.auditMessage(r, c, "edit", err)
	if err != nil {
		writeEventChangeError(w, err)
		return
	}
	if added := newlyMentioned(mention.FromMetadata(event.Metadata), mentions); len(added) > 0 {
		h.notifyThreadEvent(r.Context(), threads.MessageNotice{
			Thread: thread, EventID: event.ID, ActorEmail: user.Email, Body: body,
			Mentioned: added, MentionsOnly: true,
		})
	}
	one := []threads.ThreadEvent{*edited}
	if !h.fill(w, r, one) {
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, one[0])
}

// refiled is what an edit makes of a message's files.
type refiled struct {
	threads.Attached
	dropped []string
}

// refile finds the files an edit adds and the pictures it takes out. It writes
// the refusal itself.
func (h *Handler) refile(w http.ResponseWriter, r *http.Request, c *eventChange, body string, references []string) (refiled, bool) {
	out := refiled{Body: body}
	before, after := threads.PlacedFiles(c.event.Body), threads.PlacedFiles(body)
	if len(references)+len(before)+len(after) == 0 {
		return out, true
	}
	now := []threads.ThreadEvent{*c.event}
	if !h.fill(w, r, now) {
		return out, false
	}
	var has []string
	for _, f := range now[0].Files {
		if slices.Contains(before, f.ResourceID) && !slices.Contains(after, f.ResourceID) {
			out.dropped = append(out.dropped, f.ResourceID)
			continue
		}
		has = append(has, f.ResourceID)
	}
	var ok bool
	out.Attached, ok = h.attach(w, r, c.thread.Place(), threads.Attaching{Body: body, References: references, Has: has})
	return out, ok
}

// deleteThreadEvent handles DELETE /api/v1/portal/threads/{id}/events/{eventID}.
//
// @Summary      Delete a message
// @Description  Deletes a message. Its author, the target's owner or editor, and an administrator may delete one; on a page of a project its author, a lead and an administrator. Its files stay in Resources: files_kept says how many the message had. Only comment events can be deleted. The thread shows the message as deleted in its place and no route returns its text; deleting the opening message of a thread nothing else followed deletes the thread. The first message of a topic answers 409: it is deleted with its topic. The answer's undo brings it back within 10 minutes, for whoever deleted it; a notification about it stays without its words.
// @Tags         Feedback
// @Produce      json
// @Param        id       path  string  true  "Thread ID"
// @Param        eventID  path  string  true  "Event ID"
// @Success      200  {object}  deleteEventResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/events/{eventID} [delete]
func (h *Handler) deleteThreadEvent(w http.ResponseWriter, r *http.Request) {
	c := h.loadEventForChange(w, r)
	if c == nil {
		return
	}
	user, thread, event := c.user, c.thread, c.event
	if !isAuthor(event, user) && !h.moderatesTarget(r, user, thread) {
		httpjson.WriteError(w, http.StatusForbidden, "only the author, the target owner, or an admin can delete this message")
		return
	}
	ticket := h.keepUndo(r.Context(), user, undoMessage, deleted{Thread: thread.ID, Event: event.ID, TargetType: thread.TargetType, TargetID: thread.TargetID(), Mine: isAuthor(event, user)})
	threadDeleted, err := c.editor.DeleteEvent(r.Context(), thread.ID, event.ID, user.Email)
	h.auditMessage(r, c, "delete", err)
	if err != nil {
		writeEventChangeError(w, err)
		return
	}
	h.retractThreadMessage(r.Context(), event.ID)
	httpjson.WriteJSON(w, http.StatusOK, deleteEventResponse{EventID: event.ID, Deleted: true, ThreadDeleted: threadDeleted, Undo: ticket})
}

// eventChange is a message a caller asked to change, with the thread it is
// in and the store that changes it.
type eventChange struct {
	user   *access.User
	thread *threads.Thread
	editor threads.EventEditor
	event  *threads.ThreadEvent
}

// loadEventForChange loads the thread the caller may read, and the message
// named in the path. It writes the refusal itself and returns nil on one.
func (h *Handler) loadEventForChange(w http.ResponseWriter, r *http.Request) *eventChange {
	editor, ok := h.cfg.Threads.(threads.EventEditor)
	if !ok {
		httpjson.WriteError(w, http.StatusServiceUnavailable, errEventsUnavail)
		return nil
	}
	user, thread := h.loadThreadForRead(w, r)
	if thread == nil {
		return nil
	}
	event, err := editor.GetEvent(r.Context(), thread.ID, r.PathValue(pathKeyEventID))
	if err != nil {
		writeEventChangeError(w, err)
		return nil
	}
	if event.EventType != threads.EventTypeComment {
		writeEventChangeError(w, threads.ErrEventNotEditable)
		return nil
	}
	if event.DeletedAt != nil {
		writeEventChangeError(w, threads.ErrEventDeleted)
		return nil
	}
	return &eventChange{user: user, thread: thread, editor: editor, event: event}
}

// moderatesTarget reports whether the user owns or edits the thread's target,
// or administers the platform: the people who may remove any message on it.
// Unlike CanModerateThread it does not admit the thread's author, whose right
// covers their own messages only.
func (h *Handler) moderatesTarget(r *http.Request, user *access.User, thread *threads.Thread) bool {
	asTarget := *thread
	asTarget.AuthorID = noAuthor
	return h.canModerateThread(r.Context(), user, &asTarget)
}

// noAuthor is an author id no caller signs in with, so the thread-author arm
// of CanModerateThread never admits anyone in moderatesTarget.
const noAuthor = "\x00"

// isAuthor reports whether the user wrote the event: the id they signed in
// with, or their address.
func isAuthor(e *threads.ThreadEvent, user *access.User) bool {
	return user.Wrote(e.AuthorID, e.AuthorEmail)
}

// newlyMentioned returns the addresses in now that before did not hold.
func newlyMentioned(before, now []string) []string {
	had := make(map[string]struct{}, len(before))
	for _, b := range before {
		had[strings.ToLower(b)] = struct{}{}
	}
	added := make([]string, 0, len(now))
	for _, n := range now {
		if _, ok := had[strings.ToLower(n)]; !ok {
			added = append(added, n)
		}
	}
	return added
}

// writeEventChangeError answers a refused or failed edit or delete.
func writeEventChangeError(w http.ResponseWriter, err error) {
	switch {
	case basedon.Write(w, err):
	case errors.Is(err, threads.ErrEventNotFound):
		httpjson.WriteError(w, http.StatusNotFound, errEventNotFound)
	case errors.Is(err, threads.ErrEventNotEditable), errors.Is(err, threads.ErrEventDeleted):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	default:
		failWrite(w, err, "failed to change the message")
	}
}

// auditMessage records a portal edit or delete as the manage_feedback call an agent
// would make. The parameters name the thread and the message, never the text:
// a deleted message's text is in no route, the audit log's among them.
func (h *Handler) auditMessage(r *http.Request, c *eventChange, action string, opErr error) {
	h.auditThread(r, c.user, action, map[string]any{auditKeyThread: c.thread.ID, auditKeyEvent: c.event.ID}, opErr)
}

// Undo is what a deleted thread or message is kept with, to be brought back.
type Undo struct {
	Steps *undo.Steps
	DB    undo.Execer
}

// The undo steps of a deleted thread and of a deleted message (#3307).
const (
	undoThread  = "feedback-thread"
	undoMessage = "feedback-message"
	// undoChange is a changed status, a request to confirm that it is fixed,
	// or a yes to one (#3306).
	undoChange = "feedback-change"
)

// deleted is what a step needs to bring one back: where it was, never what it
// said.
type deleted struct {
	Thread     string `json:"thread"`
	Event      string `json:"event,omitempty"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id,omitempty"`
	// Mine is set when the person deleted what they wrote themselves.
	Mine bool `json:"mine,omitempty"`
}

// on is a thread that nobody asking wrote, about what this one was about.
func (d deleted) on() *threads.Thread {
	t := &threads.Thread{TargetType: d.TargetType, AuthorID: noAuthor}
	switch d.TargetType {
	case portaldomain.TargetTypeAsset:
		t.AssetID = d.TargetID
	case portaldomain.TargetTypeCollection:
		t.CollectionID = d.TargetID
	case portaldomain.TargetTypePrompt:
		t.PromptID = d.TargetID
	case portaldomain.TargetTypeKnowledgePage:
		t.KnowledgePageID = d.TargetID
	case portaldomain.TargetTypeProject:
		t.ProjectID = d.TargetID
	}
	return t
}

func (h *Handler) registerUndo() {
	store, ok := h.cfg.Threads.(threads.Restorer)
	if !ok || h.cfg.Undo.Steps == nil {
		return
	}
	h.cfg.Undo.Steps.Register(undoThread, undo.Route(http.MethodDelete, "/api/v1/portal/threads/{id}"), h.mayRestore, restore(func(ctx context.Context, d deleted, _ string) error {
		return store.RestoreThread(ctx, d.Thread)
	}))
	h.cfg.Undo.Steps.Register(undoMessage, undo.Route(http.MethodDelete, "/api/v1/portal/threads/{id}/events/{eventID}"), h.mayRestore, restore(func(ctx context.Context, d deleted, by string) error {
		return store.RestoreEvent(ctx, d.Thread, d.Event, by)
	}))
	if undoer, ok := h.cfg.Threads.(threads.StatusUndoer); ok {
		h.cfg.Undo.Steps.Register(undoChange, undo.Route(http.MethodPatch, "/api/v1/portal/threads/{id}"), h.mayTakeBack, restore(func(ctx context.Context, d deleted, _ string) error {
			return h.takeBack(ctx, undoer, d)
		}))
	}
}

// takeBack undoes the caller's own change, as the change's own route does.
func (h *Handler) takeBack(ctx context.Context, undoer threads.StatusUndoer, d deleted) error {
	user := access.GetUser(ctx)
	_, err := undoer.UndoStatusChange(ctx, threads.StatusUndo{
		ThreadID: d.Thread, EventID: d.Event, ActorID: user.UserID, ActorEmail: user.Email, Now: now(),
	})
	if r, ok := undo.Request(ctx); ok {
		undo.Recorded(ctx)
		h.auditThread(r, user, "undo_status", map[string]any{auditKeyThread: d.Thread, auditKeyEvent: d.Event}, err)
	}
	if errors.Is(err, threads.ErrUndoSuperseded) || errors.Is(err, threads.ErrEventNotFound) {
		return undo.ErrChanged
	}
	if errors.Is(err, threads.ErrUndoExpired) {
		return undo.ErrNotThere
	}
	if err != nil {
		return fmt.Errorf("undoing the change: %w", err)
	}
	h.withdrawStatus(ctx, d.Event)
	return nil
}

// deletedOf is where an event of a thread is, for its undo step.
func deletedOf(t *threads.Thread, event string) deleted {
	return deleted{Thread: t.ID, Event: event, TargetType: t.TargetType, TargetID: t.TargetID()}
}

// opens reads a step and who asks for it, who still has to be able to open what
// it was said about.
func (h *Handler) opens(ctx context.Context, before json.RawMessage) (d deleted, user *access.User, err error) {
	if err := json.Unmarshal(before, &d); err != nil {
		return d, nil, fmt.Errorf("reading what was deleted: %w", err)
	}
	if user = access.GetUser(ctx); user == nil || h.reach.Decide(ctx, user, true, d.TargetType, d.TargetID) != threadreach.Open {
		return d, nil, undo.ErrNotAllowed
	}
	return d, user, nil
}

// mayRestore lets the person who deleted it, while they could delete it now:
// what they wrote themselves, or what is said about something of theirs.
func (h *Handler) mayRestore(ctx context.Context, _, _ string, before json.RawMessage) error {
	d, user, err := h.opens(ctx, before)
	if err == nil && !d.Mine && !h.canModerateThread(ctx, user, d.on()) {
		return undo.ErrNotAllowed
	}
	return err
}

// mayTakeBack lets the person who changed the status of a thread, or answered
// that it is fixed, while they could do that now.
func (h *Handler) mayTakeBack(ctx context.Context, _, _ string, before json.RawMessage) error {
	d, user, err := h.opens(ctx, before)
	if err != nil {
		return err
	}
	thread, err := h.cfg.Threads.GetThread(ctx, d.Thread)
	if errors.Is(err, sql.ErrNoRows) || err == nil && thread == nil {
		return undo.ErrChanged
	}
	if err != nil {
		return fmt.Errorf("reading the thread: %w", err)
	}
	if !h.canChangeStatus(ctx, user, thread) {
		return undo.ErrNotAllowed
	}
	return nil
}

// restore brings something back for the person who deleted it.
func restore(bring func(context.Context, deleted, string) error) undo.Restore {
	return func(ctx context.Context, by, _ string, before json.RawMessage) error {
		var d deleted
		if err := json.Unmarshal(before, &d); err != nil {
			return fmt.Errorf("reading what was deleted: %w", err)
		}
		err := bring(ctx, d, by)
		if errors.Is(err, threads.ErrRestoreChanged) || errors.Is(err, threads.ErrArchived) {
			return undo.ErrChanged
		}
		if err != nil {
			return fmt.Errorf("bringing it back: %w", err)
		}
		return nil
	}
}

// keepUndo keeps the step before the delete, so that whatever is deleted can
// come back; a step whose delete failed finds nothing to restore. Without a
// step the delete still happens.
func (h *Handler) keepUndo(ctx context.Context, user *access.User, kind string, d deleted) *undo.Ticket {
	if _, ok := h.cfg.Threads.(threads.Restorer); !ok || h.cfg.Undo.Steps == nil || user.Email == "" {
		return nil
	}
	t, err := h.cfg.Undo.Steps.Keep(ctx, h.cfg.Undo.DB, undo.Step{Kind: kind, Subject: d.Thread, By: user.Email, Before: d})
	if err != nil {
		slog.ErrorContext(ctx, "a delete cannot be undone", logKeyError, logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return t
}

// tooLong refuses a text over threads.MaxMessage characters, naming it.
func tooLong(w http.ResponseWriter, field, text string) bool {
	n := utf8.RuneCountInString(text)
	if n <= threads.MaxMessage {
		return false
	}
	httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("the %s has %d characters; at most %d are allowed", field, n, threads.MaxMessage))
	return true
}

// Undoing a status change (#2532): the person who changed a thread's status
// takes it back within threads.StatusUndoWindow, before anyone else adds to
// the thread. The status is restored and the line the change wrote removed;
// the change's notice, held for the window, is withdrawn (#2908), so nobody
// is told of either, and the audit log records both.

// now is the clock an undo is measured by; a test replaces it.
var now = time.Now

// undoStatusResponse is the thread after an undo.
type undoStatusResponse struct {
	ThreadID string `json:"thread_id"`
	Status   string `json:"status"`
}

// undoStatusChange handles POST /api/v1/portal/threads/{id}/events/{eventID}/undo.
//
// @Summary      Undo a status change
// @Description  Restores the status a status change replaced and removes the line it wrote, as if the change never happened; a request to validate and a validation (validated) are undone the same way. Only the person who made the change, within 10 minutes of it, and only until someone else adds an event to the thread. The change's notice, held for those 10 minutes, is withdrawn, so nobody is told of either; the audit log records the change and the undo.
// @Tags         Feedback
// @Produce      json
// @Param        id       path  string  true  "Thread ID"
// @Param        eventID  path  string  true  "The status change event's ID"
// @Success      200  {object}  undoStatusResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/events/{eventID}/undo [post]
func (h *Handler) undoStatusChange(w http.ResponseWriter, r *http.Request) {
	undoer, ok := h.cfg.Threads.(threads.StatusUndoer)
	if !ok {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "undoing a status change is not available")
		return
	}
	user, thread := h.loadThreadForRead(w, r)
	if thread == nil || notATopic(w, thread) {
		return
	}
	eventID := r.PathValue(pathKeyEventID)
	restored, err := undoer.UndoStatusChange(r.Context(), threads.StatusUndo{
		ThreadID: thread.ID, EventID: eventID, ActorID: user.UserID, ActorEmail: user.Email, Now: now(),
	})
	h.auditThread(r, user, "undo_status", map[string]any{auditKeyThread: thread.ID, auditKeyEvent: eventID}, err)
	if err != nil {
		writeUndoError(w, err)
		return
	}
	h.withdrawStatus(r.Context(), eventID)
	httpjson.WriteJSON(w, http.StatusOK, undoStatusResponse{ThreadID: thread.ID, Status: restored})
}

// writeUndoError answers a refused or failed undo.
func writeUndoError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, threads.ErrEventNotFound):
		httpjson.WriteError(w, http.StatusNotFound, errEventNotFound)
	case errors.Is(err, threads.ErrUndoNotAuthor):
		httpjson.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, threads.ErrUndoNotStatus), errors.Is(err, threads.ErrUndoExpired), errors.Is(err, threads.ErrUndoSuperseded):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	default:
		failWrite(w, err, "failed to undo the status change")
	}
}

// auditThread records a portal change to a thread as the manage_feedback
// call an agent would make: a status change and its undo (#2532). The
// parameters name the thread and the statuses, never text.
func (h *Handler) auditThread(r *http.Request, user *access.User, action string, params map[string]any, opErr error) {
	h.Audit(r, user, action, params, opErr)
}

// Audit is auditThread for the routes of a project's topics.
func (h *Handler) Audit(r *http.Request, user *access.User, action string, params map[string]any, opErr error) {
	feedbacktrail.Trail{Audit: h.cfg.Audit, PersonaName: h.cfg.PersonaName}.Record(r, user, action, params, opErr)
}
