package attribute

import (
	"fmt"
	"slices"
)

// Merging is one option that becomes another as its attribute is saved: both
// by key.
type Merging struct {
	From string `json:"from" example:"building"`
	Into string `json:"into" example:"build"`
}

// Moved is the same by id, for what keeps the values.
type Moved struct{ From, Into string }

// mergeOptions takes the merged options out of a's and gives their spellings
// to the ones they become (#3519).
func mergeOptions(a *Attribute, merging []Merging) ([]Moved, error) {
	moved := make([]Moved, 0, len(merging))
	for _, m := range merging {
		src, dst := optionKeyed(a, m.From), optionKeyed(a, m.Into)
		if src == nil || dst == nil || src.ID == dst.ID {
			return nil, refused("name two different options of " + a.Label)
		}
		gone := *src
		*dst = withSpellings(*dst, gone)
		moved = append(moved, Moved{From: gone.ID, Into: dst.ID})
		a.Options = slices.DeleteFunc(a.Options, func(o Option) bool { return o.ID == gone.ID })
	}
	return moved, nil
}

func optionKeyed(a *Attribute, key string) *Option {
	at := slices.IndexFunc(a.Options, func(o Option) bool { return key != "" && o.Key == key })
	if at < 0 {
		return nil
	}
	return &a.Options[at]
}

const (
	maxHelp = 300
	maxUnit = 20
)

// textFits refuses a help text or a unit that is too long. One that was stored
// longer before there was a limit may stay as it is.
func textFits(a, old *Attribute) error {
	if len([]rune(a.Help)) > maxHelp && (old == nil || old.Help != a.Help) {
		return refused(fmt.Sprintf("Help is at most %d characters.", maxHelp))
	}
	if len([]rune(a.Unit)) > maxUnit && (old == nil || old.Unit != a.Unit) {
		return refused(fmt.Sprintf("Unit is at most %d characters.", maxUnit))
	}
	return nil
}
