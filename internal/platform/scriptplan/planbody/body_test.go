package planbody

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptnotify"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// TestWhatAnApproverIsShown is each kind of recorded write as a person reads
// it.
func TestWhatAnApproverIsShown(t *testing.T) {
	long := `{"body":"` + strings.Repeat("é", maxShown) + `"}`
	for name, tt := range map[string]struct {
		e    Effect
		want string
		cut  bool
	}{
		"a call":        {Effect{Kind: KindCall, Args: json.RawMessage(`{"n":1.50}`)}, "{\n  \"n\": 1.50\n}", false},
		"a file":        {Effect{Kind: kindOutput, Output: &Output{Data: []byte("n\n1\n")}}, "n\n1\n", false},
		"a binary file": {Effect{Kind: kindOutput, Output: &Output{Data: []byte{0xff, 0xfe}}}, "", true},
		"a statement": {
			Effect{Kind: KindDatabase, Tool: scriptsession.AppDBExecute, Args: json.RawMessage(`{"sql":"INSERT INTO sent VALUES (1)","args":[7]}`)},
			"{\n  \"args\": [\n    7\n  ],\n  \"sql\": \"INSERT INTO sent VALUES (1)\"\n}", false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, cut := tt.e.Shown()
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.cut, cut)
		})
	}
	got, cut := (&Effect{Kind: KindCall, Args: json.RawMessage(long)}).Shown()
	assert.True(t, cut)
	assert.LessOrEqual(t, len(got), maxShown)
	assert.True(t, strings.HasSuffix(got, "é"), "it is cut between characters")

	got, _ = (&Effect{Kind: KindDatabase, Tool: scriptsession.AppDBExecute, Args: json.RawMessage(`{"sql":"ALTER ROLE app PASSWORD 's3cret-value'"}`)}).Shown()
	assert.NotContains(t, got, "s3cret-value")
}

// TestAValueJSONCannotSay is refused where a plan would keep it.
func TestAValueJSONCannotSay(t *testing.T) {
	bad := map[string]any{"f": func() {}}
	_, err := InValue(Names{"planned-1": "a"}, &bad)
	require.Error(t, err)
	_, err = (&Output{Data: []byte("{")}).Publish()
	require.Error(t, err)
}

// TestNeedsItsAnswers reads only a setting at the top of the script.
func TestNeedsItsAnswers(t *testing.T) {
	for source, want := range map[string]bool{
		"NEEDS_ANSWERS = True\ndef main():\n    pass\n":     true,
		"NEEDS_ANSWERS = False\ndef main():\n    pass\n":    false,
		"def main():\n    NEEDS_ANSWERS = True\n":           false,
		"# NEEDS_ANSWERS = True\ndef main():\n    pass\n":   false,
		"x = \"NEEDS_ANSWERS = True\"\n":                    false,
		"NEEDS_ANSWERS == True\n":                           false,
		"def main(:\n":                                      false,
		"A, NEEDS_ANSWERS = 1, True\ndef main():\n    pass": false,
	} {
		assert.Equal(t, want, NeedsItsAnswers(source), source)
	}
}

// TestACallAsAPlanKeepsIt names it, and leaves out the session it was made in.
func TestACallAsAPlanKeepsIt(t *testing.T) {
	assert.Equal(t, "save", (&Effect{Operation: "save"}).Title())
	assert.Equal(t, "{\"n\":1}", string(withoutSession([]byte(`{"n":1}`))))
	assert.Equal(t, "{\"n\":1}", string(withoutSession([]byte(`{"n":1,"session_id":"sr_1"}`))))
	assert.Equal(t, "[1]", string(withoutSession([]byte(`[1]`))))
	assert.Equal(t, kindMessage, kindOf(&callhandler.Call{Tool: scriptnotify.Tool}))
	assert.Equal(t, map[string]any{"a": int64(1), "b": 1.5, "c": []any{int64(2)}, "d": "x"}, func() any {
		var v map[string]any
		require.NoError(t, Decode([]byte(`{"a":1,"b":1.5,"c":[2],"d":"x"}`), &v))
		return plain(v)
	}())
	require.Error(t, Decode([]byte(`{`), &map[string]any{}))
}
