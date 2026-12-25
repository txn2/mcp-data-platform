package personaapi

import (
	"cmp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/people"
)

// maxFirst is how many of the people a change is about are named.
const maxFirst = 5

// Who is one person a change is about.
type Who struct {
	Email string `json:"email" example:"dana@example.com"`
	Name  string `json:"name" example:"Dana Scully"`
}

// Moved is who gets a persona by a change and who loses it.
type Moved struct {
	// Gain get it by the change and Lose do not have it any more. GainFirst
	// and LoseFirst are up to five of each, in the order of the members list.
	Gain      int   `json:"gain" example:"7"`
	GainFirst []Who `json:"gain_first"`
	Lose      int   `json:"lose" example:"0"`
	LoseFirst []Who `json:"lose_first"`
}

// heldIn is what each person holds in a draft, by address.
func (v *view) heldIn(d people.Draft) map[string][]string {
	out := make(map[string][]string, len(v.people))
	for _, e := range v.people {
		out[e.Email] = namesOf(d.Holds(e.Person()))
	}
	return out
}

// moved compares who holds a persona now with who holds it in next.
func (h *handler) moved(v *view, next map[string][]string, name string) Moved {
	var gain, lose []Member
	for _, e := range v.people {
		has, will := slices.Contains(v.held[e.Email], name), slices.Contains(next[e.Email], name)
		if has == will {
			continue
		}
		m := Member{Email: h.cfg.People.Resolver.PrimaryOf(e.Email), FirstName: e.FirstName, LastName: e.LastName}
		if will {
			gain = append(gain, m)
		} else {
			lose = append(lose, m)
		}
	}
	return Moved{Gain: len(gain), GainFirst: first(gain), Lose: len(lose), LoseFirst: first(lose)}
}

func first(all []Member) []Who {
	slices.SortFunc(all, byShownName)
	out := make([]Who, 0, maxFirst)
	for _, m := range all[:min(len(all), maxFirst)] {
		out = append(out, Who{Email: m.Email, Name: cmp.Or(strings.TrimSpace(m.FirstName+" "+m.LastName), m.Email)})
	}
	return out
}
