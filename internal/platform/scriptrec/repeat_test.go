package scriptrec

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rateRecording is a recording holding the given answers to one query, in order,
// and one answer to a write.
func rateRecording(answers ...string) *Recording {
	query := map[string]any{"sql": "select rate from rates"}
	write := map[string]any{"action": "create", "filename": "a.csv"}
	rec := &Recording{}
	for _, a := range answers {
		rec.Calls = append(rec.Calls, Call{Key: ToolKey("trino_query", query), Tool: "trino_query", Args: query, Out: map[string]any{"v": a}})
	}
	rec.Calls = append(rec.Calls, Call{Key: ToolKey("manage_resource", write), Tool: "manage_resource", Args: write, Out: map[string]any{"ok": true}})
	return rec
}

func onlyQueries(tool string, _ map[string]any) bool { return tool == "trino_query" }

// A read whose answers are used up is answered with its last one, and counted
// (#3078): first, second, then the second again.
func TestARepeatedReadGetsItsLastAnswer(t *testing.T) {
	r := NewReplay(rateRecording("first", "second")).RepeatingReads(onlyQueries)
	query := map[string]any{"sql": "select rate from rates"}
	got := make([]any, 0, 4)
	for range 4 {
		out, err := r.CallTool(context.Background(), "trino_query", query)
		require.NoError(t, err)
		got = append(got, out["v"])
	}
	assert.Equal(t, []any{"first", "second", "second", "second"}, got)
	require.Len(t, r.Repeated(), 1)
	assert.Equal(t, Repeated{Call: `platform.query("select rate from rates")`, Times: 2, Held: 2}, r.Repeated()[0])
}

// A write is never answered again, and neither is a read the recording holds
// no answer to; a replay that does not repeat reads stays strict.
func TestOnlyARecordedReadIsRepeated(t *testing.T) {
	write := map[string]any{"action": "create", "filename": "a.csv"}
	r := NewReplay(rateRecording("only")).RepeatingReads(onlyQueries)
	_, err := r.CallTool(context.Background(), "manage_resource", write)
	require.NoError(t, err)
	_, err = r.CallTool(context.Background(), "manage_resource", write)
	require.ErrorContains(t, err, "the recording holds 1 answer(s) for", "a write called again fails as before")

	_, err = r.CallTool(context.Background(), "trino_query", map[string]any{"sql": "select 1"})
	require.ErrorContains(t, err, "the recording holds no answer for")

	strict := NewReplay(rateRecording("only"))
	query := map[string]any{"sql": "select rate from rates"}
	_, err = strict.CallTool(context.Background(), "trino_query", query)
	require.NoError(t, err)
	_, err = strict.CallTool(context.Background(), "trino_query", query)
	require.ErrorContains(t, err, "it was called again")
	assert.Empty(t, strict.Repeated())
	assert.Empty(t, r.Repeated())
}

// Refused names the call whose recorded refusal a failure repeats, by its text
// or by its envelope's message (#3185); a declared failure, a call the
// recording lacks and any other text name none.
func TestRefusedIsWhatTheRecordingRefused(t *testing.T) {
	args := map[string]any{"name": "k"}
	r := NewReplay(&Recording{Calls: []Call{{
		Key: ToolKey("platform.secret_put", args), Tool: "platform.secret_put", Args: args,
		Error: "refused: in no application", Refusal: map[string]any{"message": "in no application"},
	}, {Key: ToolKey("search", args), Tool: "search", Args: args, Error: ""}}})
	_, ok := r.Refused("refused: in no application")
	assert.False(t, ok, "nothing was refused yet")
	for _, tool := range []string{"platform.secret_put", "search", "fetch"} {
		_, _ = r.CallTool(context.Background(), tool, args)
	}
	for _, text := range []string{"in platform.secret_put: refused: in no application", "not stored: in no application"} {
		name, ok := r.Refused(text)
		assert.True(t, ok, text)
		assert.Equal(t, "platform.secret_put", name)
	}
	_, ok = r.Refused("the recording holds no answer for fetch")
	assert.False(t, ok)
}
