package planbody

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestAFileIsWrittenAsItWasHeld serializes a file once, and names it by a
// token until writing it gives it its real names.
func TestAFileIsWrittenAsItWasHeld(t *testing.T) {
	text := "# Sent\n"
	for name, tt := range map[string]struct {
		req   scriptrun.ExportRequest
		items int
		token func(res *scriptrun.ExportResult) []string
	}{
		"an asset": {
			scriptrun.ExportRequest{Name: "sent", Format: "csv", Destination: script.PortalDestination(), Rows: []any{map[string]any{"n": 1}, map[string]any{"n": 2}}},
			2,
			func(res *scriptrun.ExportResult) []string { return []string{res.AssetID} },
		},
		"a document": {
			scriptrun.ExportRequest{Name: "sent", Format: "markdown", Destination: script.PortalDestination(), Body: &text},
			1,
			func(res *scriptrun.ExportResult) []string { return []string{res.AssetID} },
		},
		"a resource": {
			scriptrun.ExportRequest{
				Name: "sent", Format: "markdown", Destination: script.ResourcesDestination(), Key: "sent.md", Body: &text,
				Library: scriptrun.ResourceLibrary{Scope: "global"},
			},
			1,
			func(res *scriptrun.ExportResult) []string { return []string{res.ResourceID, res.ResourceURI} },
		},
		"an object": {
			scriptrun.ExportRequest{Name: "sent", Format: "csv", Destination: script.Destination{Name: "lake", Bucket: "exports"}, Rows: []any{map[string]any{"n": 1}}},
			1,
			func(res *scriptrun.ExportResult) []string { return []string{res.Key} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, err := FileOf(tt.req)
			require.NoError(t, err)
			assert.Equal(t, kindOutput, e.Kind)
			assert.Equal(t, tt.items, e.Items)
			assert.Greater(t, e.Size(), len(e.Output.Data))
			o := e.Output
			o.Token = "planned-sr_1-1"
			held := o.Placeholder()
			assert.Equal(t, len(o.Data), held.Bytes)

			out := o.Export()
			assert.Equal(t, tt.req.Name, out.Name)
			assert.NotNil(t, out.Spooled)
			assert.Equal(t, tt.req.Body != nil, out.Body != nil)

			wrote := &scriptrun.ExportResult{Bytes: held.Bytes, AssetID: `as"1`, ResourceID: "r1", ResourceURI: "mcp://r1", Key: "k1"}
			n := Names{}
			n.Written(o, wrote)
			for _, token := range tt.token(held) {
				assert.Contains(t, token, o.Token)
				later := Effect{Kind: KindCall, Args: json.RawMessage(`{"file":"` + token + `"}`)}
				args, err := later.Arguments(n)
				require.NoError(t, err)
				raw, _ := args["file"].(json.RawMessage)
				assert.True(t, json.Valid(raw), string(raw))
				assert.NotContains(t, string(raw), "planned-")
			}
			rec := o.Record(wrote)
			assert.Equal(t, "k1", rec.Key)
			assert.Equal(t, o.Rows, rec.RowCount)
			assert.True(t, (&Payload{Effects: []Effect{e, {Args: json.RawMessage(`"` + o.Token + `"`)}}}).NamesLost(1))
			assert.False(t, (&Payload{Effects: []Effect{e, {Args: json.RawMessage(`"x"`)}}}).NamesLost(1))
		})
	}
	_, err := FileOf(scriptrun.ExportRequest{Name: "sent", Format: "nothing"})
	require.Error(t, err)
}

// TestAPublishedPayload is held and published as the data it was.
func TestAPublishedPayload(t *testing.T) {
	e, err := RefreshOf(scriptrun.PublishRequest{Name: "board", Data: map[string]any{"rows": []any{int64(1), int64(2)}}})
	require.NoError(t, err)
	assert.True(t, e.Output.Refresh)
	req, err := e.Output.Publish()
	require.NoError(t, err)
	assert.Equal(t, "board", req.Name)
	assert.Equal(t, map[string]any{"rows": []any{json.Number("1"), json.Number("2")}}, req.Data)
	_, err = RefreshOf(scriptrun.PublishRequest{Name: "board", Data: func() {}})
	require.Error(t, err)
}

