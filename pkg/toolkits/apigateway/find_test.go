package apigateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/calltransform"
)

func finding(find, pattern, sel string) InvokeInput {
	return InvokeInput{Connection: "crm", Method: "GET", Path: "/plain", Find: find, Pattern: pattern, Select: sel}
}

// An 80 KB field holding one code: find returns it with the field's path and
// the text around it, and the answer fits the budget (#3118).
func TestFind_LongFieldWithinBudget(t *testing.T) {
	html := strings.Repeat("<p>lorem ipsum dolor</p>", 3300) + "<p>XK-4410 is discontinued.</p>" + strings.Repeat("<p>sit amet</p>", 200)
	raw, _ := json.Marshal(map[string]any{"id": 7, "body_html": html})
	url, hits := answering(t, 200, "application/json", string(raw))
	tk := cutToolkit(t, url)

	const budget = 4 << 10
	res, out := modelCall(t, tk, finding("XK-4410", "", ""), budget)
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
	if len(out.Matches) != 1 || out.MatchesTotal != 1 || out.Body != nil {
		t.Fatalf("matches %+v total %d body %T", out.Matches, out.MatchesTotal, out.Body)
	}
	m := out.Matches[0]
	if m.Path != "$.body_html" || m.Text != "XK-4410" || !strings.Contains(m.Context, "XK-4410 is discontinued.") {
		t.Errorf("match = %+v", m)
	}
	if out.BodyBytes != int64(len(raw)) {
		t.Errorf("body_bytes = %d; want %d", out.BodyBytes, len(raw))
	}
	text, _ := json.Marshal(res.StructuredContent)
	if len(text) > budget {
		t.Errorf("answer is %d bytes; budget %d", len(text), budget)
	}
}

// pattern returns each match the same way, and select narrows what is searched.
func TestFind_PatternAndSelect(t *testing.T) {
	const body = `{"items": [{"sku": "AB-12", "note": "see CD-9"}, {"sku": "EF-3"}], "footer": "GH-1"}`
	url, _ := answering(t, 200, "application/json", body)
	tk := cutToolkit(t, url)

	_, out := modelCall(t, tk, finding("", `[A-Z]{2}-\d+`, ""), 32<<10)
	if out.MatchesTotal != 4 {
		t.Errorf("whole body: %d matches; want 4: %+v", out.MatchesTotal, out.Matches)
	}
	_, out = modelCall(t, tk, finding("", `[A-Z]{2}-\d+`, "items[].sku"), 32<<10)
	got := make([]string, 0, len(out.Matches))
	for _, m := range out.Matches {
		got = append(got, m.Path+"="+m.Text)
	}
	if strings.Join(got, " ") != "$[0]=AB-12 $[1]=EF-3" {
		t.Errorf("selected matches = %v", got)
	}
}

// No match is matches: [] in the answer, not an absent field.
func TestFind_NoMatchIsEmptyList(t *testing.T) {
	url, _ := answering(t, 200, "application/json", `{"a": "b"}`)
	res, out := modelCall(t, cutToolkit(t, url), finding("zzz", "", ""), 32<<10)
	if out.Matches == nil || len(out.Matches) != 0 {
		t.Fatalf("matches = %#v", out.Matches)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(raw), `"matches":[]`) {
		t.Errorf("answer = %s; want matches: []", raw)
	}
	_, out = modelCall(t, cutToolkit(t, url), InvokeInput{Connection: "crm", Method: "GET", Path: "/plain"}, 32<<10)
	if raw, _ := json.Marshal(out); strings.Contains(string(raw), "matches") {
		t.Errorf("a call with no find carries no matches: %s", raw)
	}
}

// A body that is text is searched as one field, at $.
func TestFind_TextBody(t *testing.T) {
	url, _ := answering(t, 200, "text/plain", "line one\nline two has the word\n")
	_, out := modelCall(t, cutToolkit(t, url), finding("word", "", ""), 32<<10)
	if len(out.Matches) != 1 || out.Matches[0].Path != "$" || out.Matches[0].Offset != 26 {
		t.Errorf("matches = %+v", out.Matches)
	}
}

// More matches than the cap: the first 50 are returned, the total and a note
// say there are more.
func TestFind_Cap(t *testing.T) {
	url, _ := answering(t, 200, "text/plain", strings.Repeat("hit ", 80))
	_, out := modelCall(t, cutToolkit(t, url), finding("hit", "", ""), 64<<10)
	if len(out.Matches) != 50 || out.MatchesTotal != 80 || !strings.Contains(out.MatchesNote, "first 50 of 80") {
		t.Errorf("%d matches, total %d, note %q", len(out.Matches), out.MatchesTotal, out.MatchesNote)
	}
}

// A find that cannot run is refused with nothing sent upstream.
func TestFind_RefusedBeforeSending(t *testing.T) {
	url, hits := answering(t, 200, "application/json", `{}`)
	tk := cutToolkit(t, url)
	covered := calltransform.With(context.Background(), maskedCall{})
	for name, tc := range map[string]struct {
		ctx  context.Context
		in   InvokeInput
		want string
	}{
		"both":       {context.Background(), finding("a", "b", ""), "not both"},
		"bad":        {context.Background(), finding("", "(", ""), "does not compile"},
		"empty":      {context.Background(), finding("", "x?", ""), "matches empty text"},
		"covered":    {covered, finding("a", "", ""), "transform covers"},
		"raw passes": {WithRawPassthrough(context.Background(), &RawPassthrough{Sink: newCaptureSink()}), finding("a", "", ""), "raw passthrough"},
	} {
		t.Run(name, func(t *testing.T) {
			res, _, err := tk.handleInvoke(tc.ctx, nil, tc.in)
			if err != nil || !res.IsError || !strings.Contains(resultText(t, res), tc.want) {
				t.Errorf("res = %v, %v; want refusal %q", resultText(t, res), err, tc.want)
			}
		})
	}
	if hits.Load() != 0 {
		t.Errorf("hits = %d; nothing may be sent", hits.Load())
	}
}

// A walk's merged pages are searched the same way.
func TestFind_Walk(t *testing.T) {
	up := (&pagedUpstream{t: t, pages: 3, perPage: 2, mode: "cursor"}).start()
	tk := walkInvokeToolkit(t, up, true)
	in := InvokeInput{
		Connection: "crm", Method: "GET", Path: "/v1/x", Select: "data[].{id: id}",
		Paginate: &PaginateInput{Items: "data", CursorParam: "cursor"}, Pattern: `^[56]$`,
	}
	res, out := invokeWalkCall(t, tk, in)
	if res.IsError {
		t.Fatal(resultText(t, res))
	}
	if out.Body != nil || out.MatchesTotal != 2 || out.Matches[0].Path != "$[4].id" || out.Matches[1].Path != "$[5].id" {
		t.Fatalf("walk: body %T, %d matches %+v", out.Body, out.MatchesTotal, out.Matches)
	}
}
