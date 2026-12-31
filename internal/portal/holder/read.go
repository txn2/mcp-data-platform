package holder

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Decider is a person who may decide a request.
type Decider struct {
	Email string `json:"email" example:"dana@example.com"`
	// Name is empty for a person without one.
	Name string `json:"name" example:"Dana Reyes"`
}

// deciders is who may decide the request, by name. The caller is internal, and
// every internal person sees the directory.
func (s *Service) deciders(a *asked) ([]Decider, error) {
	if !a.req.MayDecide {
		return nil, refuse(http.StatusForbidden, "Only somebody who may decide this request can hand it over.")
	}
	people, err := s.People(a.r.Context())
	if err != nil {
		return nil, fmt.Errorf("reading who can decide a request: %w", err)
	}
	out := []Decider{}
	if a.req.Ended != "" {
		return out, nil
	}
	for _, email := range a.req.Asked.All() {
		if p := people[email]; !p.External {
			out = append(out, Decider{Email: email, Name: p.Name})
		}
	}
	slices.SortStableFunc(out, func(x, y Decider) int {
		return strings.Compare(strings.ToLower(user.Shown(x.Name, x.Email)), strings.ToLower(user.Shown(y.Name, y.Email)))
	})
	return out, nil
}

// Holder is who a request waits on, and every change of who has it.
type Holder struct {
	// WaitsOn is absent for a request that ended.
	WaitsOn *waitson.On `json:"waits_on,omitempty"`
	// Changes are who took it, handed it over or put it back, the oldest first.
	Changes []holding.Change `json:"changes"`
	// Notified is whether the person it was handed to has a notice of it.
	Notified bool `json:"notified,omitempty"`
}

// holder reads who the request waits on now. The changes, with what one person
// wrote to another, are for whoever may decide it.
func (s *Service) holder(a *asked) (*Holder, error) {
	ctx, out := a.r.Context(), &Holder{Changes: []holding.Change{}}
	if a.req.Ended == "" {
		on := holding.Reading{Now: time.Now(), Show: s.days(ctx).Show}.On(a.me.Email, a.req.Asked)
		out.WaitsOn = &on
	}
	if !a.req.MayDecide {
		return out, nil
	}
	var err error
	if out.Changes, err = s.Store.History(ctx, a.kindName, a.req.ID); err != nil {
		return nil, fmt.Errorf("reading who had a request: %w", err)
	}
	return out, nil
}
