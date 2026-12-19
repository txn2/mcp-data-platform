package scriptrec

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

const (
	invoke   = "api_invoke_endpoint"
	personal = "ZZ-personal-data-ZZ"
)

// unkept serves "translate", which does not keep what callers send.
type unkept struct{}

func (unkept) CallTarget(_ context.Context, a callargs.Address) callargs.Target {
	t := callargs.Target{Served: true, Keeps: a.Connection != "translate"}
	if a.OperationID != "" {
		t.OperationID, t.Method, t.Template = a.OperationID, "POST", "/v1/projects/{project}/"+a.OperationID
	}
	return t
}

func withheldPolicy() callargs.Policy {
	return callargs.New(func() []callargs.Gateway { return []callargs.Gateway{unkept{}} })
}

func translate(op, text string) map[string]any {
	return map[string]any{
		"connection": "translate", "operation_id": op,
		"path_params": map[string]any{"project": text}, "body": map[string]any{"text": text},
	}
}

// recordedCalls records two translate calls, one refused by the upstream and
// one the gateway never sent, beside a call on a connection that keeps them.
func recordedCalls(t *testing.T) ([]byte, *Recorder) {
	t.Helper()
	r := NewRecorder(Header{RunID: "run_1"}).WithArguments(withheldPolicy())
	r.OnCall(invoke, translate("translateText", personal+"1"), map[string]any{"status": 200.0, "body": "uno", "resolved_path": "/" + personal}, nil)
	r.OnCall(invoke, translate("translateText", personal+"2"), map[string]any{"status": 200.0, "body": "dos"}, nil)
	r.OnCall(invoke, translate("detect", personal), nil, &scriptsession.RefusalError{
		Text: "The upstream answered 400. Its message is not kept, because it can repeat what was sent.", Stored: true,
		Envelope: map[string]any{"code": "tool_error", "category": "client_input", "retryable": false, "message": "you sent " + personal},
	})
	r.OnCall(invoke, translate("glossary", personal), nil, errors.New("calling: you sent "+personal))
	r.OnCall(invoke, map[string]any{"connection": "crm", "operation_id": "getPerson", "body": "kept"}, map[string]any{"status": 200.0}, nil)
	data, reason := r.Finish()
	require.Empty(t, reason)
	return data, r
}

func TestARecordingLeavesOutArgumentsThatAreNotKept(t *testing.T) {
	data, r := recordedCalls(t)
	rec, err := Decode(data)
	require.NoError(t, err)
	require.Len(t, rec.Calls, 5)
	assert.Equal(t, []string{"translate"}, r.argumentsNotKeptOn())
	assert.Equal(t, []string{"translate"}, NotKeptOn(data))
	assert.Equal(t, []string{}, NotKeptOn([]byte("no recording")))
	for i, c := range rec.Calls[:4] {
		assert.True(t, c.ArgumentsNotKept, "call %d", i)
		assert.Equal(t, "translate", c.Args["connection"])
		assert.NotContains(t, c.Key+c.Error+DescribeCall(c.Tool, c.Args)+DescribeCall("", c.Out)+DescribeCall("", c.Refusal), personal, "call %d", i)
	}
	assert.Equal(t, map[string]any{"status": 200.0, "body": "uno"}, rec.Calls[0].Out, "a successful answer is kept: a replay answers with it")
	assert.Equal(t, "client_input", rec.Calls[2].Refusal["category"], "a failure replays as the same class")
	assert.Equal(t, "The call failed. Its message is not kept, because it can repeat what was sent.", rec.Calls[3].Error)
	assert.False(t, rec.Calls[4].ArgumentsNotKept)
	assert.Equal(t, "kept", rec.Calls[4].Args["body"])

	st := &keptStore{}
	fresh := NewRecorder(Header{}).WithArguments(withheldPolicy())
	fresh.OnCall(invoke, translate("detect", "x"), map[string]any{}, nil)
	require.True(t, fresh.SaveTo(context.Background(), st, Meta{RunID: "r"}))
	assert.Equal(t, []string{"translate"}, st.saved.ArgumentsNotKeptOn)
}

// keptStore keeps what was saved.
type keptStore struct {
	Store
	saved Stored
}

func (s *keptStore) Save(_ context.Context, rec Stored) error {
	s.saved = rec
	return nil
}

func TestAReplayMatchesThoseCallsByTheirOrder(t *testing.T) {
	data, _ := recordedCalls(t)
	rec, err := Decode(data)
	require.NoError(t, err)
	ctx := context.Background()
	r := NewReplay(rec)

	assert.True(t, r.Holds(invoke, translate("translateText", "anything")))
	first, err := r.CallTool(ctx, invoke, translate("translateText", "anything"))
	require.NoError(t, err)
	assert.Equal(t, "uno", first["body"])
	_, err = r.CallTool(ctx, invoke, translate("detect", "anything"))
	require.ErrorContains(t, err, "The upstream answered 400.", "another operation's order is its own")
	second, err := r.CallTool(ctx, invoke, translate("translateText", "else"))
	require.NoError(t, err)
	assert.Equal(t, "dos", second["body"])
	assert.False(t, r.Holds(invoke, translate("translateText", "anything")))

	_, err = r.CallTool(ctx, invoke, translate("translateText", "a third"))
	var missing *MissingError
	require.ErrorAs(t, err, &missing)
	assert.Equal(t, "api_invoke_endpoint on translate: the recording has 4 calls to this connection and none left is to the operation "+
		"the test calls. Its arguments are not kept, so calls are matched by their order.", err.Error())

	// The connection that keeps its arguments still matches by them.
	_, err = r.CallTool(ctx, invoke, map[string]any{"connection": "crm", "operation_id": "getPerson", "body": "other"})
	require.ErrorContains(t, err, "the recording holds no answer for")
	_, err = r.CallTool(ctx, invoke, map[string]any{"connection": "crm", "operation_id": "getPerson", "body": "kept"})
	require.NoError(t, err)
}

func TestAReplayNamesTheCallsItHolds(t *testing.T) {
	r := NewRecorder(Header{}).WithArguments(withheldPolicy())
	r.OnCall(invoke, translate("translateText", "x"), map[string]any{"status": 200.0}, nil)
	data, _ := r.Finish()
	rec, err := Decode(data)
	require.NoError(t, err)
	replay := NewReplay(rec)
	_, err = replay.CallTool(context.Background(), invoke, translate("translateText", "y"))
	require.NoError(t, err)
	_, err = replay.CallTool(context.Background(), invoke, translate("translateText", "z"))
	assert.EqualError(t, err, "api_invoke_endpoint on translate: the recording has 1 call to this connection and the test made 2. "+
		"Its arguments are not kept, so calls are matched by their order.")

	// A lenient replay falls back to the tool's next answer as it always has.
	lenient := NewReplay(rec).Lenient()
	_, err = lenient.CallTool(context.Background(), invoke, translate("detect", "y"))
	require.NoError(t, err)
}

// A recorder nobody told what the connections keep keeps none of it.
func TestARecorderWithNoPolicyKeepsNoArguments(t *testing.T) {
	r := NewRecorder(Header{})
	r.OnCall(invoke, map[string]any{"connection": "crm", "method": "GET", "path": "/" + personal}, map[string]any{}, nil)
	data, _ := r.Finish()
	rec, err := Decode(data)
	require.NoError(t, err)
	assert.NotContains(t, rec.Calls[0].Key, personal)
}
