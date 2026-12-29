package sitetool

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSchema_IsClosedAndNamesWhatTheToolReads: an argument the tool does not
// have is refused rather than ignored (#3693), and each one the tool reads is
// declared, so that closing the schema refuses none of them.
func TestSchema_IsClosedAndNamesWhatTheToolReads(t *testing.T) {
	s := schema()
	assert.Equal(t, false, s["additionalProperties"])
	props, ok := s[keyProps].(map[string]any)
	require.True(t, ok)
	read := 0
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Input]()) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous || name == "" || name == "-" {
			continue
		}
		read++
		assert.Contains(t, props, name, "the tool reads %s and its schema does not declare it", name)
	}
	assert.Greater(t, read, 50)
}
