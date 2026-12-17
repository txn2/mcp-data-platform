package apigateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/calltransform"
	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// answering is an upstream that gives one answer to every request, and how
// many it got.
func answering(t *testing.T, status int, contentType, body string) (url string, hits *atomic.Int32) {
	t.Helper()
	hits = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, hits
}

func selecting(expr string) InvokeInput {
	return InvokeInput{Connection: "crm", Method: "GET", Path: "/plain", Select: expr}
}

// 200 entries of 600 bytes are far past the budget, and their names are not:
// select is applied before the cut (#3014).
func TestSelect_FitsALongListWhole(t *testing.T) {
	entries := make([]map[string]any, 200)
	for i := range entries {
		entries[i] = map[string]any{".tag": "file", "name": fmt.Sprintf("report-%03d.pdf", i), "rev": strings.Repeat("a", 560)}
	}
	raw, _ := json.Marshal(map[string]any{"entries": entries, "has_more": false})
	url, _ := answering(t, 200, "application/json", string(raw))
	tk := cutToolkit(t, url)

	_, out := modelCall(t, tk, selecting(`entries[].{name: name, type: ".tag"}`), 32<<10)
	list, _ := out.Body.([]any)
	if len(list) != 200 || out.BodyTruncated || out.Hint != "" {
		t.Fatalf("%d entries, truncated %v, hint %q; want all 200, whole", len(list), out.BodyTruncated, out.Hint)
	}
	last, _ := list[199].(map[string]any)
	if last["name"] != "report-199.pdf" || last["type"] != "file" || len(last) != 2 {
		t.Errorf("last = %v", last)
	}
	compact, _ := json.Marshal(list)
	if out.BodyBytes != int64(len(raw)) || out.SelectedBytes == nil || *out.SelectedBytes != int64(len(compact)) {
		t.Errorf("body_bytes %d, selected_bytes %v; want %d and %d", out.BodyBytes, out.SelectedBytes, len(raw), len(compact))
	}
}

// A selection with one value for each item pages as the list does: following
// next_arguments, which carry the select, reads every item once.
func TestSelect_NextArgumentsReadTheWholeSelection(t *testing.T) {
	const total = 230
	srv := cutUpstream(t, total)
	defer srv.Close()
	tk := cutToolkit(t, srv.URL)
	in := InvokeInput{
		Connection: "crm", OperationID: "listByOffset", Query: map[string]any{"limit": 100},
		Select: "{rows: rows[].{id: id, text: note}, total: total}",
	}
	seen := readAll(t, tk, in, 3000, func(in InvokeInput, n int) InvokeInput {
		in.Query = withQuery(in.Query, "offset", queryInt(in.Query, "offset")+n)
		return in
	})
	assertUnion(t, seen, total)
}

// A selection that reorders or drops items has no request that reads on from
// its cut, and the hint says it is the select.
func TestSelect_ACutThatPagingDoesNotReadOnFrom(t *testing.T) {
	srv := cutUpstream(t, 230)
	defer srv.Close()
	tk := cutToolkit(t, srv.URL)
	for _, expr := range []string{"reverse(rows)", "rows[?id > `3`]", "sort_by(rows, &id)"} {
		in := InvokeInput{Connection: "crm", OperationID: "listByOffset", Query: map[string]any{"limit": 200}, Select: expr}
		_, out := modelCall(t, tk, in, 3000)
		if !out.BodyTruncated || out.BodyItems == nil || out.NextArguments != nil {
			t.Fatalf("%s: out = %+v; want a list cut with no next request", expr, out)
		}
		if !strings.Contains(out.Hint, "What select gives is not one value for each item") || strings.Contains(out.Hint, "declares no paging") {
			t.Errorf("%s: hint = %q", expr, out.Hint)
		}
		if out.ExportArguments == nil || out.ExportArguments.Select != expr {
			t.Errorf("%s: export_arguments = %+v; want the same select", expr, out.ExportArguments)
		}
	}
	// One long text is cut to a prefix, and the hint counts what was selected.
	_, out := modelCall(t, tk, InvokeInput{Connection: "crm", OperationID: "listByOffset", Query: map[string]any{"limit": 200}, Select: "join('', rows[].note)"}, 3000)
	if !out.BodyTruncated || !strings.Contains(out.Hint, "response of 8002 bytes") {
		t.Errorf("hint = %q; want the 8002 selected bytes", out.Hint)
	}
}

