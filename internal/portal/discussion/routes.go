package discussion

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/archivedwork"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

const (
	ofPagePath = "/api/v1/portal/threads/of-page"
	eventPath  = "/api/v1/portal/threads/{id}/events/{eventID}"
	maxBody    = 4 << 10
)

// ReactRequest gives or takes back one reaction.
type ReactRequest struct {
	Reaction string `json:"reaction" validate:"required" enums:"thumbs_up,celebrate,heart,smile,eyes,thanks" example:"thumbs_up"`
	// On gives the reaction; false takes it back.
	On bool `json:"on" example:"true"`
}

// Reactions are the reactions to one message.
type Reactions struct {
	Reactions []threads.Reaction `json:"reactions"`
}

// Revision is what a message said before it was changed.
type Revision struct {
	Body string `json:"body"`
	// Until is when it was changed to what came after.
	Until time.Time `json:"until"`
}

// Revisions are the earlier texts of a message, the latest first.
type Revisions struct {
	Revisions []Revision `json:"revisions"`
}

// Mount serves the routes behind wrap, the portal's authentication and areas.
func (s *Service) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	for pattern, h := range map[string]func(*http.Request) (any, error){
		"PUT " + eventPath + "/reaction":   s.putReaction,
		"GET " + eventPath + "/revisions":  s.getRevisions,
		"GET " + ofPagePath + "/files":     s.getFiles,
		"GET " + ofPagePath + "/following": s.getFollowing,
		"PUT " + ofPagePath + "/following": s.putFollowing,
	} {
		mux.Handle(pattern, wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answer(w, r, h) })))
	}
}

