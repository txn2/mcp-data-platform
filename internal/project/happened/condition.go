package happened

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// Condition narrows a handler to some of what happens: State is Blocked.
type Condition struct {
	What string `json:"what" example:"State"`
	Is   string `json:"is" example:"Blocked"`
}

// What a condition can be about. Each is about the item, or the logbook, a change
// is of: one that has none does not meet it.
const (
	AboutState    = "State"
	AboutAssignee = "Assignee"
	AboutEpic     = "Epic"
	AboutLogbook  = "Logbook"
	AboutPriority = "Priority"
)

// About is every one of them.
var About = []string{AboutState, AboutAssignee, AboutEpic, AboutLogbook, AboutPriority}

const maxIs = 200

// CheckConditions is list with each part as it is kept, or why it is refused.
// All of them have to hold, so two about the same thing are refused: no change
// would meet both.
func CheckConditions(list []Condition) ([]Condition, error) {
	out := make([]Condition, 0, len(list))
	for _, c := range list {
		at := slices.IndexFunc(About, func(a string) bool { return strings.EqualFold(a, strings.TrimSpace(c.What)) })
		if at < 0 {
			return nil, fmt.Errorf("a condition is about one of %s", strings.Join(About, ", "))
		}
		c = Condition{What: About[at], Is: strings.TrimSpace(c.Is)}
		if c.Is == "" {
			return nil, fmt.Errorf("say what %s has to be", c.What)
		}
		if len(c.Is) > maxIs {
			return nil, errors.New("a condition has at most 200 characters")
		}
		if slices.ContainsFunc(out, func(o Condition) bool { return o.What == c.What }) {
			return nil, fmt.Errorf("two conditions are about %s, and a change has to meet both: keep one", c.What)
		}
		out = append(out, c)
	}
	return out, nil
}

// Meets reports whether a change meets every one of list.
func (h *Happened) Meets(list []Condition) bool {
	return !slices.ContainsFunc(list, func(c Condition) bool { return !h.fits(c) })
}

func (h *Happened) fits(c Condition) bool {
	switch c.What {
	case AboutLogbook:
		return h.logbook.Key != "" && isOne(c.Is, h.logbook.Key, h.logbook.Label)
	case AboutPriority:
		return isOne(c.Is, h.priority)
	}
	if h.Item == nil {
		return false
	}
	switch c.What {
	case AboutState:
		return isOne(c.Is, h.or(projectevent.OnState, h.Item.State))
	case AboutAssignee:
		who := h.or(projectevent.OnAssigned, h.Item.Assignee)
		return isOne(c.Is, who, nameIn(h.names, who))
	case AboutEpic:
		return h.inEpic(c.Is)
	}
	return false
}

// or is the value a change of that kind left behind, and for any other change
// what the item has now: an item that was closed since became Blocked all the
// same.
func (h *Happened) or(event, now string) string {
	if v, ok := h.After.(string); ok && h.Event == event {
		return v
	}
	return now
}

// inEpic is an item of the epic, or the epic itself, by its reference or title.
func (h *Happened) inEpic(is string) bool {
	if h.Event == projectevent.OnMoved {
		to, _ := h.After.(string)
		return isOne(is, to) || (h.Item.Epic != nil && h.Item.Epic.Title == to && isOne(is, h.Item.Epic.Reference))
	}
	if h.Item.Kind == projectevent.SubjectEpic {
		return isOne(is, h.Item.Reference, h.Item.Title)
	}
	return h.Item.Epic != nil && isOne(is, h.Item.Epic.Reference, h.Item.Epic.Title)
}

// isOne reports whether is names one of values, whatever its case, and with the
// spaces a name has where the key has none: To Do is todo.
func isOne(is string, values ...string) bool {
	plain := func(s string) string { return strings.ToLower(strings.NewReplacer(" ", "", "_", "").Replace(s)) }
	return slices.ContainsFunc(values, func(v string) bool { return v != "" && plain(v) == plain(is) })
}
