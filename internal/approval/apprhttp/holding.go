package apprhttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprwaits"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
)

// Holding is the approval requests as people take them and hand them over
// (#3710).
func Holding(cfg Config, people apprwaits.People) holder.Kind {
	return holdable{cfg: cfg, people: people}
}

type holdable struct {
	cfg    Config
	people apprwaits.People
}

// Open implements holder.Kind: a request opens for whoever may read it on its
// page.
func (h holdable) Open(r *http.Request, id string) (*holder.Request, error) {
	actor := h.cfg.Actor(r)
	if actor == nil || actor.Email == "" || !portalperm.Admits(r.Context(), http.MethodGet, Prefix+"/{id}") {
		return nil, holder.ErrNotFound
	}
	ctx := r.Context()
	if _, err := h.cfg.Service.Get(ctx, *actor, id); err != nil {
		return nil, notFound(err)
	}
	// Who else needs a file is left out of what a reader is given, and who may
	// decide depends on it.
	req, err := h.cfg.Service.Store.Get(ctx, id)
	if err != nil {
		return nil, notFound(err)
	}
	out := &holder.Request{ID: req.ID, Ended: ended(req), MayDecide: approval.MayDecide(*actor, req)}
	asked, err := h.people.Read(ctx, *actor, []*approval.Request{req})
	if err != nil {
		return nil, fmt.Errorf("reading who a request waits on: %w", err)
	}
	out.Asked = asked[req.ID]
	return out, nil
}

func notFound(err error) error {
	if errors.Is(err, approval.ErrNotFound) {
		return holder.ErrNotFound
	}
	return fmt.Errorf("reading a request: %w", err)
}

// ended says how a request ended, "" while it waits.
func ended(r *approval.Request) string {
	switch {
	case r.Status == approval.StatusPending && (r.ExpiresAt == nil || r.ExpiresAt.After(time.Now())):
		return ""
	case r.Status == approval.StatusPending, r.Status == approval.StatusExpired:
		return "This request ran out, so there is nothing to decide."
	}
	return fmt.Sprintf("This request was decided: %s %s it.", r.DecidedBy, approval.Said(r.Status))
}

// Pending implements holder.Kind.
func (h holdable) Pending(ctx context.Context) ([]holder.Request, error) {
	all, err := h.cfg.Lists.Pending(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the requests that wait: %w", err)
	}
	asked, err := h.people.Read(ctx, approval.Actor{}, all)
	if err != nil {
		return nil, fmt.Errorf("reading who requests wait on: %w", err)
	}
	out := make([]holder.Request, 0, len(all))
	for _, r := range all {
		out = append(out, holder.Request{ID: r.ID, Asked: asked[r.ID]})
	}
	return out, nil
}

// Say implements holder.Kind.
func (h holdable) Say(ctx context.Context, id string) (title, path string, err error) {
	r, err := h.cfg.Service.Store.Get(ctx, id)
	if err != nil {
		return "", "", fmt.Errorf("reading a request: %w", err)
	}
	return approval.Describe(r), "/approvals/" + url.PathEscape(r.ID), nil
}
