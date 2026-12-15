package liquidblank

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestConditionsHandComparisonsToFilters(t *testing.T) {
	for in, want := range map[string]string{
		`{% if a == ";" %}`:                    `{% if (a | __same: ";") %}`,
		`{% if a != b and c contains "x" %}`:   `{% if (a | __differs: b) and (c | __holds: "x") %}`,
		`{% if a.b[0] < 3 or c >= d %}`:        `{% if (a.b[0] | __before: 3) or (c | __not_before: d) %}`,
		`{% elsif x > y %}`:                    `{% elsif (x | __after: y) %}`,
		`{% unless x <= y %}`:                  `{% unless (x | __not_after: y) %}`,
		`{% if x == blank %}`:                  `{% if blank == x %}`,
		`{% if x %}`:                           `{% if x %}`,
		`{% if x | size == 2 %}`:               `{% if x | size == 2 %}`,
		`{% case item.sep %}`:                  `{% case item.sep | __compared %}`,
		`{% when ";", a.b or "c" %}`:           `{% when (";" | __compared), (a.b | __compared) or ("c" | __compared) %}`,
		`{% when %}`:                           `{% when %}`,
		`{% when a, %}`:                        `{% when a, %}`,
		`{% raw %}{% if a == b %}{% endraw %}`: `{% raw %}{% if a == b %}{% endraw %}`,
		`{{ a == b }}`:                         `{{ a == b }}`,
		`{% if (a == b) %}`:                    `{% if ((a | __same: b)) %}`,
		`{% if a == ~ %}`:                      `{% if a == ~ %}`,
	} {
		assert.Equal(t, want, Conditions(in), in)
	}
	multi := "{% if x\n==\n\";\" %}"
	assert.Equal(t, strings.Count(multi, "\n"), strings.Count(Conditions(multi), "\n"), "the template keeps its lines")
}

// An operand with brackets and parentheses inside ends where its own nesting
// does, not at the first closing bracket.
func TestConditionsKeepNestedOperandsWhole(t *testing.T) {
	assert.Equal(t, `{% if (a[b[0]] | __same: c) %}`, Conditions(`{% if a[b[0]] == c %}`))
	assert.Equal(t, `{% if (a | __same: (b)) %}`, Conditions(`{% if a == (b) %}`))
}
