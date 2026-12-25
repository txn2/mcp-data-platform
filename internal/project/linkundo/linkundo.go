// Package linkundo takes an item out of a project so that it can be put back a
// few minutes later as it was (#3317). A site goes out with the access the
// project's team had to it, which the person taking it out may not be allowed to
// give, so putting it back is not the same as adding it.
package linkundo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// kindTakenOut is the undo of an item taken out of a project.
const kindTakenOut = "project_item_taken_out"

// Service takes items out and puts them back.
type Service struct {
	DB       *sql.DB
	Projects *project.Service
	Steps    *undo.Steps
	// Actor is the caller of a request.
	Actor func(ctx context.Context) (project.Actor, bool)
	// Access is what a project's team may do with a site, nil for nothing.
	// Stands reports whether that is still the site's to give: the same site,
	// with the owner it had. GiveBack gives it to them again.
	Access   func(ctx context.Context, projectID, site string) (json.RawMessage, error)
	Stands   func(ctx context.Context, site string, access json.RawMessage) (bool, error)
	GiveBack func(ctx context.Context, actor project.Actor, site string, access json.RawMessage) error
}

// Register names the restore. It is called while the server is put together.
func (s *Service) Register() {
	s.Steps.Register(kindTakenOut, undo.Route("POST", "/api/v1/portal/projects/{id}/items/take-out"), s.may, s.putBack)
}

// may lets a Member put back an item they may link now. A site they opened as
// part of the project's team is one: its access goes back with it, and putBack
// asks whether that still stands.
func (s *Service) may(ctx context.Context, by, item string, raw json.RawMessage) error {
	if err := MayChange(s.Projects, s.Actor, "linking an item")(ctx, by, item, raw); err != nil {
		return err
	}
	var was before
	if err := json.Unmarshal(raw, &was); err != nil {
		return fmt.Errorf("read what was taken out: %w", err)
	}
	actor, _ := s.Actor(ctx)
	if was.Access == nil && !s.Projects.MayLink(ctx, actor, was.Kind, item) {
		return undo.ErrNotAllowed
	}
	return nil
}

// Projects decides whether a person may change a project now.
type Projects interface {
	Open(ctx context.Context, actor project.Actor, id, role, what string) (*project.Opened, error)
}

// MayChange lets a Member of the project that a step names take it back. what
// is what taking it back does. The step holds the project under "project".
func MayChange(projects Projects, actorOf func(ctx context.Context) (project.Actor, bool), what string) undo.May {
	return func(ctx context.Context, _, _ string, raw json.RawMessage) error {
		var was struct {
			Project string `json:"project"`
		}
		if err := json.Unmarshal(raw, &was); err != nil {
			return fmt.Errorf("read which project it was: %w", err)
		}
		actor, ok := actorOf(ctx)
		if !ok {
			return undo.ErrNotAllowed
		}
		_, err := projects.Open(ctx, actor, was.Project, project.RoleMember, what)
		if errors.Is(err, project.ErrNotFound) || errors.Is(err, project.ErrNotAllowed) {
			return undo.ErrNotAllowed
		}
		return err
	}
}

type before struct {
	Project string          `json:"project"`
	Kind    string          `json:"kind"`
	Access  json.RawMessage `json:"access,omitempty"`
}

// TakeOut unlinks an item from a project and answers the ticket that puts it
// back. The item is out whatever becomes of the ticket: one that cannot be kept
// is logged, and there is none. Someone who may not link the item gets none.
func (s *Service) TakeOut(ctx context.Context, actor project.Actor, projectID, kind, item string) (*undo.Ticket, error) {
	was := before{Project: projectID, Kind: kind}
	if kind == project.KindSite {
		access, err := s.Access(ctx, projectID, item)
		if err != nil {
			return nil, err
		}
		was.Access = access
	}
	back := was.Access != nil || s.Projects.MayLink(ctx, actor, kind, item)
	if err := s.Projects.Unlink(ctx, actor, projectID, kind, item); err != nil {
		return nil, err
	}
	return s.ticket(ctx, actor.Email, item, was, back), nil
}

// ticket keeps what was before and answers what puts it back, nil when the
// person may not.
func (s *Service) ticket(ctx context.Context, by, item string, was before, back bool) *undo.Ticket {
	if !back {
		return nil
	}
	t, err := s.Steps.Keep(ctx, s.DB, undo.Step{Kind: kindTakenOut, Subject: item, By: by, Before: was})
	if err != nil {
		slog.WarnContext(ctx, "an item taken out of a project cannot be put back", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return t
}

func (s *Service) putBack(ctx context.Context, by, item string, raw json.RawMessage) error {
	var was before
	if err := json.Unmarshal(raw, &was); err != nil {
		return fmt.Errorf("read what was taken out: %w", err)
	}
	actor, ok := s.Actor(ctx)
	if !ok {
		return undo.ErrNotAllowed
	}
	if err := s.stillOut(ctx, was, item); err != nil {
		return err
	}
	if was.Access != nil {
		stands, err := s.Stands(ctx, item, was.Access)
		if err != nil {
			return err
		}
		if !stands {
			return undo.ErrChanged
		}
	}
	if err := s.Projects.Repo.AddLink(ctx, project.Link{ProjectID: was.Project, Kind: was.Kind, ItemID: item, LinkedBy: by}); err != nil {
		return err
	}
	if was.Access == nil {
		return nil
	}
	return s.GiveBack(ctx, actor, item, was.Access)
}

// stillOut is undo.ErrChanged for an item that was linked again since.
func (s *Service) stillOut(ctx context.Context, was before, item string) error {
	links, err := s.Projects.Repo.Links(ctx, []string{was.Project})
	if err != nil {
		return err
	}
	if slices.ContainsFunc(links, func(l project.Link) bool { return l.Kind == was.Kind && l.ItemID == item }) {
		return undo.ErrChanged
	}
	return nil
}
