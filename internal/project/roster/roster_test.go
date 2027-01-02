package roster

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/project"
)

func addresses(people []Person) []string {
	out := make([]string, 0, len(people))
	for _, p := range people {
		out = append(out, p.Email)
	}
	return out
}

func staff() *Roster {
	return Of([]Person{
		{Email: "Sam@Example.com", Name: "Sam Ortiz", Personas: []string{"analyst", "editor"}},
		{Email: "kim@example.com", Name: "adele Kim", Personas: []string{"analyst"}},
		{Email: "bo@example.com", Personas: []string{"analyst"}},
		{Email: "guest@example.org", Name: "Guest", Personas: []string{"analyst"}, Out: true},
		{Email: "left@example.com", Name: "Left", Personas: []string{"editor"}, Out: true, Closed: true},
	})
}

func TestAPersonaIsThePeopleWhoHoldIt(t *testing.T) {
	r := staff()
	assert.Equal(t, []string{"kim@example.com", "bo@example.com", "sam@example.com"}, addresses(r.Behind("analyst")), "by name, whatever its case, without who is out")
	assert.Equal(t, []string{"sam@example.com"}, addresses(r.Behind("editor")))
	assert.Empty(t, r.Behind("nobody-holds-it"))
}

func TestAPersonIsFoundWhateverTheCaseOfTheAddress(t *testing.T) {
	r := staff()
	p, known := r.Known("SAM@example.com")
	assert.True(t, known)
	assert.Equal(t, "Sam Ortiz", p.Name)
	p, known = r.Known("New@Example.com")
	assert.False(t, known)
	assert.Equal(t, Person{Email: "new@example.com"}, p)
	assert.True(t, r.Person("left@example.com").Closed, "someone without access is known")
}

func TestATeamIsEachPersonOnce(t *testing.T) {
	got := staff().On([]project.Member{
		{Persona: "analyst"},
		{Email: "Sam@example.com"},
		{Persona: "editor"},
		{Email: "new@example.com"},
		{Email: "guest@example.org"},
		{Email: "left@example.com"},
	})
	assert.Equal(t, []string{"kim@example.com", "bo@example.com", "new@example.com", "sam@example.com"}, addresses(got),
		"those named before they signed in are on it, and nobody who is out, even when named")
	assert.Empty(t, staff().On(nil))
}

func TestEveryoneIsWhoIsNotOut(t *testing.T) {
	assert.Equal(t, []string{"kim@example.com", "bo@example.com", "sam@example.com"}, addresses(staff().Everyone()), "by name, without who is out or closed")
	assert.Empty(t, Of(nil).Everyone())
}