func TestSelect_WhatItIsAppliedTo(t *testing.T) {
	const items = `{"items":[{"id":12345678901234567890,"n":"hunter2"}]}`
	for name, tt := range map[string]struct {
		status       int
		contentType  string
		body         string
		in           InvokeInput
		want, errHas string
		applied      bool
	}{
		"JSON, numbers as written":      {200, "application/json", items, selecting("items[].id"), `[12345678901234567890]`, "", true},
		"JSON called text":              {200, "text/plain", items, selecting("items[0].n"), `"hunter2"`, "", true},
		"XML read as a tree":            {200, "application/xml", `<r><i id="7"/></r>`, InvokeInput{Decode: "xml", Select: "children[].attrs.id"}, `["7"]`, "", true},
		"an error answer is whole":      {404, "application/json", `{"items":"none"}`, selecting("items[].id"), `{"items":"none"}`, "", false},
		"an empty answer":               {204, "application/json", "", selecting("items[].id"), `null`, "", false},
		"a name that is not there":      {200, "application/json", items, selecting("item"), `null`, "", true},
		"text":                          {200, "text/plain", "hunter2", selecting("items"), "", "the response is not JSON", false},
		"a value of another type":       {200, "application/json", items, selecting("abs(items[0].n)"), "", "takes number as argument 1, not string", false},
		"XML that was not read as tree": {200, "application/xml", "<hunter2/>", selecting("items"), "", "the response is not JSON", false},
	} {
		t.Run(name, func(t *testing.T) {
			url, _ := answering(t, tt.status, tt.contentType, tt.body)
			tk := buildExportTestToolkit(t, url, nil)
			in := tt.in
			in.Connection, in.Method, in.Path = "crm", "GET", "/plain"
			res, out := invokeWalkCall(t, tk, in)
			if tt.errHas != "" {
				text := resultText(t, res)
				if !res.IsError || !strings.Contains(text, tt.errHas) || !strings.Contains(text, "answered 200, so the request was made") {
					t.Errorf("result = %s; want %q", text, tt.errHas)
				}
				if strings.Contains(text, "hunter2") {
					t.Errorf("the error repeats the response: %s", text)
				}
				return
			}
			raw, _ := json.Marshal(out.Body)
			if res.IsError || string(raw) != tt.want || (out.SelectedBytes != nil) != tt.applied {
				t.Errorf("body = %s, selected_bytes %v; want %s, applied %v", raw, out.SelectedBytes, tt.want, tt.applied)
			}
			if (out.Hint != "") != (tt.applied && tt.want == "null") {
				t.Errorf("hint = %q", out.Hint)
			}
		})
	}
}

// Everything that refuses a select refuses it before a request is sent.
func TestSelect_RefusedBeforeAnythingIsSent(t *testing.T) {
	url, hits := answering(t, 200, "application/json", `{"items":[]}`)
	store, s3 := &fakeExportAssetStore{}, &fakeExportS3Client{}
	deps := defaultExportDeps(store, &fakeExportVersionStore{}, s3)
	tk := buildExportTestToolkit(t, url, &deps)
	covered := calltransform.With(context.Background(), maskedCall{})
	raw := WithRawPassthrough(context.Background(), &RawPassthrough{Sink: &discardSink{}})
	walk := &PaginateInput{Items: "items", PageParam: "page"}
	for name, tt := range map[string]struct {
		ctx  context.Context
		in   InvokeInput
		want string
	}{
		"does not parse":        {context.Background(), InvokeInput{Select: "items[?id = `1`]"}, "a comparison is written ==, not = at character 11"},
		"unknown function":      {context.Background(), InvokeInput{Select: "typeof(items)"}, "there is no function typeof()"},
		"too deep":              {context.Background(), InvokeInput{Select: strings.Repeat("(", 4000)}, "nested more than 100 deep"},
		"does not parse, paged": {context.Background(), InvokeInput{Select: "items[", Paginate: walk}, "at character 7"},
		"a transform covers it": {covered, InvokeInput{Select: "items"}, "a transform covers this call"},
		"decode text":           {context.Background(), InvokeInput{Select: "items", Decode: "text"}, "asks for the body unparsed"},
		"the raw route":         {raw, InvokeInput{Select: "items"}, "raw passthrough"},
	} {
		in := tt.in
		in.Connection, in.Method, in.Path = "crm", "GET", "/plain"
		res, _, err := tk.handleInvoke(tt.ctx, nil, in)
		if err != nil || !res.IsError || !strings.Contains(resultText(t, res), tt.want) {
			t.Errorf("%s: %v, %s; want %q", name, err, resultText(t, res), tt.want)
		}
		if in.Decode != "" || tt.ctx == raw {
			continue // api_export takes no decode and has no raw route
		}
		res, _, err = tk.handleExport(tt.ctx, &mcp.CallToolRequest{}, exportInput{
			Connection: "crm", Method: "GET", Path: "/plain", Name: "x", Select: in.Select, Paginate: in.Paginate,
		})
		if err != nil || !res.IsError || !strings.Contains(resultText(t, res), tt.want) {
			t.Errorf("%s: export: %v, %s; want %q", name, err, resultText(t, res), tt.want)
		}
	}
	if hits.Load() != 0 || len(s3.puts) != 0 {
		t.Errorf("the upstream got %d requests and %d files were written; want none", hits.Load(), len(s3.puts))
	}
}

