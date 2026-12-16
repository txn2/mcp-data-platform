package apigateway

import (
	"encoding/json"
	"strings"
	"testing"
)

const ordersBody = `{"items":[{"createdAt":"2026-11-02","orderTotal":41.5,"secret":"hunter2"},{"createdAt":"2026-11-03","orderTotal":12,"secret":"hunter2"}]}`

// The call names created_at, which the body spells createdAt: every item comes
// back, and select_note names the field and the key it has (#3090).
func TestSelectNote_Invoke(t *testing.T) {
	url, _ := answering(t, 200, "application/json", ordersBody)
	tk := buildExportTestToolkit(t, url, nil)
	res, out := invokeWalkCall(t, tk, selecting("items[].{created: created_at, total: orderTotal}"))
	if res.IsError {
		t.Fatal(resultText(t, res))
	}
	list, _ := out.Body.([]any)
	if len(list) != 2 {
		t.Fatalf("body = %v; want both items", out.Body)
	}
	if out.SelectNote != "created_at is not in the response; did you mean createdAt?" {
		t.Errorf("select_note = %q", out.SelectNote)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"select_note":"created_at is not in the response; did you mean createdAt?"`) || strings.Contains(out.SelectNote, "hunter2") {
		t.Errorf("rendered = %s", raw)
	}

	_, out = invokeWalkCall(t, tk, selecting("items[].{created: createdAt}"))
	if out.SelectNote != "" || strings.Contains(mustJSON(t, out), "select_note") {
		t.Errorf("select_note = %q; want none when every field is there", out.SelectNote)
	}
}

func TestSelectNote_Walk(t *testing.T) {
	up := (&pagedUpstream{t: t, pages: 3, perPage: 2, mode: "cursor"}).start()
	tk := walkInvokeToolkit(t, up, true)
	in := InvokeInput{
		Connection: "crm", Method: "GET", Path: "/v1/x", Select: "data[].{id: ID}",
		Paginate: &PaginateInput{Items: "data", CursorParam: "cursor"},
	}
	res, out := invokeWalkCall(t, tk, in)
	if res.IsError || out.SelectNote != "ID is not in the response; did you mean id?" {
		t.Errorf("select_note = %q, %v", out.SelectNote, res.IsError)
	}
}

func TestSelectNote_Export(t *testing.T) {
	url, _ := answering(t, 200, "application/json", ordersBody)
	deps := defaultExportDeps(&fakeExportAssetStore{}, &fakeExportVersionStore{}, &fakeExportS3Client{})
	tk := buildExportTestToolkit(t, url, &deps)
	res, out := exportWalk(t, tk, exportInput{Connection: "crm", Method: "GET", Path: "/v1/orders", Name: "orders", Select: "items[].{created: created_at, total: orderTotal}"})
	if res.IsError || out.SelectNote != "created_at is not in the response; did you mean createdAt?" {
		t.Errorf("select_note = %q: %s", out.SelectNote, renderedText(t, res))
	}

	up := (&pagedUpstream{t: t, pages: 2, perPage: 2, mode: "cursor"}).start()
	tk = walkExportToolkit(t, up, &fakeExportAssetStore{}, &fakeExportS3Client{})
	res, out = exportWalk(t, tk, exportInput{
		Connection: "crm", Method: "GET", Path: "/v1/x", Name: "ids", Select: "data[].{id: Id}",
		Paginate: &PaginateInput{Items: "data", CursorParam: "cursor"},
	})
	if res.IsError || out.SelectNote != "Id is not in the response; did you mean id?" {
		t.Errorf("walk select_note = %q: %s", out.SelectNote, renderedText(t, res))
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
