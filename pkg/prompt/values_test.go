package prompt

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBraced(t *testing.T) {
	values := []Argument{{Name: "date"}, {Name: "region"}, {Name: ""}}
	for in, want := range map[string]string{
		"On {date} in {region}":        "On {{date}} in {{region}}",
		"On {{date}}, as {date} shows": "On {{date}}, as {date} shows",
		`{"a": {date}} and {other} {}`: `{"a": {{date}}} and {other} {}`,
		"nothing here":                 "nothing here",
	} {
		assert.Equal(t, want, Braced(in, values), in)
	}
}

func TestFill(t *testing.T) {
	given := map[string]string{"date": "Monday", "region": "{{date}}", "extra": "x"}
	for in, want := range map[string]string{
		"On {{date}}":               "On Monday",
		"On {date} with {extra}":    "On Monday with x",
		"On {{date}}, not {date}":   "On Monday, not {date}",
		"In {{region}} on {{date}}": "In {{date}} on Monday",
		"{{missing}} and {missing}": "{{missing}} and {missing}",
	} {
		assert.Equal(t, want, Fill(in, given), in)
	}
	assert.Equal(t, "On {{date}}", Fill("On {{date}}", nil))
}

func TestCheckLimits(t *testing.T) {
	long := strings.Repeat("é", 501)
	old := &Prompt{Description: strings.Repeat("x", 2000), Arguments: []Argument{{Name: "a", Description: long}}}
	kept := *old
	kept.DisplayName = "Shorter"
	require.NoError(t, CheckLimits(old, &kept), "a longer text of before stays as it is")
	kept.Description += "y"
	require.EqualError(t, CheckLimits(old, &kept), "The description can have 1000 characters at most")

	for want, p := range map[string]*Prompt{
		"The name can have 200 characters at most":               {DisplayName: strings.Repeat("ü", 201)},
		"The category can have 100 characters at most":           {Category: strings.Repeat("ü", 101)},
		"The name of a value can have 60 characters at most":     {Arguments: []Argument{{Name: strings.Repeat("a", 61)}}},
		"What to give for “day” can have 500 characters at most": {Arguments: []Argument{{Name: "day", Description: long}}},
	} {
		err := CheckLimits(nil, p)
		require.ErrorIs(t, err, ErrLimit)
		assert.EqualError(t, err, want)
	}
	require.NoError(t, CheckLimits(nil, &Prompt{DisplayName: strings.Repeat("ü", 200)}))
}
