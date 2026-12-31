package pagewalk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// searchRequester answers a POST search of total rows, paged by the fields of
// the body the way the API pages: by offset, or by the cursor it hands out.
type searchRequester struct {
	total  int
	cursor func(next int) any
	bodies []string
}

func (s *searchRequester) Do(_ context.Context, target Target) (*http.Response, error) {
	text, isText := target.Body.(string)
	if !isText {
		raw, err := json.Marshal(target.Body)
		if err != nil {
			return nil, fmt.Errorf("writing the body: %w", err)
		}
		text = string(raw)
	}
	s.bodies = append(s.bodies, text)
	var req struct {
		Offset json.Number `json:"offset"`
		Cursor any         `json:"cursor"`
		Page   struct {
			Offset int `json:"offset"`
		} `json:"page"`
	}
	dec := json.NewDecoder(strings.NewReader(strings.ReplaceAll(text, `"offset":"`, `"offset_text":"`)))
	if err := dec.Decode(&req); err != nil {
		return nil, fmt.Errorf("reading the body: %w", err)
	}
	at := req.Page.Offset
	if n, err := req.Offset.Int64(); err == nil {
		at = int(n)
	}
	if req.Cursor != nil {
		_, _ = fmt.Sscan(strings.TrimPrefix(fmt.Sprint(req.Cursor), "c"), &at)
	}
	out := map[string]any{"rows": []int{}}
	var rows []int
	for i := at; i < min(at+2, s.total); i++ {
		rows = append(rows, i)
	}
	if rows != nil {
		out["rows"] = rows
	}
	if s.cursor != nil && at+2 < s.total {
		out["next_cursor"] = s.cursor(at + 2)
	}
	raw, _ := json.Marshal(out)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
}

func (*searchRequester) ReadPage(resp *http.Response) (Page, error) {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Page{}, fmt.Errorf("reading the page: %w", err)
	}
	return Page{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

// A walk by a field of the body reads every row once, in each form the body
// and the field are sent in, and never writes to the caller's own body.
func TestWalk_PagesByAFieldOfTheBody(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     any
		paginate PaginateInput
		cursor   func(int) any
		last     string
	}{
		{
			"an offset in an object",
			map[string]any{"q": "open", "offset": float64(0)},
			PaginateInput{PageParam: "offset", PageStep: 2},
			nil, `{"offset":6,"q":"open"}`,
		},
		{
			"an offset in a string of JSON, its other numbers as written", `{"offset": 0, "account": 12345678901234567890, "q": "a<b"}`,
			PaginateInput{PageParam: "offset", PageStep: 2},
			nil, `{"account":12345678901234567890,"offset":6,"q":"a<b"}`,
		},
		{
			"a nested offset",
			map[string]any{"page": map[string]any{"offset": float64(0), "limit": float64(2)}},
			PaginateInput{PageParam: "page.offset", PageStep: 2},
			nil, `{"page":{"limit":2,"offset":6}}`,
		},
		{
			"a cursor the body does not hold yet",
			map[string]any{"q": "open"},
			PaginateInput{CursorParam: "cursor"},
			func(n int) any { return fmt.Sprint("c", n) }, `{"cursor":"c4","q":"open"}`,
		},
		{
			"a cursor given as a number",
			map[string]any{"cursor": nil},
			PaginateInput{CursorParam: "cursor"},
			func(n int) any { return n }, `{"cursor":4}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, _ := json.Marshal(tc.body)
			req, merge := &searchRequester{total: 5, cursor: tc.cursor}, &InlineMerge{}
			tc.paginate.Items, tc.paginate.In = "rows", InBody
			w, err := New(Options{
				Paginate: tc.paginate, Requester: req, Sink: merge.Add,
				Address: AddressSpec{BaseURL: "https://api.example.com", Path: "/search", Body: tc.body},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := w.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got, _ := json.Marshal(merge.Merged()); string(got) != "[0,1,2,3,4]" || w.Stats.StoppedBy != StoppedByEnd {
				t.Errorf("merged = %s, stopped by %s", got, w.Stats.StoppedBy)
			}
			if got := req.bodies[len(req.bodies)-1]; got != tc.last {
				t.Errorf("the last page was asked for with %s; want %s", got, tc.last)
			}
			if after, _ := json.Marshal(tc.body); !bytes.Equal(after, before) {
				t.Errorf("the caller's body became %s; it was %s", after, before)
			}
		})
	}
}

func TestBodyAddress_Forms(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  any
		field string
		set   any
		want  any
	}{
		{"a number stays a number", map[string]any{"after": float64(1)}, "after", "7", map[string]any{"after": json.Number("7")}},
		{"text stays text", map[string]any{"offset": "0"}, "offset", json.Number("7"), map[string]any{"offset": "7"}},
		{"text in place of a number", map[string]any{"after": float64(1)}, "after", "c7", map[string]any{"after": "c7"}},
		{"a field named with a dot", map[string]any{"page.offset": "0"}, "page.offset", "7", map[string]any{"page.offset": "7"}},
		{"a nested field not there yet", map[string]any{"page": nil}, "page.cursor", "c7", map[string]any{"page": map[string]any{"cursor": "c7"}}},
		{"a string of JSON goes out as one", `{"after": "a"}`, "after", "c7", `{"after":"c7"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := NewAddress(AddressSpec{BaseURL: "https://api.example.com", Body: tc.body, In: InBody})
			if err != nil {
				t.Fatal(err)
			}
			if got := a.Target().Body; !reflect.DeepEqual(got, tc.body) {
				t.Errorf("the first page's body = %v; want it as given", got)
			}
			setParam(t, a, tc.field, tc.set)
			if got := a.Target().Body; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("body = %#v; want %#v", got, tc.want)
			}
			if got := a.Param(tc.field); got != pathtemplate.ScalarString(tc.set) {
				t.Errorf("Param = %q; want what was set", got)
			}
		})
	}
	a, err := NewAddress(AddressSpec{BaseURL: "https://api.example.com", Body: map[string]any{"page": "x"}, In: InBody})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetParam("page.cursor", "c"); err == nil || !strings.Contains(err.Error(), "is not an object") {
		t.Errorf("a field under a string was written: %v", err)
	}
}

