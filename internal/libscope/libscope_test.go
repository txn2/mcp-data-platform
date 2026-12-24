package libscope

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheListIsOne(t *testing.T) {
	var fromJSON []string
	require.NoError(t, json.Unmarshal([]byte(JSON), &fromJSON))
	assert.Equal(t, All(), fromJSON)
	for _, s := range All() {
		assert.True(t, Known(s))
		assert.Contains(t, Words, s)
	}
	assert.False(t, Known("team"))
	assert.False(t, Known(""))
}

func TestCheck(t *testing.T) {
	for _, tc := range []struct {
		scope, id string
		want      string
	}{
		{Global, "", ""},
		{Global, "x", "must be empty"},
		{Persona, "analyst", ""},
		{Persona, " ", "required for persona"},
		{Project, "prj_1", ""},
		{Project, "", "required for project"},
		{User, "sub", ""},
		{User, "", "required for user"},
		{"team", "x", "unknown scope"},
	} {
		err := Check(tc.scope, tc.id)
		if tc.want == "" {
			assert.NoError(t, err, "%+v", tc)
			continue
		}
		require.Error(t, err, "%+v", tc)
		assert.True(t, strings.Contains(err.Error(), tc.want), "%+v: %v", tc, err)
	}
}
