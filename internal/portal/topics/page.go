package topics

import (
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// maxBody bounds the JSON of a request, as for every other thread.
const maxBody = 1 << 20

// Can is what the caller may do with a topic.
type Can struct {
	// Pin is for the Leads of the project.
	Pin bool `json:"pin"`
	// Change is for the Leads and whoever started it: its title and tags, whether
	// it is closed, which reply answers it, and deleting it.
	Change bool `json:"change"`
}

// Whole is one topic with everything said in it.
type Whole struct {
	Topic
	// Events are the first message, the replies, and when it was closed and
	// opened again, the oldest first. A deleted reply keeps its place without its
	// words.
	Events []threads.ThreadEvent `json:"events"`
	// Answer is the reply that answers it.
	Answer string `json:"answer,omitempty" example:"evt_5QYV0K3MZ1"`
	Work   []Work `json:"work"`
	Can    Can    `json:"can"`
}

// one answers a topic with everything said in it.
//
// @Summary      Read a topic
// @Description  One topic of a project's Discussions with everything said in it, its files and reactions among it, the oldest first; the reply that answers it; the work items made from it; and what the caller may do. A deleted reply keeps its place without its words. Reading it marks nothing; POST /portal/threads/{id}/read does. Its messages are written, changed, deleted and reacted to by the routes of /portal/threads/{id}/events.
// @Tags         Projects
// @Produce      json
// @Param        id     path  string  true  "Project ID"
// @Param        topic  path  string  true  "Topic ID"
// @Success      200  {object}  Whole
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/{topic} [get]
func (s *Service) one(w http.ResponseWriter, r *http.Request, c caller, t *threads.Thread) {
	out, err := s.whole(r, c, t)
	if err != nil {
		failed(w, r, "the topic could not be read"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) whole(r *http.Request, c caller, t *threads.Thread) (*Whole, error) {
	row, err := c.row(r.Context(), s.cfg.DB, t.ID)
	if err != nil {
		return nil, err
	}
	out := &Whole{Topic: *row, Can: Can{Pin: c.leads, Change: c.changes(t)}}
	if row.Answered {
		out.Answer = t.AnswerEventID
	}
	if out.Events, err = s.cfg.Threads.ListEvents(r.Context(), t.ID); err != nil {
		return nil, fmt.Errorf("reading what was said in a topic: %w", err)
	}
	if err := s.cfg.Discussion.Fill(r, out.Events); err != nil {
		return nil, fmt.Errorf("reading the files of a topic: %w", err)
	}
	if out.Work, err = workOf(r.Context(), s.cfg.DB, t.ID, c.project); err != nil {
		return nil, err
	}
	return out, nil
}

// NewTopic is a topic as it is started.
type NewTopic struct {
	Title string `json:"title" example:"Parking at Old Mill"`
	// Tags are free words, at most 10.
	Tags []string `json:"tags,omitempty" example:"booking"`
	// Body is the first message.
	Body string `json:"body" example:"The car park next door closes on January 1. What do we write on the page?"`
	// Format is how the message is read, markdown or plain.
	Format string `json:"format,omitempty" enums:"markdown,plain" example:"markdown"`
	// Attachments are the ids or the references of files in the resource library.
	Attachments []string `json:"attachments,omitempty" example:"3f0c9a52d1e84b7a"`
}

// start starts a topic.
//
// @Summary      Start a topic
// @Description  Starts a topic in a project's Discussions with its first message. Anyone who can open the project may, a Viewer included. The message takes files and names people and work items as every message of a discussion does. Its Leads, and whoever chose to be told of every new topic, are told, and the people the message names.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string    true  "Project ID"
// @Param        body  body  NewTopic  true  "The topic"
// @Success      201  {object}  Topic
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics [post]
func (s *Service) start(w http.ResponseWriter, r *http.Request, c caller) {
	var asked NewTopic
	if err := httpjson.DecodeBody(w, r, &asked, maxBody); err != nil {
		failed(w, r, "", refused(http.StatusBadRequest, "invalid request body"))
		return
	}
	title, err := titled(asked.Title)
	var tags []string
	if err == nil {
		tags, err = tagged(asked.Tags)
	}
	if err == nil && blank(asked.Body) && len(asked.Attachments) == 0 {
		err = refused(http.StatusBadRequest, "a topic needs a first message")
	}
	if err != nil {
		failed(w, r, "", err)
		return
	}
	made := s.write.Open(w, r, threads.Thread{
		Kind: threads.ThreadKindComment, TargetType: aboutProject, ProjectID: c.project, Title: title, Tags: tags,
		ValidationState: threads.ValidationStateNone, Visibility: threads.VisibilityInternal,
	}, feedbackapi.Written(asked.Body, asked.Format, asked.Attachments))
	if made == nil {
		return
	}
	row, err := c.row(r.Context(), s.cfg.DB, made.ID)
	if err != nil {
		failed(w, r, "the topic was posted, and could not be read"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusCreated, row)
}
