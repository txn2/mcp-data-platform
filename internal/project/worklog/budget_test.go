package worklog

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

func TestPercentIsWholeOnlyOnceAllIsUsed(t *testing.T) {
	for _, c := range []struct{ used, of, want int64 }{{0, 0, 0}, {5, 0, 100}, {0, 8, 0}, {4, 8, 50}, {999, 1000, 99}, {8, 8, 100}, {12, 8, 150}} {
		assert.Equal(t, int(c.want), percent(big.NewRat(c.used, 1), big.NewRat(c.of, 1)), "%d of %d", c.used, c.of)
	}
}

func TestABudgetIsShownInTheUnitThereIs(t *testing.T) {
	bare, miles := &attribute.Attribute{Label: "Distance"}, &attribute.Attribute{Label: "Allowed", Unit: "miles"}
	assert.Equal(t, "miles", shownAs(bare, miles).Unit)
	assert.Empty(t, bare.Unit, "the field itself is as it was")
	assert.Equal(t, "Distance", shownAs(bare, miles).Label)
	assert.Same(t, miles, shownAs(miles, bare))
}
