package waitson

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOn(t *testing.T) {
	mine := ByName(Owner, "site", "Dana@example.com")
	assert.True(t, mine.Is("dana@example.com"))
	assert.False(t, mine.Is("lee@example.com"))
	assert.False(t, ByName(Named, "", "").Is(""), "no address is nobody's")
	assert.Empty(t, mine.Queue)

	assert.Equal(t, On{People: []string{}, Why: Queue, Queue: Administrators}, InQueue())
	assert.Equal(t, "finance, operations", InQueue("finance", "operations").Queue)
	assert.False(t, InQueue().Is("dana@example.com"))
}

// TestSay is #3710: an agent is told in one sentence who a request waits on,
// that it is its own person where it is, and where it opens.
func TestSay(t *testing.T) {
	for says, on := range map[string]*On{
		"": nil,
		"It waits on the person you work for: give them the link.":         new(ByName(Named, "", "ann@example.com", "Sam@example.com")),
		"It waits on ann@example.com or bea@example.com.":                  new(ByName(Named, "", "ann@example.com", "bea@example.com")),
		"It waits on the administrators: any one of them decides it.":      new(InQueue()),
		"It waits on a group, finance, legal: any one of them decides it.": new(InQueue("finance", "legal")),
		"It waits on somebody else who may decide it.":                     {Why: Taken},
	} {
		if got := Say(on, "sam@example.com", ""); got != says {
			t.Errorf("Say = %q, want %q", got, says)
		}
	}
	if got := Say(new(InQueue()), "", "https://x"); got != "It waits on the administrators: any one of them decides it. The request opens at https://x" {
		t.Errorf("Say = %q", got)
	}
}
