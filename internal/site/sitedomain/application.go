package sitedomain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// UndoApplicationKind names the removal of an application's domain, whose
// subject is the domain.
const UndoApplicationKind = "application-domain"

// removed is the application a domain opened.
type removed struct {
	ID          string `json:"id"`
	Application string `json:"application"`
}

// removeApplication removes the domain of an application, which is an
// administrator's to do and to take back.
func (s *Service) removeApplication(ctx context.Context, actor sitesvc.Actor, d *site.Domain) (*Changed, error) {
	if err := s.Ops.RemoveDomain(ctx, actor, d.Hostname); err != nil {
		return nil, err
	}
	out := &Changed{}
	if s.Keep == nil || actor.Agent {
		return out, nil
	}
	var err error
	out.Undo, err = s.Keep(ctx, undo.Step{Kind: UndoApplicationKind, Subject: d.Hostname, By: actor.Email, Before: removed{d.ApplicationID, d.Application}})
	if err != nil {
		slog.ErrorContext(ctx, "sites: keeping the removal of a domain", "error", logsan.SanitizeForLog(err.Error()))
		out.Undo = nil
	}
	return out, nil
}

// MayRestoreApplication refuses everyone but administrators.
func (*Service) MayRestoreApplication(_ context.Context, actor sitesvc.Actor, _ string, _ json.RawMessage) error {
	if !actor.Admin {
		return undo.ErrNotAllowed
	}
	return nil
}

// RestoreApplication adds a removed domain to its application again, unless
// something else uses it now or the application is gone.
func (s *Service) RestoreApplication(ctx context.Context, actor sitesvc.Actor, host string, before json.RawMessage) error {
	var was removed
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("reading which application had the domain: %w", err)
	}
	a, err := s.Ops.Apps.GetByName(ctx, was.Application)
	if errors.Is(err, application.ErrNotFound) || err == nil && a.ID != was.ID {
		return undo.ErrChanged
	}
	if err != nil {
		return fmt.Errorf("reading the application: %w", err)
	}
	_, err = s.Ops.AddDomainWithRole(ctx, actor, sitesvc.DomainRequest{Hostname: host, Application: was.Application}, siteenv.DomainRole{})
	_, refused := errors.AsType[*sitesvc.RefusedError](err)
	if refused || errors.Is(err, site.ErrDomainTaken) {
		return undo.ErrChanged
	}
	return err
}
