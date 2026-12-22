package attribute

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Usage is how many items use a group, by kind (#3206): the ones it was added
// to, and the ones it was not or no longer is that hold a value of one of its
// attributes, a retired one included.
type Usage struct {
	Added   map[string]int
	Holding map[string]int
}

// InUseError refuses the delete of a group items use, saying how many.
type InUseError struct{ Msg string }

func (e *InUseError) Error() string { return e.Msg }

// DeleteGroup deletes a group nothing uses, with its attributes and their
// options. An item that has the group, or holds a value of one of its
// attributes, refuses it; a group on every project is used only by the projects
// that hold a value.
func (s *Service) DeleteGroup(ctx context.Context, who Who, key string) error {
	if !who.Admin {
		return errAdmin
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return err
	}
	g := group(groups, key)
	if g == nil {
		return ErrNotFound
	}
	if err := locked(g); err != nil {
		return err
	}
	used, err := s.Repo.DeleteGroup(ctx, g.ID)
	if err != nil {
		return err
	}
	if words := used.words(g); words != "" {
		return &InUseError{Msg: words}
	}
	s.record(ctx, who, "delete_attribute_group", map[string]any{"group": g.Key, fieldLabel: g.Label})
	return nil
}

// words says how many items use g and how, and nothing when none does.
func (u Usage) words(g *Group) string {
	added, has := tally(u.Added, func(string) bool { return true })
	carried, everywhere := tally(u.Holding, g.everywhere)
	removed, still := tally(u.Holding, func(kind string) bool { return !g.everywhere(kind) })
	total := added + carried + removed
	if total == 0 {
		return ""
	}
	said := []string{}
	if added > 0 {
		said = append(said, has+plural(added, " has", " have")+" the group")
	}
	if carried > 0 {
		said = append(said, everywhere+plural(carried, " holds", " hold")+" a value")
	}
	if removed > 0 {
		said = append(said, still+" it was removed from still"+plural(removed, " holds", " hold")+" a value")
	}
	return fmt.Sprintf("%d %s it: %s. Clear them first, or retire its attributes to stop them being offered.",
		total, plural(total, "item uses", "items use"), strings.Join(said, ", and "))
}

// tally adds up the kinds of by that keep names, and says them: "14 projects
// and 2 sites".
func tally(by map[string]int, keep func(kind string) bool) (n int, words string) {
	said := []string{}
	inOrder := func(a, b string) int { return slices.Index(Kinds, a) - slices.Index(Kinds, b) }
	for _, kind := range slices.SortedFunc(maps.Keys(by), inOrder) {
		if by[kind] == 0 || !keep(kind) {
			continue
		}
		n += by[kind]
		said = append(said, fmt.Sprintf("%d %s%s", by[kind], strings.ReplaceAll(kind, "_", " "), plural(by[kind], "", "s")))
	}
	return n, strings.Join(said, " and ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
