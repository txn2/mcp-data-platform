package pagewalk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// scripted answers each request with the next of its bodies, recording what
// was asked.
type scripted struct {
	bodies  []string
	targets []Target
}

func (s *scripted) Do(_ context.Context, t Target) (*http.Response, error) {
	// What the upstream reads of the request: the query sent as it is
	// written and the encoded one. The address moves the map it holds.
	sent := pathtemplate.QueryValues(t.RawQuery)
	maps.Copy(sent, t.Query)
	t.Query = sent
	s.targets = append(s.targets, t)
	i := min(len(s.targets), len(s.bodies)) - 1
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(s.bodies[i]))}, nil
}

func (*scripted) ReadPage(resp *http.Response) (Page, error) {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Page{}, fmt.Errorf("reading the page: %w", err)
	}
	return Page{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

func walkScripted(t *testing.T, s *scripted, p PaginateInput) (*Walk, int, error) {
	t.Helper()
	merged := 0
	w, err := New(Options{
		Paginate: p, Address: AddressSpec{BaseURL: "https://api.example.com", Path: "/v3/contacts", Query: map[string]any{"limit": 2}},
		Requester: s, Sink: func(items []json.RawMessage) error { merged += len(items); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	err = w.Run(context.Background())
	return w, merged, err
}

var threePages = []string{
	`{"results":[1,2],"paging":{"next":{"after":"NTA="}}}`,
	`{"results":[3,4],"paging":{"next":{"after":"MTAw"}}}`,
	`{"results":[5]}`,
}

// A walk told where the cursor is reads every page of an API that keeps it
// where nothing looks by itself (#3566), whatever form the field takes.
func TestWalk_CursorField(t *testing.T) {
	for name, tc := range map[string]struct {
		bodies []string
		p      PaginateInput
		sent   []any // cursor_param on each request
		param  string
	}{
		"a dotted path": {threePages, PaginateInput{Items: "results", CursorParam: "after", CursorField: "paging.next.after"}, []any{nil, "NTA=", "MTAw"}, "after"},
		"a top-level name": {
			[]string{`{"results":[1],"continuation":"b"}`, `{"results":[2],"continuation":"c"}`, `{"results":[3],"continuation":null}`},
			PaginateInput{Items: "results", CursorParam: "ct", CursorField: "continuation"},
			[]any{nil, "b", "c"},
			"ct",
		},
		"a number past what a float holds": {
			[]string{`{"results":[1],"page":{"last":9007199254740993}}`, `{"results":[2],"page":{"last":9007199254740995}}`, `{"results":[3],"page":{}}`},
			PaginateInput{Items: "results", CursorParam: "since", CursorField: "page.last"},
			[]any{nil, "9007199254740993", "9007199254740995"},
			"since",
		},
		"a URL": {
			[]string{
				`{"results":[1],"nav":{"more":"https://api.example.com/v3/contacts?at=2"}}`,
				`{"results":[2],"nav":{"more":"https://api.example.com/v3/contacts?at=3"}}`, `{"results":[3],"nav":{"more":""}}`,
			},
			PaginateInput{Items: "results", CursorField: "nav.more"},
			[]any{nil, "2", "3"},
			"at",
		},
		"ahead of the built-in names": {
			[]string{`{"results":[1],"next_cursor":"wrong","c":"b"}`, `{"results":[2],"next_cursor":"wrong","c":"c"}`, `{"results":[3],"next_cursor":"wrong"}`},
			PaginateInput{Items: "results", CursorParam: "ct", CursorField: "c"},
			[]any{nil, "b", "c"},
			"ct",
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &scripted{bodies: tc.bodies}
			w, _, err := walkScripted(t, s, tc.p)
			if err != nil {
				t.Fatal(err)
			}
			if w.Stats.PagesFetched != 3 || w.Stats.StoppedBy != StoppedByEnd || w.Stats.WalkNote != "" {
				t.Fatalf("stats = %+v; want 3 pages, end, no note", w.Stats)
			}
			for i, want := range tc.sent {
				if got := s.targets[i].Query[tc.param]; got != want {
					t.Errorf("request %d sent %s=%v, want %v", i+1, tc.param, got, want)
				}
			}
		})
	}
}

// A field no page had is said to be missing: a misspelled path would otherwise
// read as a collection of one page.
func TestWalk_CursorFieldNoPageHas(t *testing.T) {
	for name, bodies := range map[string][]string{
		"items": threePages, "no items": {`{"results":[]}`}, "a parent that is null": {`{"results":[1],"paging":null}`}, "a body that is a list": {`[1]`},
	} {
		items := "results"
		if name == "a body that is a list" {
			items = "$"
		}
		w, _, err := walkScripted(t, &scripted{bodies: bodies}, PaginateInput{Items: items, CursorParam: "after", CursorField: "paging.nxt.after"})
		if err != nil {
			t.Fatal(err)
		}
		if w.Stats.PagesFetched != 1 || !strings.Contains(w.Stats.WalkNote, `"paging.nxt.after"`) {
			t.Errorf("%s: stats = %+v; want one page and a note naming the path", name, w.Stats)
		}
	}
	w, _, err := walkScripted(t, &scripted{bodies: []string{`{"results":[],"paging":{"next":{"after":null}}}`}},
		PaginateInput{Items: "results", CursorParam: "after", CursorField: "paging.next.after"})
	if err != nil || w.Stats.WalkNote != "" {
		t.Errorf("a field that is there and empty: note = %q, %v; want none", w.Stats.WalkNote, err)
	}
}

// A walk that cannot go on where the caller pointed it fails, naming the page.
func TestWalk_CursorFieldFailures(t *testing.T) {
	const link = `{"results":[1],"nav":{"more":"https://api.example.com/v3/contacts?at=2"}}`
	for name, tc := range map[string]struct {
		bodies []string
		p      PaginateInput
		want   []string
	}{
		"the same cursor twice": {
			[]string{`{"results":[1],"c":"b"}`, `{"results":[2],"c":"b"}`},
			PaginateInput{Items: "results", CursorParam: "ct", CursorField: "c"},
			[]string{"page 2", "same cursor"},
		},
		"a built-in cursor twice": {
			[]string{`{"results":[1],"next_cursor":"b"}`, `{"results":[2],"next_cursor":"b"}`},
			PaginateInput{Items: "results", CursorParam: "ct"},
			[]string{"page 2", "same cursor"},
		},
		"the same link twice":        {[]string{link, link}, PaginateInput{Items: "results", CursorField: "nav.more"}, []string{"page 2", "same cursor or link"}},
		"another host":               {[]string{`{"results":[1],"u":"https://evil.example.net/x"}`}, PaginateInput{Items: "results", CursorField: "u"}, []string{"page 1", "pinned to api.example.com"}},
		"an object":                  {threePages, PaginateInput{Items: "results", CursorParam: "after", CursorField: "paging.next"}, []string{"page 1", "field inside it"}},
		"true":                       {[]string{`{"results":[1],"more":true}`}, PaginateInput{Items: "results", CursorParam: "after", CursorField: "more"}, []string{"no cursor"}},
		"no parameter to send it as": {threePages, PaginateInput{Items: "results", CursorField: "paging.next.after"}, []string{"cursor_param"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := walkScripted(t, &scripted{bodies: tc.bodies}, tc.p)
			if err == nil {
				t.Fatal("want an error")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "NTA=") {
				t.Errorf("error %q repeats the cursor", err)
			}
		})
	}
	if _, err := New(Options{Paginate: PaginateInput{Items: "a", CursorField: "c", PageParam: "page"}}); err == nil || !strings.Contains(err.Error(), "send one") {
		t.Errorf("cursor_field with page_param: %v", err)
	}
}

// A walk that ends while the page still names a way on says which field and
// what to pass, and never the cursor. It is not said of a page that ends the
// collection.
func TestUnfollowedNote(t *testing.T) {
	for name, tc := range map[string]struct {
		body, param, sent, want string
	}{
		"nested, by the ticket":             {`{"paging":{"next":{"after":"SECRET="}}}`, "after", "", "paging.next.after"},
		"without a cursor_param":            {`{"paging":{"next":{"after":"SECRET="}}}`, "", "", "paging.next.after"},
		"named as the parameter":            {`{"starting_after":"SECRET"}`, "starting_after", "", "starting_after"},
		"named as the parameter's end":      {`{"after":"SECRET"}`, "page.after", "", "after"},
		"a slack page":                      {`{"response_metadata":{"next_cursor":"SECRET"}}`, "cursor", "", "response_metadata.next_cursor"},
		"json:api":                          {`{"links":{"next":"https://api.example.com/SECRET"}}`, "", "", "links.next"},
		"hal":                               {`{"_links":{"next":{"href":"https://api.example.com/SECRET"}}}`, "", "", "_links.next.href"},
		"relay":                             {`{"pageInfo":{"hasNextPage":true,"endCursor":"SECRET"}}`, "after", "", "pageInfo.endCursor"},
		"relay at the end":                  {`{"pageInfo":{"hasNextPage":false,"endCursor":"SECRET"}}`, "after", "", ""},
		"a page number":                     {`{"meta":{"next_page":3}}`, "page", "", "meta.next_page"},
		"one page":                          {`{"results":[1]}`, "after", "", ""},
		"an empty cursor":                   {`{"paging":{"next":null},"after":""}`, "after", "", ""},
		"the cursor it was asked with":      {`{"after":"SECRET"}`, "after", "SECRET", ""},
		"the page it is":                    {`{"page":1,"meta":{"page":1}}`, "page", "", ""},
		"only that there is more":           {`{"meta":{"next":true}}`, "", "", ""},
		"a field of an item":                {`{"results":{"next":"SECRET"}}`, "", "", ""},
		"deeper than it is looked for":      {`{"meta":{"meta":{"meta":{"meta":{"next":"SECRET"}}}}}`, "", "", ""},
		"a name no path can hold":           {`{"meta":{"a.next":"SECRET"}}`, "a.next", "", ""},
		"a name longer than a note repeats": {`{"meta":{"next` + strings.Repeat("_", 70) + `":"SECRET"}}`, "", "", ""},
		"a list":                            {`[1]`, "after", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			note := unfollowedNote(parseJSON([]byte(tc.body)), tc.param, tc.sent)
			if tc.want == "" {
				if note != "" {
					t.Errorf("note = %q, want none", note)
				}
				return
			}
			if !strings.Contains(note, `cursor_field "`+tc.want+`"`) {
				t.Errorf("note = %q, want it to name %s", note, tc.want)
			}
			if strings.Contains(note, "SECRET") {
				t.Errorf("note %q repeats the value", note)
			}
			isURL := strings.Contains(tc.body, "https://")
			if got := strings.Contains(note, "cursor_param"); got != (tc.param == "" && !isURL) {
				t.Errorf("note = %q; naming cursor_param = %v", note, got)
			}
		})
	}
}

// The walk of the ticket, without the setting: one page, and the note.
func TestWalk_NotesWhatItDidNotFollow(t *testing.T) {
	w, merged, err := walkScripted(t, &scripted{bodies: threePages}, PaginateInput{Items: "results", CursorParam: "after"})
	if err != nil {
		t.Fatal(err)
	}
	if merged != 2 || w.Stats.StoppedBy != StoppedByEnd || !strings.Contains(w.Stats.WalkNote, `"paging.next.after"`) {
		t.Errorf("merged %d, stats %+v", merged, w.Stats)
	}
	w, _, err = walkScripted(t, &scripted{bodies: threePages[2:]}, PaginateInput{Items: "results", CursorParam: "after"})
	if err != nil || w.Stats.WalkNote != "" {
		t.Errorf("a collection of one page: note %q, %v", w.Stats.WalkNote, err)
	}
	w, _, err = walkScripted(t, &scripted{bodies: []string{`{"results":[],"paging":{"next":{"after":"x"}}}`}}, PaginateInput{Items: "results", CursorParam: "after"})
	if err != nil || w.Stats.WalkNote != "" {
		t.Errorf("a page with no items: note %q, %v", w.Stats.WalkNote, err)
	}
}

// A call nothing walks reports the same field in pagination.
func TestDetectOrNote(t *testing.T) {
	info := DetectOrNote(nil, map[string]any{"paging": map[string]any{"next": map[string]any{"after": "SECRET"}}})
	if info == nil || info.HasMore || info.NextCursor != "" || !strings.Contains(info.Note, `"paging.next.after"`) || strings.Contains(info.Note, "SECRET") {
		t.Errorf("DetectOrNote = %+v", info)
	}
	if info := DetectOrNote(nil, map[string]any{"next_cursor": "b"}); info == nil || info.NextCursor != "b" || info.Note != "" {
		t.Errorf("a known cursor = %+v", info)
	}
	if info := DetectOrNote(nil, map[string]any{"results": []any{}}); info != nil {
		t.Errorf("one page = %+v, want nil", info)
	}
}
