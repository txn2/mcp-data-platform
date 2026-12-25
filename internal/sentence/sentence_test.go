package sentence

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFirst(t *testing.T) {
	for text, want := range map[string][2]string{
		"":                                   {"", ""},
		"Only one line":                      {"Only one line", ""},
		"Returns double. Seen twice.":        {"Returns double", "Seen twice."},
		"Is it so, really? Yes.":             {"Is it so, really?", "Yes."},
		"## Our stores\n\nThey open at ten.": {"Our stores", "They open at ten."},
		"Approx. ten stores are new. True.":  {"Approx. ten stores are new", "True."},
		"Version 1.2.3 is out now.":          {"Version 1.2.3 is out now", ""},
		strings.Repeat("ä", 200):             {strings.Repeat("ä", 169) + "…", strings.Repeat("ä", 200)},
	} {
		name, rest := First(text)
		assert.Equal(t, want, [2]string{name, rest}, text)
	}
}
