package pagewalk

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// refuseDots stands in for the gateway's validatePath.
func refuseDots(p string) error {
	if strings.Contains(p, "..") {
		return errors.New("path must not contain \"..\" segments")
	}
	return nil
}

func TestPathAddress_FollowURL(t *testing.T) {
	cases := []struct{ name, base, next, wantPath, wantErr, wantQuery string }{
		{
			name: "same host", base: "https://api.example.com", next: "https://api.example.com/v1/items?cursor=abc&x=1&x=2",
			wantPath: "/v1/items", wantQuery: "cursor=abc&x=1&x=2",
		},
		{
			name: "under base path", base: "https://api.example.com/api/v2/", next: "https://api.example.com/api/v2/items?page=2",
			wantPath: "/items", wantQuery: "page=2",
		},
		{name: "base path itself", base: "https://api.example.com/api", next: "https://api.example.com/api?page=2", wantPath: "/"},
		{name: "outside base path", base: "https://api.example.com/api/v2", next: "https://api.example.com/other/items", wantErr: "outside the connection's base path"},
		{name: "other host", base: "https://api.example.com", next: "https://evil.example.com/v1/items", wantErr: "pinned to api.example.com"},
		// An API behind a TLS-terminating proxy writes http:// links; the page
		// is requested through base_url regardless (#1543).
		{name: "other scheme same host", base: "https://api.example.com", next: "http://api.example.com/v1/items?page=2", wantPath: "/v1/items", wantQuery: "page=2"},
		{name: "relative", base: "https://api.example.com", next: "/v1/items?cursor=x", wantErr: "not an absolute URL"},
		{name: "userinfo", base: "https://api.example.com", next: "https://u:p@api.example.com/v1/items", wantErr: "userinfo"},
		{name: "dot segment", base: "https://api.example.com", next: "https://api.example.com/v1/../admin", wantErr: "must not contain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, err := newPathAddress(AddressSpec{BaseURL: tc.base, Path: "/v1/items", Body: "kept", ValidatePath: refuseDots})
			if err != nil {
				t.Fatal(err)
			}
			err = a.FollowURL(tc.next)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v; want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := a.Target()
			if got.Path != tc.wantPath {
				t.Errorf("path = %q; want %q", got.Path, tc.wantPath)
			}
			if tc.wantQuery != "" && got.RawQuery != tc.wantQuery {
				t.Errorf("query = %q; want %q", got.RawQuery, tc.wantQuery)
			}
			if got.Body != "kept" {
				t.Errorf("a path address must carry the body unchanged; got %v", got.Body)
			}
		})
	}
}

// TestPathAddress_FollowsALinkAsItIsWritten: the next page is asked for at the
// address the link has, its escapes and its query unchanged, and a route rule
// reads the path of it as it reads the first page's (#3727, #3728).
func TestPathAddress_FollowsALinkAsItIsWritten(t *testing.T) {
	for _, tc := range []struct{ name, base, next, path, ruled, query string }{
		{"an encoded colon", "https://api.example.com", "https://api.example.com/v2/shipments/wh%3A7/events?page=2", "/v2/shipments/wh%3A7/events", "/v2/shipments/wh:7/events", "page=2"},
		{"an encoded slash", "https://api.example.com", "https://api.example.com/files/a%2Fb/parts?page=2", "/files/a%2Fb/parts", "/files/a%2Fb/parts", "page=2"},
		{"an email address", "https://api.example.com", "https://api.example.com/members/ana%40example.com/orders?page=2", "/members/ana%40example.com/orders", "/members/ana%40example.com/orders", "page=2"},
		{"an email address the upstream leaves readable", "https://api.example.com", "https://api.example.com/members/ana@example.com/orders?page=2", "/members/ana%40example.com/orders", "/members/ana%40example.com/orders", "page=2"},
		{"a structured query", "https://api.example.com", "https://api.example.com/orders?fields=(id,lines:(sku,qty))&cursor=ab==", "/orders", "/orders", "fields=(id,lines:(sku,qty))&cursor=ab=="},
		{"a query with what a query cannot hold", "https://api.example.com", "https://api.example.com/orders?q=a b|c", "/orders", "/orders", "q=a%20b%7Cc"},
		{"a base path the link escapes otherwise", "https://api.example.com/~acme/v1/", "https://api.example.com/%7Eacme/v1/orders/a%2Fb?page=2", "/orders/a%2Fb", "/orders/a%2Fb", "page=2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := newPathAddress(AddressSpec{BaseURL: tc.base, Path: "/first", Ruled: "/first", RawQuery: "page=1", Query: map[string]any{"limit": 5}, ValidatePath: pathtemplate.ValidateCallerPath})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.FollowURL(tc.next); err != nil {
				t.Fatal(err)
			}
			got := a.Target()
			if got.Path != tc.path || got.Ruled != tc.ruled || got.RawQuery != tc.query || len(got.Query) != 0 {
				t.Errorf("target = %+v; want path %q read by rules as %q, query %q", got, tc.path, tc.ruled, tc.query)
			}
		})
	}
	for _, link := range []string{"https://api.example.com/v1/%2e%2e/admin", "https://api.example.com/v1//admin"} {
		a, _ := newPathAddress(AddressSpec{BaseURL: "https://api.example.com", ValidatePath: pathtemplate.ValidateCallerPath})
		if err := a.FollowURL(link); err == nil {
			t.Errorf("the link %s was followed to %q", link, a.Target().Path)
		}
	}
	a, _ := newPathAddress(AddressSpec{BaseURL: "https://api.example.com/a%2Fb"})
	if err := a.FollowURL("https://api.example.com/a/b/orders"); err == nil {
		t.Errorf("a link outside the base path was followed to %q", a.Target().Path)
	}
}

