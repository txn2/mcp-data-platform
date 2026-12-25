// Package usecount counts what uses a group of attributes and says it in words,
// for the delete it refuses (#3206).
package usecount

import (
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

// Words says how many items use a group and how, and nothing when none does.
// everywhere are the kinds every item of which has the group, and order is the
// order the kinds are named in.
func (u Usage) Words(everywhere func(kind string) bool, order []string) string {
	added, has := tally(u.Added, order, func(string) bool { return true })
	carried, holds := tally(u.Holding, order, everywhere)
	removed, still := tally(u.Holding, order, func(kind string) bool { return !everywhere(kind) })
	total := added + carried + removed
	if total == 0 {
		return ""
	}
	said := []string{}
	if added > 0 {
		said = append(said, has+plural(added, " has", " have")+" the group")
	}
	if carried > 0 {
		said = append(said, holds+plural(carried, " holds", " hold")+" a value")
	}
	if removed > 0 {
		said = append(said, still+" it was removed from still"+plural(removed, " holds", " hold")+" a value")
	}
	return fmt.Sprintf("%d %s it: %s. Clear them first, or retire its attributes to stop them being offered.",
		total, plural(total, "item uses", "items use"), strings.Join(said, ", and "))
}

// tally adds up the kinds of by that keep names, and says them: "14 projects
// and 2 sites".
func tally(by map[string]int, order []string, keep func(kind string) bool) (n int, words string) {
	said := []string{}
	inOrder := func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) }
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