// TestACallIsRecordedAsItWasSent keeps the script's own bytes, its secrets
// still placeholders, under the operation a policy reads.
func TestACallIsRecordedAsItWasSent(t *testing.T) {
	w := &callrun.Write{
		Call: &callhandler.Call{Tool: "api_invoke_endpoint", Connection: "acme-mailing", Operation: "addMembers", Method: "POST", Path: "/lists/{id}/members"},
		Raw:  json.RawMessage(`{"session_id":"sr_1","body":{"rate":1.50,"token":"{{secret:key}}"}}`), Items: 3,
	}
	e := Of(w)
	assert.Equal(t, "POST /lists/{id}/members", e.Route)
	assert.Equal(t, "addMembers on acme-mailing", e.Title())
	assert.JSONEq(t, `{"body":{"rate":1.50,"token":"{{secret:key}}"}}`, string(e.Args))
	assert.Contains(t, string(e.Args), "1.50")
	e.Runs, e.Forget = []audit.HandlerRun{{}}, func() {}
	raw, err := json.Marshal(e)
	require.NoError(t, err, "what the policies said and how to forget it are not kept")
	assert.NotContains(t, string(raw), "Runs")

	other := Of(&callrun.Write{Call: &callhandler.Call{Tool: "trino_execute", Connection: "lake", Operation: "trino_execute"}, Label: "INSERT", Raw: json.RawMessage(`[1]`)})
	assert.Equal(t, "INSERT", other.Operation)
	assert.Equal(t, KindOther, Of(&callrun.Write{Call: &callhandler.Call{Tool: "manage_asset"}}).Kind)

	st := Effect{Kind: KindDatabase, Args: json.RawMessage(`{"args":[7,1.5,{"n":2}]}`)}
	args, err := st.Arguments(nil)
	require.NoError(t, err)
	assert.Equal(t, []any{int64(7), 1.5, map[string]any{"n": int64(2)}}, args["args"])
	for _, kind := range []string{KindCall, KindDatabase} {
		_, err = (&Effect{Kind: kind, Args: json.RawMessage("{")}).Arguments(nil)
		require.Error(t, err)
	}
	assert.ElementsMatch(t, []string{"mcp:asset:a1", "mcp:resource:r1"}, FilesNamed(map[string]any{
		"body_ref": " mcp:asset:a1 ", "path": "body_ref",
		"body": map[string]any{"parts": []any{map[string]any{"content_ref": "mcp:resource:r1"}, map[string]any{"content_ref": " "}}},
	}), "only what names a file")
}

// TestWhatAPlanAllows counts each operation apart, and a second run a margin
// over it.
func TestWhatAPlanAllows(t *testing.T) {
	add := func(items int) *Effect {
		return &Effect{Kind: KindCall, Operation: "addMembers", Connection: "acme-mailing", Items: items}
	}
	body := &Payload{Effects: []Effect{*add(500), *add(500), {Kind: KindCall, Operation: "send", Connection: "acme-other", Items: 1}}, State: &script.StateWrite{}}
	counts := body.Tally()
	calls, items := counts.Calls()
	assert.Equal(t, []int{3, 1001}, []int{calls, items}, "what it saves is not a call")
	assert.Len(t, counts, 3)
	assert.Equal(t, "acme-mailing, acme-other", counts.Connections())

	var done Tally
	assert.True(t, counts.Admits(done, add(1000)))
	assert.False(t, counts.Admits(done, add(1001)))
	done = done.Add(add(999))
	assert.True(t, counts.Admits(done, add(1)))
	assert.False(t, counts.Admits(done, add(2)), "the items of the calls before count")
	assert.False(t, counts.Admits(done.Add(add(1)), add(0)), "two calls were approved")
	assert.False(t, counts.Admits(done, &Effect{Kind: KindCall, Operation: "deleteMembers", Connection: "acme-mailing"}))
	assert.Equal(t, []approval.PlanGroup{{Kind: KindCall, Operation: "addMembers", Connection: "acme-mailing", Calls: 2, Items: 1100}}, []approval.PlanGroup(counts.Raised(10)[:1]))
	assert.Equal(t, 3, counts.Raised(50)[0].Calls)

	a, err := Digest("exact", Limits{Groups: counts}, []byte("x"))
	require.NoError(t, err)
	b, err := Digest("exact", Limits{Groups: counts.Raised(10)}, []byte("x"))
	require.NoError(t, err)
	assert.NotEqual(t, a, b)
}

// TestNamesInWhatIsSaved puts a file's real name into the state a run saves.
func TestNamesInWhatIsSaved(t *testing.T) {
	saved := map[string]any{"last": "planned-1"}
	got, err := InValue(Names{"planned-1": "as_1"}, &saved)
	require.NoError(t, err)
	assert.Equal(t, "as_1", (*got)["last"])
	same, err := InValue(Names{}, &saved)
	require.NoError(t, err)
	assert.Same(t, &saved, same)
	type odd struct{ N int }
	_, err = InValue(Names{"1": "x"}, &odd{N: 1})
	require.Error(t, err)
	require.NotErrorIs(t, err, errors.ErrUnsupported)
}

// TestWrote_IsTheFileAnExportReported: a planned export that was sent reports
// the file it wrote, and a call that writes none reports nothing.
func TestWrote_IsTheFileAnExportReported(t *testing.T) {
	answer := map[string]any{"asset_id": "a1", "format": "csv", "row_count": 2}
	out, ok := (&Effect{Tool: "api_export"}).Wrote(map[string]any{"name": "members"}, answer)
	require.True(t, ok)
	assert.Equal(t, "members", out.Name)
	assert.Equal(t, 2, out.RowCount)
	_, ok = (&Effect{Tool: "api_invoke_endpoint"}).Wrote(nil, answer)
	assert.False(t, ok)
}