// answer runs h for a signed-in caller.
func answer(w http.ResponseWriter, r *http.Request, h func(*http.Request) (any, error)) {
	if access.GetUser(r.Context()) == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	out, err := h(r)
	if err == nil {
		httpjson.WriteJSON(w, http.StatusOK, out)
		return
	}
	if refused, ok := errors.AsType[*threads.RefusedError](err); ok {
		httpjson.WriteError(w, refused.Status, refused.Msg)
		return
	}
	if errors.Is(err, archivedwork.ErrArchived) {
		httpjson.WriteError(w, http.StatusConflict, archivedwork.ErrArchived.Error())
		return
	}
	reqlog.Failed(r, "a discussion request failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "this did not work; try again")
}

func messageID(r *http.Request) string { return r.PathValue("eventID") }

// message is a message the caller can read and that is still there.
func (s *Service) message(ctx context.Context, threadID, eventID string) (*threads.Thread, error) {
	t, err := s.thread(ctx, threadID)
	if err != nil {
		return nil, err
	}
	var there bool
	if err := s.cfg.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM portal_thread_events
		WHERE id = $1 AND thread_id = $2 AND deleted_at IS NULL AND event_type = '`+threads.EventTypeComment+`')`, eventID, threadID).Scan(&there); err != nil {
		return nil, fmt.Errorf("reading a message: %w", err)
	}
	if !there {
		return nil, errGone
	}
	return t, nil
}

// putReaction handles PUT /api/v1/portal/threads/{id}/events/{eventID}/reaction.
//
// @Summary      React to a message
// @Description  Gives the caller's reaction to a message, or takes it back with on false, and answers every reaction to it with who gave it. The reactions are thumbs_up, celebrate, heart, smile, eyes and thanks. Giving one twice changes nothing, and nobody is notified. The discussion of an archived work item refuses it with 409.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        id       path  string        true  "Thread ID"
// @Param        eventID  path  string        true  "Message ID"
// @Param        body     body  ReactRequest  true  "Reaction"
// @Success      200  {object}  Reactions
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/events/{eventID}/reaction [put]
func (s *Service) putReaction(r *http.Request) (any, error) {
	ctx := r.Context()
	t, err := s.message(ctx, r.PathValue("id"), messageID(r))
	if err != nil {
		return nil, err
	}
	if err := archivedwork.Page(ctx, s.cfg.DB, t.KnowledgePageID); err != nil {
		return nil, fmt.Errorf("reacting to a message: %w", err)
	}
	var req ReactRequest
	who, err := own(r, &req)
	if err != nil {
		return nil, err
	}
	got, err := s.react(ctx, messageID(r), who, req.Reaction, req.On)
	return Reactions{Reactions: got}, err
}

// own reads the body of a request about the caller themselves, and who they
// are: a caller without an address has nothing of their own to change.
func own(r *http.Request, into any) (who string, err error) {
	if err := httpjson.DecodeBody(nil, r, into, maxBody); err != nil {
		return "", &threads.RefusedError{Status: http.StatusBadRequest, Msg: "invalid request body"}
	}
	if who = caller(r.Context()); who == "" {
		return "", &threads.RefusedError{Status: http.StatusBadRequest, Msg: "the caller has no email address"}
	}
	return who, nil
}

// getRevisions handles GET /api/v1/portal/threads/{id}/events/{eventID}/revisions.
//
// @Summary      Read what a message said before
// @Description  The earlier texts of a message that was changed, the latest first, for whoever can read the message. None for one that was never changed; a deleted message answers 404.
// @Tags         Feedback
// @Produce      json
// @Param        id       path  string  true  "Thread ID"
// @Param        eventID  path  string  true  "Message ID"
// @Success      200  {object}  Revisions
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/events/{eventID}/revisions [get]
func (s *Service) getRevisions(r *http.Request) (any, error) {
	ctx := r.Context()
	if _, err := s.message(ctx, r.PathValue("id"), messageID(r)); err != nil {
		return nil, err
	}
	rows, err := s.cfg.DB.QueryContext(ctx, `SELECT body, created_at FROM portal_thread_event_revisions
		WHERE event_id = $1 ORDER BY created_at DESC, id DESC LIMIT 100`, messageID(r))
	if err != nil {
		return nil, fmt.Errorf("reading what a message said: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := Revisions{Revisions: []Revision{}}
	for rows.Next() {
		var v Revision
		if err := rows.Scan(&v.Body, &v.Until); err != nil {
			return nil, fmt.Errorf("reading what a message said: %w", err)
		}
		out.Revisions = append(out.Revisions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what a message said: %w", err)
	}
	return out, nil
}

// getFiles handles GET /api/v1/portal/threads/of-page/files.
//
// @Summary      List the files of an item
// @Description  Everything attached to the discussion of a project's epic, work item or page, or with project_id in the topics of a project, that is still there and the caller can open, the newest first, each once. A file stays when the comment it came with is deleted. folder is where the discussion's files are kept in the project's library, work_key starts the numbers of its work items, and leads says that the caller may delete what others wrote there. A page of no project answers 404.
// @Tags         Feedback
// @Produce      json
// @Param        knowledge_page_id  query  string  false  "The page, work item or epic, by id"
// @Param        project_id         query  string  false  "In its place, the project whose topics' files are listed"
// @Success      200  {object}  PageFiles
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/of-page/files [get]
func (s *Service) getFiles(r *http.Request) (any, error) {
	place := r.URL.Query().Get("knowledge_page_id")
	if project := r.URL.Query().Get("project_id"); project != "" && place == "" {
		place = threads.PlaceOfProject(project)
	}
	pg, err := s.opened(r.Context(), place)
	if err != nil {
		return nil, err
	}
	return s.pageFiles(r, pg, s.external(access.GetUser(r.Context())))
}

// getFollowing handles GET /api/v1/portal/threads/of-page/following.
//
// @Summary      Read who follows an item
// @Description  Who is told of new comments about a project's epic, work item or page: whoever made it, is assigned to it or wrote in its discussion, unless they stopped following, and whoever chose to follow. A person who left the project is not among them.
// @Tags         Feedback
// @Produce      json
// @Param        knowledge_page_id  query  string  true  "The page, work item or epic, by id"
// @Success      200  {object}  Following
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/of-page/following [get]
func (s *Service) getFollowing(r *http.Request) (any, error) {
	id := r.URL.Query().Get("knowledge_page_id")
	if _, err := s.ofPage(s.opened(r.Context(), id)); err != nil {
		return nil, err
	}
	return s.following(r.Context(), id)
}

// ofPage is what was found, when it is a page: a project is not followed here.
func (*Service) ofPage(pg *page, err error) (*page, error) {
	if err == nil && pg.id == "" {
		return nil, errGone
	}
	return pg, err
}

func (s *Service) following(ctx context.Context, pageID string) (Following, error) {
	who := caller(ctx)
	people, err := s.follows(ctx, pageID, who)
	return Following{Following: slices.Contains(people, who), People: people}, err
}

// putFollowing handles PUT /api/v1/portal/threads/of-page/following.
//
// @Summary      Follow an item, or stop
// @Description  The caller's own choice: following true tells them of new comments, false only of the ones that name them. It answers who follows the item now. An archived work item refuses it with 409.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        knowledge_page_id  query  string         true  "The page, work item or epic, by id"
// @Param        body               body   FollowRequest  true  "The choice"
// @Success      200  {object}  Following
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/of-page/following [put]
func (s *Service) putFollowing(r *http.Request) (any, error) {
	ctx := r.Context()
	pg, err := s.ofPage(s.writable(ctx, r.URL.Query().Get("knowledge_page_id")))
	if err != nil {
		return nil, err
	}
	var req FollowRequest
	who, err := own(r, &req)
	if err != nil {
		return nil, err
	}
	if err := s.follow(ctx, pg.id, who, req.Following); err != nil {
		return nil, err
	}
	return s.following(ctx, pg.id)
}