func TestNew_InBodyRefusals(t *testing.T) {
	const base = "https://api.example.com"
	offset := PaginateInput{Items: "rows", In: InBody, PageParam: "offset"}
	for _, tc := range []struct {
		name     string
		paginate PaginateInput
		address  AddressSpec
		want     string
	}{
		{"no body", offset, AddressSpec{BaseURL: base}, "body must be a JSON object"},
		{"a body that is text", offset, AddressSpec{BaseURL: base, Body: "offset=1"}, "body must be a JSON object"},
		{"a list", offset, AddressSpec{BaseURL: base, Body: []any{1}}, "body must be a JSON object"},
		{"JSON and more after it", offset, AddressSpec{BaseURL: base, Body: `{"offset":0} {}`}, "body must be a JSON object"},
		{"no starting value", offset, AddressSpec{BaseURL: base, Body: map[string]any{}, Query: map[string]any{"offset": 0}}, "body does not carry it"},
		{"a starting value that is no number", offset, AddressSpec{BaseURL: base, Body: map[string]any{"offset": "x"}}, "the value in body is not an integer"},
		{"the url of a fetch", offset, AddressSpec{BaseURL: base, Body: map[string]any{"url": base, "offset": 0}, WalkBodyURL: true}, "leave in out"},
		{"no base url", offset, AddressSpec{Body: map[string]any{"offset": 0}}, "must include scheme and host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(Options{Paginate: tc.paginate, Address: tc.address}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v; want %q", err, tc.want)
			}
		})
	}
}

// A fetched document's own url carries the starting value of its page
// parameter, since that is the address the walk moves.
func TestNew_AFetchStartsFromItsURL(t *testing.T) {
	p := PaginateInput{Items: "rows", PageParam: "page"}
	spec := AddressSpec{Path: "/util/fetch", WalkBodyURL: true, Body: map[string]any{"url": "https://files.example.com/r?page=1"}}
	if _, err := New(Options{Paginate: p, Address: spec}); err != nil {
		t.Errorf("a url carrying page=1 was refused: %v", err)
	}
	spec.Body = map[string]any{"url": "https://files.example.com/r"}
	if _, err := New(Options{Paginate: p, Address: spec}); err == nil || !strings.Contains(err.Error(), "the query of body.url does not carry it") {
		t.Errorf("err = %v", err)
	}
}
