package project

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// who is an actor as attributes know one.
func who(a Actor) attribute.Who { return attribute.Who(a) }

// attributesOf is a project's attribute groups as actor sees them.
func (s *Service) attributesOf(ctx context.Context, actor Actor, id string) (*attribute.Card, error) {
	if s.Attributes == nil {
		return &attribute.Card{Groups: []attribute.GroupView{}, Addable: []attribute.GroupRef{}}, nil
	}
	return s.Attributes.Of(ctx, who(actor), attribute.KindProject, id)
}

// shownInLists is, for each project actor opens, the attributes marked to
// show in lists.
func (s *Service) shownInLists(ctx context.Context, actor Actor, ids []string) (map[string][]attribute.View, error) {
	out := map[string][]attribute.View{}
	if s.Attributes == nil {
		return out, nil
	}
	views, err := s.Attributes.Views(ctx, who(actor), attribute.KindProject, ids)
	for id, groups := range views {
		out[id] = attribute.InLists(groups)
	}
	return out, err
}

// plan checks an edit of a project's attributes; planNew one of a project
// actor is about to make.
func (s *Service) plan(ctx context.Context, actor Actor, id string, in attribute.Edit) (*attribute.Planned, error) {
	if s.Attributes == nil {
		return noAttributes(in)
	}
	return s.Attributes.Plan(ctx, who(actor), attribute.KindProject, id, in)
}

func (s *Service) planNew(ctx context.Context, actor Actor, id string, in attribute.Edit) (*attribute.Planned, error) {
	if s.Attributes == nil {
		return noAttributes(in)
	}
	return s.Attributes.PlanNew(ctx, who(actor), attribute.KindProject, id, in)
}

// noAttributes is an edit on a deployment with no attributes: nothing, or
// refused.
func noAttributes(in attribute.Edit) (*attribute.Planned, error) {
	if in.Nothing() {
		return &attribute.Planned{}, nil
	}
	return nil, refused("this deployment has no attributes")
}

// AttributeLevels is what actor may do with each project's attributes: a
// Viewer reads them, a Member sets the ones readers see, and a Lead or an
// administrator sets them all and adds and removes groups.
func (s *Service) AttributeLevels(ctx context.Context, actor Actor, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	if len(ids) == 1 {
		a, err := s.seen(ctx, actor, ids[0])
		if errors.Is(err, ErrNotFound) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out[ids[0]] = attributeLevel(a.role, a.admin)
		return out, nil
	}
	list, err := s.List(ctx, actor, ListFilter{Status: StatusAny})
	if err != nil {
		return nil, err
	}
	roles := map[string]attribute.Level{}
	for _, p := range list {
		roles[p.ID] = attributeLevel(p.Role, actor.Admin)
	}
	for _, id := range ids {
		if l, ok := roles[id]; ok {
			out[id] = l
		}
	}
	return out, nil
}

func attributeLevel(role string, admin bool) attribute.Level {
	switch {
	case admin || role == RoleLead:
		return attribute.Manage
	case role == RoleMember:
		return attribute.Write
	case role == RoleViewer:
		return attribute.Read
	}
	return attribute.None
}

// EveryID is every project's id, whoever may open it.
func (s *Service) EveryID(ctx context.Context) ([]string, error) {
	all, err := s.Repo.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(all))
	for _, p := range all {
		out = append(out, p.ID)
	}
	return out, nil
}

// AttributeGroups is the attribute groups actor may use, for one kind of item
// or, with "", every kind.
func (s *Service) AttributeGroups(ctx context.Context, actor Actor, kind string) ([]attribute.Group, error) {
	if s.Attributes == nil {
		return []attribute.Group{}, nil
	}
	return s.Attributes.Definitions(ctx, who(actor), kind)
}

// AttributeFilter reads a caller's attribute filter.
func (s *Service) AttributeFilter(ctx context.Context, actor Actor, raw json.RawMessage) ([]attribute.Term, error) {
	if s.Attributes == nil {
		if _, err := noAttributes(attribute.Edit{Attributes: raw}); err != nil {
			return nil, err
		}
		return nil, nil
	}
	return s.Attributes.Filter(ctx, who(actor), raw)
}