// TestPathAddress_AParameterThatStandsInThePath is #3728: a walk reads and
// moves the page parameter where the caller wrote it, and leaves the rest of
// that query as it was written.
func TestPathAddress_AParameterThatStandsInThePath(t *testing.T) {
	a, _ := newPathAddress(AddressSpec{
		BaseURL: "https://api.example.com", Path: "/orders", RawQuery: "fields=(id,l:(sku))&page=3", Query: map[string]any{"limit": 5},
	})
	if got := a.Param("page"); got != "3" {
		t.Fatalf("Param(page) = %q; want 3", got)
	}
	if _, err := advancePageParam(a, PaginateInput{PageParam: "page", PageStep: 1}); err != nil {
		t.Fatal(err)
	}
	setParam(t, a, "cursor", "c1")
	got := a.Target()
	if got.RawQuery != "fields=(id,l:(sku))&page=4" || fmt.Sprint(got.Query) != "map[cursor:c1 limit:5]" {
		t.Errorf("the next page is asked for with %q and %v", got.RawQuery, got.Query)
	}
}

func TestPathAddress_ParamsRoundTrip(t *testing.T) {
	a, _ := newPathAddress(AddressSpec{BaseURL: "https://api.example.com", Query: map[string]any{"page": []any{float64(3)}}})
	if got := a.Param("page"); got != "3" {
		t.Errorf("Param(page) = %q; want 3 (first of a repeated value)", got)
	}
	if got := a.Param("missing"); got != "" {
		t.Errorf("Param(missing) = %q", got)
	}
	setParam(t, a, "cursor", "abc")
	if a.Target().Query["cursor"] != "abc" {
		t.Errorf("query = %v", a.Target().Query)
	}
	// A nil query still accepts a parameter, and a nil ValidatePath accepts
	// every path.
	b, _ := newPathAddress(AddressSpec{BaseURL: "https://api.example.com"})
	setParam(t, b, "cursor", "x")
	if b.Target().Query["cursor"] != "x" {
		t.Errorf("query = %v", b.Target().Query)
	}
	if err := b.FollowURL("https://api.example.com/v1/../x"); err != nil {
		t.Errorf("nil ValidatePath refused a path: %v", err)
	}
}

// A page parameter a walk cannot use is said to be wrong where the call has a
// query: in path, or in query_params.
func TestNew_APageParameterInPathThatIsNoNumber(t *testing.T) {
	for query, want := range map[string]string{
		"page=x":  `the value in the query is not an integer: "x"`,
		"limit=5": "the query does not carry it",
	} {
		_, err := New(Options{
			Paginate: PaginateInput{Items: "data", PageParam: "page"},
			Address:  AddressSpec{BaseURL: "https://api.example.com", Path: "/orders", RawQuery: query},
		})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a walk of ?%s: %v; want %q", query, err, want)
		}
	}
}

