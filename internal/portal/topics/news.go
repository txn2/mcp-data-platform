package topics

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// What a person is told of in their Inbox about a project's topics. A reply is
// told to everyone who wrote in the topic, whatever they chose.
const (
	// newsAll is every new topic.
	newsAll = "all"
	// newsMine is the topics they take part in alone.
	newsMine = "mine"
)

// News is what the caller is told of.
type News struct {
	News string `json:"news" enums:"all,mine" example:"all"`
}

// Following is what the caller is told of, and how many others are told of a new
// topic.
type Following struct {
	News
	Others int `json:"others" example:"4"`
}

// chosenSQL is what each person of a project chose.
const chosenSQL = `SELECT email, news FROM project_topic_news WHERE project_id = $1`

// chosen is what each person chose, by their address in lower case.
func (s *Service) chosen(ctx context.Context, projectID string) (map[string]string, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, chosenSQL, projectID)
	if err != nil {
		return nil, fmt.Errorf("reading who is told of new topics: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var email, news string
		if err := rows.Scan(&email, &news); err != nil {
			return nil, fmt.Errorf("reading who is told of new topics: %w", err)
		}
		out[strings.ToLower(email)] = news
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading who is told of new topics: %w", err)
	}
	return out, nil
}

// toldOfNew is everyone who is told of a new topic of a project, by address: its
// Leads, unless they chose otherwise, and whoever chose to be. Each still opens
// the project now: somebody taken off its team is told nothing, whatever they
// chose.
func (s *Service) toldOfNew(ctx context.Context, projectID string) ([]string, error) {
	chose, err := s.chosen(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if s.cfg.Leads != nil {
		leads, err := s.cfg.Leads(ctx, projectID)
		if err != nil {
			return nil, fmt.Errorf("reading who leads a project: %w", err)
		}
		for _, email := range leads {
			if email = strings.ToLower(email); chose[email] == "" {
				chose[email] = newsAll
			}
		}
	}
	out := []string{}
	for email, news := range chose {
		if news == newsAll && s.cfg.Reach.CanOpen(ctx, email, aboutProject, projectID) {
			out = append(out, email)
		}
	}
	slices.Sort(out)
	return out, nil
}

// wroteSQL is everyone who wrote in a topic, whoever started it among them.
const wroteSQL = `SELECT DISTINCT LOWER(e.author_email) FROM portal_thread_events e
	WHERE e.thread_id = $1 AND e.deleted_at IS NULL AND e.event_type = '` + threads.EventTypeComment + `' AND e.author_email <> ''`

// Told is who is told of a message in a topic beside the people it names: of a
// new topic whoever follows the project's, of a reply everyone who wrote in it.
// Whoever sends the notice judges each of them once more.
func (s *Service) Told(ctx context.Context, t *threads.Thread, opened bool) ([]string, error) {
	if opened {
		return s.toldOfNew(ctx, t.ProjectID)
	}
	rows, err := s.cfg.DB.QueryContext(ctx, wroteSQL, t.ID)
	if err != nil {
		return nil, fmt.Errorf("reading who wrote in a topic: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return nil, fmt.Errorf("reading who wrote in a topic: %w", err)
		}
		out = append(out, email)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading who wrote in a topic: %w", err)
	}
	return out, nil
}

func (s *Service) followingOf(ctx context.Context, c caller) (*Following, error) {
	told, err := s.toldOfNew(ctx, c.project)
	if err != nil {
		return nil, err
	}
	out := &Following{News: News{News: newsMine}, Others: len(told)}
	if slices.Contains(told, c.email) {
		out.News.News, out.Others = newsAll, len(told)-1
	}
	return out, nil
}

// following answers what the caller is told of.
//
// @Summary      Read what I am told of a project's topics
// @Description  Whether the caller is told in their Inbox of every new topic of the project (all) or only of the topics they take part in (mine), and how many others are told of a new one. A Lead is told of every new topic until they choose otherwise, and nobody else is. A reply is told to everyone who wrote in the topic, and a message to the people it names, whatever they chose.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project ID"
// @Success      200  {object}  Following
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/following [get]
func (s *Service) following(w http.ResponseWriter, r *http.Request, c caller) {
	out, err := s.followingOf(r.Context(), c)
	if err != nil {
		failed(w, r, "what you are told of could not be read"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

const followSQL = `INSERT INTO project_topic_news (project_id, email, news) VALUES ($1, $2, $3)
	ON CONFLICT (project_id, email) DO UPDATE SET news = EXCLUDED.news, updated_at = NOW()`

// follow keeps what the caller is told of.
//
// @Summary      Choose what I am told of a project's topics
// @Description  Chooses whether the caller is told in their Inbox of every new topic of the project (all) or only of the topics they take part in (mine). It is each person's own choice, for one project.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Project ID"
// @Param        body  body  News    true  "all or mine"
// @Success      200  {object}  Following
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/following [put]
func (s *Service) follow(w http.ResponseWriter, r *http.Request, c caller) {
	var asked News
	if err := httpjson.DecodeBody(w, r, &asked, maxBody); err != nil {
		failed(w, r, "", refused(http.StatusBadRequest, "invalid request body"))
		return
	}
	var out *Following
	err := s.choose(r.Context(), c, asked.News)
	if err == nil {
		out, err = s.followingOf(r.Context(), c)
	}
	if err != nil {
		failed(w, r, "your choice could not be saved"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) choose(ctx context.Context, c caller, news string) error {
	if news != newsAll && news != newsMine {
		return refused(http.StatusBadRequest, "news is all or mine")
	}
	if c.email == "" {
		return refused(http.StatusBadRequest, "nothing can be sent to somebody without an address")
	}
	if _, err := s.cfg.DB.ExecContext(ctx, followSQL, c.project, c.email, news); err != nil {
		return fmt.Errorf("saving who is told of new topics: %w", err)
	}
	return nil
}
