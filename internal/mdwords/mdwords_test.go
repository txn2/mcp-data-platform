package mdwords

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStart(t *testing.T) {
	for source, want := range map[string]string{
		"":                                       "",
		"The doors open at nine.\nSam has keys.": "The doors open at nine. Sam has keys.",
		"## What *I* found\n\nThe **desk** is":   "What I found The desk is",
		"Two things:\n\n- the desk\n- the `door`":                                 "Two things: the desk; the door",
		"1. First\n2. Second\n\nThen":                                             "First; Second Then",
		"- one\n\n  more of it\n- two":                                            "one; more of it; two",
		"I looked.\n\n| Room | Seats |\n| --- | --- |\n| A | 4 |\n\nThat is all.": "I looked. That is all.",
		"| Room |\n| --- |\n| A |":                                                "",
		"```sql\nselect 1\n  from t\n```":                                         "select 1 from t",
		"![desk.png](mcp:resource:3f0c)\n\nSee":                                   "desk.png See",
		"See [the plan](https://example.com/p).":                                  "See the plan.",
		"@dana(example.com) WEB-12 is done":                                       "@dana(example.com) WEB-12 is done",
	} {
		assert.Equal(t, want, Start(source, 200), source)
	}
	assert.Equal(t, "éé…", Start("éééé", 3))
	assert.Equal(t, "ééé", Start("ééé", 3))
	assert.Len(t, []rune(Start(strings.Repeat("a b ", most), 200)), 200)
}

func TestFirst(t *testing.T) {
	for source, want := range map[string]string{
		"":                                           "",
		" \n\n":                                      "",
		"The doors open at nine.\nSam has keys.":     "The doors open at nine.",
		"## What *I* found\n\nThe **desk** is":       "What I found",
		"- [ ] Call the `printer`\n- [x] Paid":       "Call the printer",
		"1. First\n2. Second":                        "First",
		"> Quoted\n\nmine":                           "Quoted",
		"![desk.png](mcp:resource:3f0c)\n\nSee":      "desk.png",
		"![](https://example.com/a.png)\n\nSee":      "See",
		"See [the plan](https://example.com/p).":     "See the plan.",
		"| Room | Seats |\n| --- | --- |\n| A | 4 |": "Room Seats",
		"```sql\n\nselect 1\n```":                    "select 1",
		"---\n\nAfter the line":                      "After the line",
		"<b>bold</b> move":                           "bold move",
		"5 \\* 3 and \\_name\\_":                     "5 * 3 and _name_",
		"@dana(example.com) WEB-12 is done":          "@dana(example.com) WEB-12 is done",
	} {
		assert.Equal(t, want, First(source, 160), source)
	}
	assert.Equal(t, "ééé…", First("éééé", 3))
	assert.Equal(t, "One two…", First("One two three", 8), "no space before the dots")
	long := First(strings.Repeat("é", most), 10)
	assert.Equal(t, strings.Repeat("é", 10)+"…", long)
}
