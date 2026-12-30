package worksql

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAStatementNumbersItsValues(t *testing.T) {
	s := &Statement{Args: []any{"prj_1"}}
	assert.Empty(t, s.And())
	s.Where("w.epic_id = ", "kp_e", "")
	s.Keep("w.archived_at IS NULL")
	s.Where("w.number = ANY(", 42, ")")
	assert.Equal(t, " AND w.epic_id = $2 AND w.archived_at IS NULL AND w.number = ANY($3)", s.And())
	assert.Equal(t, "$4", s.Arg(10))
	assert.Equal(t, []any{"prj_1", "kp_e", 42, 10}, s.Args)
}

func TestTextIsSearchedAsItIsWritten(t *testing.T) {
	assert.Equal(t, `50\% \_off\\`, likeEscape(`50% _off\`))
	s := &Statement{}
	s.Text("  ")
	assert.Empty(t, s.And(), "no text narrows nothing")
	s.Text("web-42")
	assert.Equal(t, []any{"%web-42%", "WEB", 42}, s.Args, "a reference is read as one too")
	assert.Contains(t, s.And(), "OR (pr.work_key = $2 AND w.number = $3)")
}

// TestAStatementHoldsItsParts: each statement carries the conditions and the
// columns it was given. The gate of the module's SQL prepares every one.
func TestAStatementHoldsItsParts(t *testing.T) {
	st := &Statement{Args: []any{"prj_1"}}
	st.Where("w.number = ", 42, "")
	for name, got := range map[string]string{
		"items": ItemsSQL("pg.body", st, ItemOrder, " LIMIT 1"), "epics": EpicsSQL("pg.body", st, " LIMIT 1"),
	} {
		assert.Contains(t, got, "pg.body", name)
		assert.Contains(t, got, " AND w.number = $2", name)
		assert.NotContains(t, got, "%!", name)
	}
	assert.Contains(t, MatchingSQL(st), " AND w.number = $2")
	count := CountSQL(st)
	assert.Contains(t, count, " AND w.number = $2")
	assert.NotContains(t, count, "LATERAL", "a count joins only the values its conditions read")
	assert.Contains(t, OpenCountSQL(), State)
	assert.NotContains(t, OpenCountSQL(), "'"+Outcome+"'")
	assert.Contains(t, AtRiskSQL(), "'"+EpicDue+"'")
	assert.Contains(t, BesideSQL("MAX", "<"), "w.rank < $4")
	assert.Contains(t, EpicStatusSQL(), EpicStatus)
	assert.Contains(t, EpicOpenSQL(), Closed)
}

// TestValuesAreReadOnce (#3709): each value has the alias a statement names it
// by, from one read of what the item holds.
func TestValuesAreReadOnce(t *testing.T) {
	joined := Values("w.page_id", Held{Alias: "st", Attr: State}, Held{Alias: "due", Attr: Due})
	assert.Equal(t, 1, strings.Count(joined, "FROM item_attribute_values"))
	for _, want := range []string{
		"max(v.text_value) FILTER (WHERE v.attribute_id = 'atr_work_state') AS st,",
		"max(v.set_at) FILTER (WHERE v.attribute_id = 'atr_work_due') AS due_at",
		"(SELECT held.st AS text_value, held.st_at AS set_at) st",
		"v.item_id = w.page_id",
	} {
		assert.Contains(t, joined, want)
	}
}
