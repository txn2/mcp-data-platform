// Package topics is the Discussions of a project (#3597): its topics, each a
// thread about the project with a title, a first message and flat replies.
//
// Who may call: anyone who can open the project, a Viewer included, and has the
// Feedback area; the portal's gate decides the second before a request comes
// here, and every route asks threadreach for the first, on every read. A topic
// of a project the caller cannot open is not there, nor is the project. A Lead
// of the project and an administrator change, pin and delete every topic, and a
// person the ones they started.
//
// The messages of a topic are written, changed, deleted and reacted to by the
// routes of every thread (feedbackapi, discussion), which refuse a reply to a
// closed one. Nothing of what is said goes in a log or in the audit log: they
// name the project and the topic by their ids.
package topics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Config is what the topics are read and changed with.
type Config struct {
	DB      *sql.DB
	Threads threads.ThreadStore
	// Reach decides who opens a project, for the caller and for each person who
	// is told of something.
	Reach *threadreach.Reach
	// Discussion adds the files and the reactions of messages, and says whether
	// the caller leads a project.
	Discussion threads.Discussion
	// Steps keeps what a change replaced. nil keeps nothing.
	Steps *undo.Steps
	// Leads are the addresses of a project's Leads, who are told of every new
	// topic until they choose otherwise.
	Leads func(ctx context.Context, projectID string) ([]string, error)
}

// Service serves the topics of projects.
type Service struct {
	cfg Config
	// write writes what a topic has in common with every other thread.
	write *feedbackapi.Handler
}

// New returns a Service over cfg.
func New(cfg Config) *Service { return &Service{cfg: cfg} }

const (
	topicsPath = "/api/v1/portal/projects/{id}/topics"
	topicPath  = topicsPath + "/{topic}"
)

// Register serves the routes on the portal's own mux, behind its sign-in and its
// areas, writing messages with write.
func (s *Service) Register(mux *http.ServeMux, write *feedbackapi.Handler) {
	s.write = write
	mux.HandleFunc("GET "+topicsPath+"/list", s.inProject(s.list))
	mux.HandleFunc("GET "+topicsPath+"/tags", s.inProject(s.tags))
	mux.HandleFunc("GET "+topicsPath+"/following", s.inProject(s.following))
	mux.HandleFunc("PUT "+topicsPath+"/following", s.inProject(s.follow))
	mux.HandleFunc("POST "+topicsPath, s.inProject(s.start))
	mux.HandleFunc("GET "+topicPath, s.onTopic(s.one))
	mux.HandleFunc("PATCH "+topicPath, s.onTopic(s.change))
	mux.HandleFunc("DELETE "+topicPath, s.onTopic(s.remove))
	mux.HandleFunc("PUT "+topicPath+"/work/{reference}", s.onTopic(s.linkWork))
	s.registerUndo()
}

// caller is who asks, for a project they open.
type caller struct {
	user *access.User
	// email is their address in lower case.
	email   string
	project string
	// leads is a Lead of the project or an administrator.
	leads bool
}

func callerOf(u *access.User, projectID string, leads bool) caller {
	return caller{user: u, email: strings.ToLower(u.Email), project: projectID, leads: leads}
}

// changes reports whether the caller may change or delete a topic: a Lead every
// one, anybody else their own.
func (c caller) changes(t *threads.Thread) bool { return c.leads || c.started(t) }

func (c caller) started(t *threads.Thread) bool { return c.user.Wrote(t.AuthorID, t.AuthorEmail) }

// The words of a refusal.
const (
	noProject = "project not found"
	noTopic   = "no topic by that id in this project"
	tryAgain  = "; try again"
)

// refused is a refusal with its status.
func refused(status int, msg string) error { return &threads.RefusedError{Status: status, Msg: msg} }

// inProject runs next for a caller who opens the project in the path.
func (s *Service) inProject(next func(http.ResponseWriter, *http.Request, caller)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := s.callerIn(r.Context(), r.PathValue("id"))
		if err != nil {
			failed(w, r, "the topics could not be read"+tryAgain, err)
			return
		}
		next(w, r, c)
	}
}

// callerIn is the caller on ctx in a project they open.
func (s *Service) callerIn(ctx context.Context, projectID string) (caller, error) {
	u := access.GetUser(ctx)
	if u == nil {
		return caller{}, refused(http.StatusUnauthorized, "authentication required")
	}
	switch s.cfg.Reach.Decide(ctx, u, true, aboutProject, projectID) {
	case threadreach.Open:
	case threadreach.Failed:
		return caller{}, errors.New("whether the project may be opened could not be checked")
	default:
		return caller{}, refused(http.StatusNotFound, noProject)
	}
	standing, err := s.cfg.Discussion.Standing(ctx, threads.PlaceOfProject(projectID))
	if err != nil {
		return caller{}, fmt.Errorf("whether the caller leads the project: %w", err)
	}
	if standing.Closed {
		return caller{}, refused(http.StatusNotFound, noProject)
	}
	return callerOf(u, projectID, standing.Leads), nil
}

// onTopic runs next for a caller who opens the project, with the topic in the
// path.
func (s *Service) onTopic(next func(http.ResponseWriter, *http.Request, caller, *threads.Thread)) http.HandlerFunc {
	return s.inProject(func(w http.ResponseWriter, r *http.Request, c caller) {
		t, err := s.topic(r.Context(), c, r.PathValue("topic"))
		if err != nil {
			failed(w, r, "the topic could not be read"+tryAgain, err)
			return
		}
		next(w, r, c, t)
	})
}

// topic is one of the project's topics.
func (s *Service) topic(ctx context.Context, c caller, id string) (*threads.Thread, error) {
	t, err := s.cfg.Threads.GetThread(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (t == nil || t.DeletedAt != nil || t.ProjectID != c.project) {
		return nil, refused(http.StatusNotFound, noTopic)
	}
	if err != nil {
		return nil, fmt.Errorf("reading a topic: %w", err)
	}
	return t, nil
}

// aboutProject is the target of a topic.
const aboutProject = "project"

// writes reports whether the caller on ctx makes work items in a project.
func writes(ctx context.Context, projectID string) bool {
	in := knowledgepage.Projects(ctx)
	return in.Err == nil && (in.All || slices.Contains(in.Writes, projectID))
}

// failed answers a refusal in its own words and anything else as doing, its cause
// in the log.
func failed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	if no, ok := errors.AsType[*threads.RefusedError](err); ok {
		httpjson.WriteError(w, no.Status, no.Msg)
		return
	}
	if no, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, no.Error())
		return
	}
	if errors.Is(err, threads.ErrTopicClosed) {
		httpjson.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	reqlog.Failed(r, "topics failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, doing)
}
