package apigateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// batchBody is a list of batches whose first batch holds n rows and a
// fieldMask, followed by more batches.
func batchBody(t *testing.T, n, more int) any {
	t.Helper()
	rows := make([]map[string]any, 0, n)
	for i := range n {
		rows = append(rows, map[string]any{"id": i, "note": strings.Repeat("n", 40)})
	}
	batches := make([]map[string]any, 0, 1+more)
	batches = append(batches, map[string]any{"results": rows, "fieldMask": "id,note", "page": map[string]any{"n": 1}})
	for range more {
		batches = append(batches, map[string]any{"results": rows[:1], "fieldMask": "id"})
	}
	b, _ := json.Marshal(batches)
	return decodeJSON(t, string(b))
}

// fitThroughResult fits body to budget as a model client's tool result
// is, and decodes the rendering.
func fitThroughResult(t *testing.T, body any, budget int) InvokeOutput {
	t.Helper()
	tk := New("primary")
	tk.SetExportDeps(defaultExportDeps(&fakeExportAssetStore{}, &fakeExportVersionStore{}, &fakeExportS3Client{}))
	res := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", budget*4)}},
		StructuredContent: InvokeOutput{Status: 200, Body: body, BodyBytes: int64(budget * 4)},
	}
	if !tk.FitResult(ToolInvokeEndpoint, json.RawMessage(`{"connection":"crm","method":"GET","path":"/x"}`), res, budget) {
		t.Fatal("FitResult declined a body it can cut")
	}
	text, _ := res.Content[0].(*mcp.TextContent)
	if len(text.Text) > budget {
		t.Fatalf("fitted text is %d characters; want it inside %d", len(text.Text), budget)
	}
	var out InvokeOutput
	if err := json.Unmarshal([]byte(text.Text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A list of one batch holding every row is cut inside the batch: the body
// stays parsed JSON, the batch's other fields are whole, and body_items
// counts the batch's rows (#3015).
func TestFitResult_OneBatchIsCutInside(t *testing.T) {
	out := fitThroughResult(t, batchBody(t, 500, 0), 4096)
	batches, ok := out.Body.([]any)
	if !ok || len(batches) != 1 {
		t.Fatalf("body = %T %v; want a list of one batch", out.Body, out.Body)
	}
	batch, _ := batches[0].(map[string]any)
	rows, _ := batch["results"].([]any)
	if batch["fieldMask"] != "id,note" || batch["page"] == nil {
		t.Errorf("batch fields = %v; want fieldMask and page kept", batch)
	}
	if len(rows) == 0 || len(rows) >= 500 {
		t.Fatalf("results holds %d rows; want some of 500", len(rows))
	}
	if out.BodyItems == nil || out.BodyItems.Shown != len(rows) || out.BodyItems.Total != 500 {
		t.Errorf("body_items = %+v; want %d of 500", out.BodyItems, len(rows))
	}
	if !out.BodyTruncated || out.ExportArguments == nil || out.NextArguments != nil {
		t.Errorf("truncated=%v export=%+v next=%+v; want a cut steered to api_export only", out.BodyTruncated, out.ExportArguments, out.NextArguments)
	}
	if !strings.Contains(out.Hint, `"results"`) || !strings.Contains(out.Hint, "500 items") {
		t.Errorf("hint = %q; want the inner list named with its count", out.Hint)
	}
}

// A list of batches whose first batch alone is past the budget keeps only
// that batch, cut inside, and says the others are left out.
func TestFitResult_FirstOfSeveralBatchesIsCutInside(t *testing.T) {
	out := fitThroughResult(t, batchBody(t, 500, 3), 4096)
	batches, _ := out.Body.([]any)
	if len(batches) != 1 || out.BodyItems == nil || out.BodyItems.Total != 500 {
		t.Fatalf("body = %v items = %+v; want the first batch cut inside", out.Body, out.BodyItems)
	}
	if !strings.Contains(out.Hint, "other 3 items are left out") {
		t.Errorf("hint = %q; want the left-out batches named", out.Hint)
	}
}

// A batch list under an object key is cut inside the same way.
func TestFitResult_NestedBatchIsCutInside(t *testing.T) {
	out := fitThroughResult(t, map[string]any{"data": batchBody(t, 300, 0)}, 4096)
	obj, _ := out.Body.(map[string]any)
	batches, _ := obj["data"].([]any)
	if len(batches) != 1 || out.BodyItems == nil || out.BodyItems.Total != 300 {
		t.Fatalf("body = %v items = %+v; want data's batch cut inside", out.Body, out.BodyItems)
	}
}
