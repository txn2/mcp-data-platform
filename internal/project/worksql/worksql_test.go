package worksql

import (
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