func TestFetchAddress(t *testing.T) {
	const start = "https://files.example.com/report?f=(id,l:(sku))&sig=1"
	body := map[string]any{"url": start, "method": "GET"}
	a, err := NewAddress(AddressSpec{Path: "/util/fetch", Body: body, WalkBodyURL: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.(*fetchAddress); !ok {
		t.Fatalf("picked %T", a)
	}
	setParam(t, a, "cursor", "c2")
	if got := a.Param("cursor"); got != "c2" {
		t.Errorf("Param = %q", got)
	}
	target := a.Target()
	got, _ := target.Body.(map[string]any)
	if u := got["url"]; u != "https://files.example.com/report?f=(id,l:(sku))&sig=1&cursor=c2" {
		t.Errorf("body url = %v", u)
	}
	if target.Path != "/util/fetch" {
		t.Errorf("a fetch address must carry the path unchanged; got %q", target.Path)
	}
	if body["url"] != start {
		t.Errorf("the caller's body was mutated: %v", body)
	}
	if err := a.FollowURL("https://other.example.com/next"); err == nil || !strings.Contains(err.Error(), "pinned to files.example.com") {
		t.Errorf("foreign host accepted: %v", err)
	}
	// A fetched page is requested at the link itself, so the scheme is
	// part of the pin here, unlike a proxied connection's.
	if err := a.FollowURL("http://files.example.com/next"); err == nil || !strings.Contains(err.Error(), "pinned to https://files.example.com") {
		t.Errorf("scheme downgrade accepted on a fetch address: %v", err)
	}
	if err := a.FollowURL("https://files.example.com/next?page=2"); err != nil {
		t.Errorf("same-host link refused: %v", err)
	}
	if _, err := NewAddress(AddressSpec{Body: map[string]any{"url": "not a url"}, WalkBodyURL: true}); err == nil {
		t.Error("relative body url accepted")
	}
}

// TestFetchAddress_BodyAsJSONString: the gateway passes a body sent as a
// string of JSON through as JSON, so a fetch_url body in that form is the
// same document and is walked the same way.
func TestFetchAddress_BodyAsJSONString(t *testing.T) {
	a, err := NewAddress(AddressSpec{Path: "/util/fetch", Body: `{"url": "https://files.example.com/report?page=1"}`, WalkBodyURL: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.(*fetchAddress); !ok {
		t.Fatalf("a JSON-string body picked %T", a)
	}
	if err := a.FollowURL("https://files.example.com/report?page=2"); err != nil {
		t.Fatalf("same-host link refused: %v", err)
	}
	got, _ := a.Target().Body.(map[string]any)
	if got["url"] != "https://files.example.com/report?page=2" {
		t.Errorf("body url = %v", got["url"])
	}
	for _, body := range []any{"not json", `["url"]`, `null`, `{"url": 1}`, 7} {
		a, err := NewAddress(AddressSpec{BaseURL: "https://api.example.com", Body: body, WalkBodyURL: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := a.(*pathAddress); !ok {
			t.Errorf("body %v picked %T", body, a)
		}
	}
}

func TestNewAddress_PicksByBody(t *testing.T) {
	a, err := NewAddress(AddressSpec{BaseURL: "https://api.example.com", Body: map[string]any{"url": "https://h/x"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.(*pathAddress); !ok {
		t.Errorf("a proxied connection picked %T", a)
	}
	a, err = NewAddress(AddressSpec{BaseURL: "https://api.example.com", Body: map[string]any{"k": 1}, WalkBodyURL: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.(*pathAddress); !ok {
		t.Errorf("a body without a url picked %T", a)
	}
	if _, err := NewAddress(AddressSpec{BaseURL: "nope"}); err == nil {
		t.Error("bad base_url accepted")
	}
}

func TestNextPage_Precedence(t *testing.T) {
	newAddr := func() *pathAddress {
		a, _ := newPathAddress(AddressSpec{BaseURL: "https://api.example.com", Query: map[string]any{"page": "1"}})
		return a
	}
	t.Run("url wins over cursor and page", func(t *testing.T) {
		a := newAddr()
		sig := &PaginationInfo{NextURL: "https://api.example.com/v1?cursor=z", NextCursor: "ignored"}
		got, err := nextPage(a, PaginateInput{CursorParam: "cursor", PageParam: "page", PageStep: 1}, sig, 1)
		if err != nil || got != sig || a.path != "/v1" {
			t.Errorf("got %+v err %v path %q", got, err, a.path)
		}
	})
	t.Run("cursor wins over page", func(t *testing.T) {
		a := newAddr()
		sig := &PaginationInfo{NextCursor: "abc"}
		if _, err := nextPage(a, PaginateInput{CursorParam: "cursor", PageParam: "page", PageStep: 1}, sig, 1); err != nil {
			t.Fatal(err)
		}
		if a.query["cursor"] != "abc" || a.query["page"] != "1" {
			t.Errorf("query = %v", a.query)
		}
	})
	t.Run("page numbering ignores a cursor it cannot send", func(t *testing.T) {
		a := newAddr()
		got, err := nextPage(a, PaginateInput{PageParam: "page", PageStep: 1}, &PaginationInfo{NextCursor: "true"}, 1)
		if err != nil || got.NextCursor != "2" || a.query["page"] != "2" {
			t.Errorf("got %+v err %v query %v", got, err, a.query)
		}
	})
	t.Run("cursor with nowhere to go", func(t *testing.T) {
		_, err := nextPage(newAddr(), PaginateInput{}, &PaginationInfo{NextCursor: "abc", Source: "body:next_cursor"}, 4)
		if err == nil || !strings.Contains(err.Error(), "page 4 carries a cursor (body:next_cursor)") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("no signal ends", func(t *testing.T) {
		got, err := nextPage(newAddr(), PaginateInput{}, nil, 1)
		if got != nil || err != nil {
			t.Errorf("got %+v err %v", got, err)
		}
	})
	t.Run("page param not an integer on the request", func(t *testing.T) {
		a, _ := newPathAddress(AddressSpec{BaseURL: "https://api.example.com", Query: map[string]any{"page": "x"}})
		if _, err := nextPage(a, PaginateInput{PageParam: "page", PageStep: 1}, nil, 1); err == nil {
			t.Error("non-integer page accepted")
		}
	})
}

func TestPaginateInput_Normalize(t *testing.T) {
	p, err := PaginateInput{Items: "data"}.normalize()
	if err != nil || p.MaxPages != defaultMaxPages || p.PageStep != 1 {
		t.Errorf("defaults = %+v err %v", p, err)
	}
	p, _ = PaginateInput{Items: "data", MaxPages: 99999}.normalize()
	if p.MaxPages != maxMaxPages {
		t.Errorf("max_pages clamp = %d", p.MaxPages)
	}
	cases := []struct {
		name  string
		in    PaginateInput
		query map[string]any
		want  string
	}{
		{"items missing", PaginateInput{}, nil, "paginate.items is required"},
		{"negative page_step", PaginateInput{Items: "data", PageStep: -1}, nil, "must be positive"},
		{"page_param without start", PaginateInput{Items: "data", PageParam: "page"}, nil, "query_params does not carry it"},
		{"page_param not integer", PaginateInput{Items: "data", PageParam: "page"}, map[string]any{"page": "x"}, "is not an integer"},
		{"a place it does not know", PaginateInput{Items: "data", In: "header"}, nil, `paginate.in is "header"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(Options{Paginate: tc.in, Address: AddressSpec{BaseURL: "https://api.example.com", Query: tc.query}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v; want %q", err, tc.want)
			}
		})
	}
	if got := (PaginateInput{Items: "a.b"}).itemsPath(); len(got) != 2 {
		t.Errorf("itemsPath = %v", got)
	}
	if got := (PaginateInput{Items: "$"}).itemsPath(); got != nil {
		t.Errorf("itemsPath($) = %v", got)
	}
	if _, err := New(Options{
		Paginate: PaginateInput{Items: "data", PageParam: "offset", PageStep: 100},
		Address:  AddressSpec{BaseURL: "https://api.example.com", Query: map[string]any{"offset": float64(0)}},
	}); err != nil {
		t.Errorf("a numeric starting value refused: %v", err)
	}
}

func TestFinalCursor(t *testing.T) {
	if got := FinalCursor(nil); got != "" {
		t.Errorf("nil = %q", got)
	}
	if got := FinalCursor(&PaginationInfo{NextURL: "https://h/p", NextCursor: "c"}); got != "https://h/p" {
		t.Errorf("url = %q", got)
	}
	if got := FinalCursor(&PaginationInfo{NextCursor: "c"}); got != "c" {
		t.Errorf("cursor = %q", got)
	}
}

func setParam(t *testing.T, a Address, name string, value any) {
	t.Helper()
	if err := a.SetParam(name, value); err != nil {
		t.Fatal(err)
	}
}