// maskedCall is a transform covering a call, which fails on every body.
type maskedCall struct{ calltransform.Transformer }

func (maskedCall) Body(context.Context, any) (any, error) {
	return nil, errors.New("the mask could not run")
}

// What stops an export before or after its request writes nothing.
func TestHandleExport_StoppedWritesNothing(t *testing.T) {
	url, hits := answering(t, 200, "application/json", `{"items":[]}`)
	s3 := &fakeExportS3Client{}
	deps := defaultExportDeps(&fakeExportAssetStore{}, &fakeExportVersionStore{}, s3)
	tk := buildExportTestToolkit(t, url, &deps)
	for _, tt := range []struct {
		ctx          context.Context
		method, want string
		hits         int32
	}{
		{context.Background(), "TRACE", `method "TRACE" not supported`, 0},
		{calltransform.With(context.Background(), maskedCall{}), "GET", "the mask could not run", 1},
	} {
		res, _, err := tk.handleExport(tt.ctx, &mcp.CallToolRequest{}, exportInput{Connection: "crm", Method: tt.method, Path: "/v1/items", Name: "x"})
		if err != nil || !res.IsError || !strings.Contains(resultText(t, res), strings.ReplaceAll(tt.want, `"`, `\"`)) {
			t.Errorf("%s: %v, %s; want %q", tt.method, err, resultText(t, res), tt.want)
		}
		if hits.Load() != tt.hits || len(s3.puts) != 0 {
			t.Errorf("%s: %d requests, %d files; want %d and none", tt.method, hits.Load(), len(s3.puts), tt.hits)
		}
	}
}

// oneSecret answers every name with itself.
type oneSecret string

func (s oneSecret) Lookup(context.Context, string, string) secretref.Lookup {
	return func(string) (string, error) { return string(s), nil }
}

// A value the platform filled in and the upstream echoed is redacted before
// select reads it, so no expression gives it in another form.
func TestSelect_ReadsARedactedSecret(t *testing.T) {
	const value = "s3cr3t-Value-9"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"echo": r.URL.Query().Get("token")})
	}))
	defer srv.Close()
	tk := buildExportTestToolkit(t, srv.URL, nil)
	tk.SetSecrets(oneSecret(value))
	for _, expr := range []string{"echo", "reverse(echo)", "{e: echo, r: reverse(echo)}", "to_array(echo)", "join('', [echo, echo])"} {
		in := selecting(expr)
		in.Query = map[string]any{"token": "{{secret:api}}"}
		res, _ := invokeWalkCall(t, tk, in)
		text := renderedText(t, res)
		if res.IsError || strings.Contains(text, value) || strings.Contains(text, "9-eulaV-t3rc3s") {
			t.Errorf("%s = %s; want it redacted", expr, text)
		}
	}
}

