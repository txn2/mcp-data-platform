package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckLimits(t *testing.T) {
	text := func(n int) string { return strings.Repeat("ü", n) }
	tags := func(names ...string) json.RawMessage {
		out, err := json.Marshal(names)
		require.NoError(t, err)
		return out
	}
	facts := func(v string) json.RawMessage { return json.RawMessage(`{"owner":"` + v + `"}`) }
	note := func(title string) json.RawMessage {
		return json.RawMessage(`[{"id":"n1","title":"` + title + `","content":"` + text(3000) + `"}]`)
	}
	for name, c := range map[string]struct {
		aspect    AspectName
		was, next json.RawMessage
		refused   string
	}{
		"a tag of 50 letters":             {AspectTags, nil, tags(text(MaxTag)), ""},
		"a longer tag":                    {AspectTags, tags("pii"), tags("pii", text(MaxTag+1)), "A tag has 51 characters. It can have at most 50"},
		"one that was there already":      {AspectTags, tags(text(80)), tags(text(80), "pii"), ""},
		"one that grows":                  {AspectTags, tags(text(80)), tags(text(81)), "A tag has 81 characters"},
		"a fact":                          {AspectCustomProperties, nil, facts(text(MaxFactValue)), ""},
		"a longer fact":                   {AspectCustomProperties, nil, facts(text(MaxFactValue + 1)), `The fact "owner" has 501 characters`},
		"a note may be long":              {AspectContextDocuments, nil, note(text(MaxNoteTitle)), ""},
		"but not its title":               {AspectContextDocuments, nil, note(text(MaxNoteTitle + 1)), "The title of a note has 201 characters"},
		"a description has another limit": {AspectDescription, nil, json.RawMessage(`"` + text(9000) + `"`), ""},
		"nothing is left":                 {AspectTags, tags(text(80)), nil, ""},
	} {
		err := CheckLimits(c.aspect, c.was, c.next)
		if c.refused == "" {
			assert.NoError(t, err, name)
			continue
		}
		require.ErrorIs(t, err, ErrInvalidAspect, name)
		assert.ErrorContains(t, err, c.refused, name)
	}
	assert.Error(t, CheckLimits(AspectTags, nil, json.RawMessage(`{"no":"list"}`)))
	assert.Error(t, CheckLimits(AspectTags, json.RawMessage(`{"no":"list"}`), tags("pii")))
}
