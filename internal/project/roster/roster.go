// Package roster is who is behind a project's team: a team names people and
// personas, and a persona is the people who hold it now (#3327).
package roster

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Person is someone who has signed in, with the personas they hold.
type Person struct {
	Email    string   `json:"email" example:"sam@example.com"`
	Name     string   `json:"name,omitempty" example:"Sam Ortiz"`
	Personas []string `json:"-"`
	// Out is someone who is on no team whatever names them: a person of an
	// external persona, or one an administrator gave no access.
	Out bool `json:"-"`
	// Closed is one an administrator gave no access.
	Closed bool `json:"-"`
}

// Read reads everyone who has signed in.
type Read func(ctx context.Context) ([]Person, error)

// Roster is the people of a deployment, by address and by persona.
type Roster struct {
	people map[string]Person
	behind map[string][]Person
}

// Of arranges people.
func Of(people []Person) *Roster {
	r := &Roster{people: map[string]Person{}, behind: map[string][]Person{}}
	for _, p := range people {
		p.Email = strings.ToLower(p.Email)
		r.people[p.Email] = p
		if p.Out {
			continue
		}
		for _, name := range p.Personas {
			r.behind[name] = append(r.behind[name], p)
		}
	}
	for name := range r.behind {
		slices.SortFunc(r.behind[name], byName)
	}
	return r
}

func byName(a, b Person) int {
	return cmp.Or(strings.Compare(strings.ToLower(cmp.Or(a.Name, a.Email)), strings.ToLower(cmp.Or(b.Name, b.Email))), strings.Compare(a.Email, b.Email))
}

// Everyone is who has signed in and is not Out, by name.
func (r *Roster) Everyone() []Person {
	out := make([]Person, 0, len(r.people))
	for _, p := range r.people {
		if !p.Out {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, byName)
	return out
}

// Behind is the people who hold a persona, by name.
func (r *Roster) Behind(persona string) []Person { return r.behind[persona] }

// Person is the person at an address. Someone who never signed in is their
// address and holds no persona.
func (r *Roster) Person(email string) Person {
	p, _ := r.Known(email)
	return p
}

// Known is Person, and whether they have signed in.
func (r *Roster) Known(email string) (Person, bool) {
	email = strings.ToLower(email)
	if p, ok := r.people[email]; ok {
		return p, true
	}
	return Person{Email: email}, false
}

// On is everyone the lines of a team let in, by name: the people named and the
// people of its personas, each once.
func (r *Roster) On(lines []project.Member) []Person {
	in := map[string]Person{}
	for _, m := range lines {
		if m.Email != "" {
			if p := r.Person(m.Email); !p.Out {
				in[p.Email] = p
			}
			continue
		}
		for _, p := range r.behind[m.Persona] {
			in[p.Email] = p
		}
	}
	out := make([]Person, 0, len(in))
	for _, p := range in {
		out = append(out, p)
	}
	slices.SortFunc(out, byName)
	return out
}