func TestSelect_Walk(t *testing.T) {
	up := (&pagedUpstream{t: t, pages: 3, perPage: 2, mode: "cursor"}).start()
	tk := walkInvokeToolkit(t, up, true)
	in := InvokeInput{
		Connection: "crm", Method: "GET", Path: "/v1/x", Select: "data[].{id: id}",
		Paginate: &PaginateInput{Items: "data", CursorParam: "cursor"},
	}
	res, out := invokeWalkCall(t, tk, in)
	if res.IsError {
		t.Fatal(resultText(t, res))
	}
	raw, _ := json.Marshal(out.Body)
	if string(raw) != `[{"id":1},{"id":2},{"id":3},{"id":4},{"id":5},{"id":6}]` || out.PagesFetched != 3 || out.ItemsMerged != 6 {
		t.Errorf("merged %s over %+v; want the six ids of three pages", raw, out.WalkStats)
	}
	if out.SelectedBytes == nil || *out.SelectedBytes >= out.BodyBytes {
		t.Errorf("body_bytes %d, selected_bytes %v; want what was read and what was kept", out.BodyBytes, out.SelectedBytes)
	}

	// A page whose items are all left out does not end the walk.
	in.Select = "data[?id > `4`].id"
	_, out = invokeWalkCall(t, tk, in)
	if raw, _ := json.Marshal(out.Body); string(raw) != `[5,6]` || out.PagesFetched != 3 || out.StoppedBy != "end" {
		t.Errorf("merged %s over %+v; want the two ids of the last page", raw, out.WalkStats)
	}

	in.Select = "data[0]"
	res, _ = invokeWalkCall(t, tk, in)
	if !res.IsError || !strings.Contains(resultText(t, res), "page 1: select: ") || !strings.Contains(resultText(t, res), "does not give a list") {
		t.Errorf("result = %s; want the page refused", resultText(t, res))
	}
}

func TestSelect_Export(t *testing.T) {
	url, _ := answering(t, 200, "text/plain", `{"items":[{"id":1,"note":"<b>"},{"id":2,"note":"c"}]}`)
	store, s3 := &fakeExportAssetStore{}, &fakeExportS3Client{}
	deps := defaultExportDeps(store, &fakeExportVersionStore{}, s3)
	tk := buildExportTestToolkit(t, url, &deps)
	res, out := exportWalk(t, tk, exportInput{Connection: "crm", Method: "GET", Path: "/v1/items", Name: "notes", Select: "items[].note"})
	if res.IsError || len(s3.puts) != 1 || string(s3.puts[0].Data) != `["<b>","c"]` {
		t.Fatalf("wrote %+v, %s", s3.puts, renderedText(t, res))
	}
	if out.ContentType != "application/json" || out.SizeBytes != int64(len(`["<b>","c"]`)) {
		t.Errorf("out = %+v; want the JSON selected", out)
	}
	if got := store.inserted[0].Provenance.ToolCalls[0].Parameters["select"]; got != "items[].note" {
		t.Errorf("provenance select = %v", got)
	}
}

func TestSelect_ExportWalk(t *testing.T) {
	up := (&pagedUpstream{t: t, pages: 3, perPage: 2, mode: "cursor"}).start()
	s3 := &fakeExportS3Client{}
	tk := walkExportToolkit(t, up, &fakeExportAssetStore{}, s3)
	res, out := exportWalk(t, tk, exportInput{
		Connection: "crm", Method: "GET", Path: "/v1/x", Name: "ids", Select: "data[].{id: id}",
		Paginate: &PaginateInput{Items: "data", CursorParam: "cursor"},
	})
	if res.IsError || out.ItemsMerged != 6 || len(s3.puts) != 1 || strings.ReplaceAll(string(s3.puts[0].Data), "\n", "") != `[{"id":1},{"id":2},{"id":3},{"id":4},{"id":5},{"id":6}]` {
		t.Errorf("wrote %s, %s", s3.puts[0].Data, renderedText(t, res))
	}
}

