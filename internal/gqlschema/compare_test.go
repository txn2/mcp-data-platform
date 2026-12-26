package gqlschema

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func snapshot(t *testing.T, sdl string) Snapshot {
	t.Helper()
	s, err := Load(sdl)
	require.NoError(t, err)
	return Snapshot{Schema: s, Operations: Operations(s, DefaultNamespaceDepth)}
}

const before = `type Query { notes(customer: ID!): [Note] customer(id: ID!): Customer deals(filter: Filter): [Deal] stores: [String] }
type Mutation { closeDeal(id: ID!): Deal move(id: ID, to: Stage): Deal }
type Note { text: String author: String } type Customer { name: String! city: String } type Deal { id: ID }
input Filter { owner: ID parent: Filter } enum Stage { OPEN WON }`

const after = `type Query { notes(customer: ID!, from: String!): [Note] customer(id: ID!): Customer deals(filter: Filter): [Deal] stores: [String] tasks: [String] }
type Mutation { move(id: ID!, to: Stage): Deal }
type Note { text: String author: String } type Customer { name: String phone: String } type Deal { id: ID color: String }
input Filter { owner: ID! parent: Filter } enum Stage { OPEN LOST }`

// What a newer schema changes is said operation by operation, down to the
// types a value is made of (#3465).
func TestCompare(t *testing.T) {
	d := Compare(snapshot(t, before), snapshot(t, after))
	names := func(ops []Operation) []string {
		out := make([]string, 0, len(ops))
		for _, op := range ops {
			out = append(out, op.ID)
		}
		return out
	}
	assert.Equal(t, []string{"query:tasks"}, names(d.Added))
	assert.Equal(t, []string{"mutation:closeDeal"}, names(d.Removed))
	what := map[string][]string{}
	for _, c := range d.Changed {
		what[c.ID] = c.What
	}
	assert.Equal(t, map[string][]string{
		"query:notes":    {"“from” is new and needed"},
		"query:customer": {"“name” of the answer is String, before String!", "“city” was removed from the answer"},
		"query:deals":    {"in “filter”: “owner” is needed now"},
		"mutation:move":  {"“id” is needed now", "in “to”: the choice WON is gone", "in “to”: the choice LOST is new"},
	}, what)

	same := Compare(snapshot(t, before), snapshot(t, before))
	assert.Empty(t, same.Added)
	assert.Empty(t, same.Removed)
	assert.Empty(t, same.Changed)
	assert.Len(t, Compare(Snapshot{}, snapshot(t, before)).Added, 6, "with no schema before, everything is new")
}

func TestUses(t *testing.T) {
	notes, open := Operation{Path: []string{"notes"}}, Operation{Path: []string{"openDeals"}}
	nested := Operation{Path: []string{"customers", "search"}}
	for text, want := range map[string]bool{
		`query { notes(customer: "7") { text } }`: true, "query { notes { text } }": true, "Call `notes` first.": true,
		"Use query:notes.": true, "Read my notes about the customer.": false, "footnotes(1)": false, "": false,
	} {
		assert.Equal(t, want, notes.Uses(text), text)
	}
	assert.True(t, open.Uses("Ask for openDeals of the month."))
	assert.False(t, open.Uses("openDealsOld"))
	assert.True(t, nested.Uses(`{ customers { search(text: "a") { id } } }`))
	assert.False(t, nested.Uses(`{ stores { search(text: "a") { id } } }`))
	assert.False(t, Operation{}.Uses("x"))
}
