package appdiagram

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func people(role string, names ...string) []FindingPart {
	out := make([]FindingPart, 0, len(names))
	for _, n := range names {
		out = append(out, FindingPart{Role: role, Label: n, ID: n})
	}
	return out
}

// The sentences are those of the approved mockup, word for word.
func TestUnwrittenMessage(t *testing.T) {
	tests := []struct {
		name             string
		readers, writers []string
		want             string
	}{
		{
			"one reads, one may write",
			[]string{"Weekly order summary"},
			[]string{"Confirm deliveries"},
			"“Weekly order summary” reads the table “monthly_totals”, but no part of this application is known to write it. “Confirm deliveries” may, because it chooses a table when it runs.",
		},
		{
			"nothing may write",
			[]string{"Weekly order summary"},
			nil,
			"“Weekly order summary” reads the table “monthly_totals”, but no part of this application writes it.",
		},
		{
			"two of each",
			[]string{"A", "B"},
			[]string{"C", "D"},
			"“A” and “B” read the table “monthly_totals”, but no part of this application is known to write it. “C” and “D” may, because they choose a table when they run.",
		},
		{
			"many are counted",
			[]string{"A", "B", "C"},
			[]string{"D", "E", "F", "G"},
			"“A”, “B” and 1 other read the table “monthly_totals”, but no part of this application is known to write it. “D”, “E” and 2 others may, because they choose a table when they run.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, unwrittenMessage(people(RoleReads, tt.readers...), "monthly_totals", people(RoleMayWrite, tt.writers...)))
		})
	}
	assert.Empty(t, named(nil))
}

func TestInOrder_EachPartOnce(t *testing.T) {
	same := FindingPart{Label: "A", ID: "2"}
	assert.Equal(t, []FindingPart{{Label: "A", ID: "1"}, same, {Label: "B", ID: "3"}},
		inOrder([]FindingPart{{Label: "B", ID: "3"}, same, {Label: "A", ID: "1"}, same}), "two of one name are two")
}

// A save that adds a reader of a table already reported finds nothing new.
func TestFindingKey(t *testing.T) {
	table := FindingPart{Role: RoleTable, Node: "table:orders/shop.t"}
	one := Finding{Kind: FindingUnwrittenTable, Node: table.Node, Parts: append(people(RoleReads, "A"), table)}
	two := Finding{Kind: FindingUnwrittenTable, Node: table.Node, Parts: append(people(RoleReads, "A", "B"), table)}
	assert.Equal(t, one.Key(), two.Key())
	lib := func(loaded int) Finding {
		return Finding{Kind: FindingLibraryVersion, Node: "script:a", Parts: []FindingPart{{Role: RoleLibrary, Node: "script:l", Version: 4, Loaded: loaded}}}
	}
	assert.NotEqual(t, lib(1).Key(), lib(2).Key())
}