func TestSelect_ExportOfWhatItCannotRead(t *testing.T) {
	long := `{"items":["` + strings.Repeat("a", 5000) + `"]}`
	for name, tt := range map[string]struct {
		status        int
		body, expr    string
		budget        int64
		wrote, errHas string
	}{
		"an error answer is written whole": {500, `{"items":"down"}`, "items[]", 0, `{"items":"down"}`, ""},
		"not JSON":                         {200, "hunter2", "items", 0, "", "the response is not JSON"},
		"a value of another type":          {200, `{"items":"hunter2"}`, "abs(items)", 0, "", "takes number"},
		"past the read cap":                {200, long, "items", 0, "", "past the connection's max_response_bytes (4096)"},
		"past the memory budget":           {200, `{"items":[]}`, "items", 1, "", "gateway_memory_budget_exhausted"},
	} {
		t.Run(name, func(t *testing.T) {
			url, _ := answering(t, tt.status, "application/json", tt.body)
			store, s3 := &fakeExportAssetStore{}, &fakeExportS3Client{}
			tk := New("primary")
			if err := tk.AddConnection("crm", map[string]any{"base_url": url, "max_response_bytes": 4096}); err != nil {
				t.Fatal(err)
			}
			tk.SetExportDeps(defaultExportDeps(store, &fakeExportVersionStore{}, s3))
			if tt.budget > 0 {
				tk.memBudget = NewMemBudget(tt.budget)
			}
			res, _ := exportWalk(t, tk, exportInput{Connection: "crm", Method: "GET", Path: "/v1/items", Name: "x", Select: tt.expr})
			if tt.errHas == "" {
				if res.IsError || len(s3.puts) != 1 || string(s3.puts[0].Data) != tt.wrote {
					t.Errorf("wrote %+v, %s; want %s", s3.puts, renderedText(t, res), tt.wrote)
				}
				return
			}
			text := renderedText(t, res)
			if !res.IsError || !strings.Contains(text, tt.errHas) || strings.Contains(text, "hunter2") || len(s3.puts)+len(store.inserted) != 0 {
				t.Errorf("result = %s, %d files; want %q and nothing written", text, len(s3.puts), tt.errHas)
			}
		})
	}
}

// A body the read cap cut is returned as it is: select reads a whole one, and
// the export it is steered to leaves select out, since it would meet the same
// cap.
func TestSelect_ABodyPastTheReadCap(t *testing.T) {
	url, _ := answering(t, 200, "application/json", `{"items":["`+strings.Repeat("a", 9000)+`"]}`)
	tk := New("primary")
	if err := tk.AddConnection("crm", map[string]any{"base_url": url, "max_response_bytes": 4096}); err != nil {
		t.Fatal(err)
	}
	tk.SetExportDeps(defaultExportDeps(&fakeExportAssetStore{}, &fakeExportVersionStore{}, &fakeExportS3Client{}))
	_, out := modelCall(t, tk, selecting("items"), 32<<10)
	if !out.BodyTruncated || out.SelectedBytes != nil || !strings.Contains(out.Hint, "select was not applied") {
		t.Fatalf("truncated %v, selected %v, hint %q", out.BodyTruncated, out.SelectedBytes, out.Hint)
	}
	if out.ExportArguments == nil || out.ExportArguments.Select != "" {
		t.Errorf("export_arguments = %+v; want the call without select", out.ExportArguments)
	}
}

// Expressions written to take gigabytes stop, within the call, at a limit
// that does not depend on them.
func TestSelect_HostileExpressionsStop(t *testing.T) {
	url, hits := answering(t, 200, "application/json", `{"items":["`+strings.Repeat("a", 1000)+`"]}`)
	tk := buildExportTestToolkit(t, url, nil)
	for i, expr := range []string{
		"@" + strings.Repeat("|[@,@][]", 100),
		"@" + strings.Repeat("|[@,@]", 100),
		"items[0]" + strings.Repeat("|[@,@]|join('',@)", 60),
		"@" + strings.Repeat("|{a:@,b:@}", 60) + "|to_string(@)",
	} {
		res, _ := invokeWalkCall(t, tk, selecting(expr))
		if !res.IsError || !strings.Contains(resultText(t, res), "more than one call allows") {
			t.Errorf("%s: %s", strconv.Itoa(i), truncateForLog([]byte(resultText(t, res))))
		}
		if int(hits.Load()) != i+1 {
			t.Errorf("%d: the upstream got %d requests", i, hits.Load())
		}
	}
}

// TestSelect_AFieldThatHoldsNull: select of a field the response carries as
// null answers body null, written out, with no hint that the name may be
// missing (#3122).
func TestSelect_AFieldThatHoldsNull(t *testing.T) {
	url, _ := answering(t, 200, "application/json", `{"reread":null,"name":"inbox"}`)
	tk := buildExportTestToolkit(t, url, nil)
	in := selecting("reread")
	in.Connection, in.Method, in.Path = "crm", "GET", "/plain"
	res, out := invokeWalkCall(t, tk, in)
	raw, err := json.Marshal(out)
	if res.IsError || err != nil || !strings.Contains(string(raw), `"body":null`) {
		t.Fatalf("answer = %s; want body null written out", raw)
	}
	if out.Hint != "" || out.SelectNote != "" {
		t.Errorf("hint %q, select_note %q; want neither", out.Hint, out.SelectNote)
	}
}
