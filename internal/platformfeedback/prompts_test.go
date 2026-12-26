package platformfeedback

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
)

func TestKindOf(t *testing.T) {
	for label, want := range map[string]string{
		feedbackprompt.LabelRefusal: "refusal", feedbackprompt.LabelMissing: "missing", feedbackprompt.LabelGate: "gate",
		feedbackprompt.PatternPrefix + "any": "pattern", "": "", "data-note": "",
	} {
		assert.Equal(t, want, KindOf(label), label)
	}
}
