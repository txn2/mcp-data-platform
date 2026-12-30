package duration

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cases is what the server and the portal both read the same way.
type cases struct {
	Typed []struct {
		Text    string `json:"text"`
		Minutes int    `json:"minutes"`
		Shown   string `json:"shown"`
	} `json:"typed"`
	NoUnit  []string `json:"noUnit"`
	Refused []string `json:"refused"`
}

func TestDurationsReadTheSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/durations.json")
	require.NoError(t, err)
	var c cases
	require.NoError(t, json.Unmarshal(raw, &c))
	require.NotEmpty(t, c.Typed)
	for _, tc := range c.Typed {
		n, err := Parse(tc.Text)
		require.NoError(t, err, tc.Text)
		assert.Equal(t, tc.Minutes, n, tc.Text)
		assert.Equal(t, tc.Shown, Text(n), tc.Text)
		again, err := Parse(Text(n))
		require.NoError(t, err, "what is shown is read back")
		assert.Equal(t, n, again)
	}
	for _, s := range c.NoUnit {
		_, err := Parse(s)
		assert.ErrorIs(t, err, ErrNoUnit, "%q", s)
	}
	for _, s := range c.Refused {
		_, err := Parse(s)
		assert.ErrorIs(t, err, ErrForm, "%q", s)
	}
}

func TestTextWritesThousands(t *testing.T) {
	assert.Equal(t, "1,000,000h", Text(60_000_000))
	assert.Equal(t, "2,001h 1m", Text(2001*60+1))
}
