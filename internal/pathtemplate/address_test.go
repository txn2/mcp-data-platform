package pathtemplate

import (
	"maps"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestReadAddress(t *testing.T) {
	for written, want := range map[string]Address{
		"/v1/orders":                              {Path: "/v1/orders"},
		"/v1/orders?":                             {Path: "/v1/orders"},
		"/v1/orders?limit=5":                      {Path: "/v1/orders", Query: "limit=5"},
		"/v1/orders?next=/a?b=1":                  {Path: "/v1/orders", Query: "next=/a?b=1"},
		"/v1/orders%3Flimit=5":                    {Path: "/v1/orders%3Flimit=5"},
		"/v1/orders#top?x=1":                      {Path: "/v1/orders#top", Query: "x=1"},
		"https://api.example.com/v1/orders?to=//": {Path: "https://api.example.com/v1/orders", Query: "to=//"},
		"?limit=5":                                {Query: "limit=5"},
		"":                                        {},
	} {
		if got := ReadAddress(written); got != want {
			t.Errorf("ReadAddress(%q) = %+v; want %+v", written, got, want)
		}
		if got := want.String(); got != strings.TrimSuffix(written, "?") {
			t.Errorf("%+v is written %q; want %q", want, got, written)
		}
	}
}

// What a path or a query can hold is sent as it was written, and the path is
// the one its reader wrote: an escape is never decoded, whatever stands beside
// it.
func TestAddress_Encoded(t *testing.T) {
	for _, c := range []struct{ name, written, want string }{
		{"a structured value", "/v1/orders?fields=(id,lines:(sku,qty))", "/v1/orders?fields=(id,lines:(sku,qty))"},
		{"a second question mark, a slash and an @", "/v1/orders?to=/a?b@c", "/v1/orders?to=/a?b@c"},
		{"brackets", "/v1/orders?filter[state]=open", "/v1/orders?filter[state]=open"},
		{"values already encoded", "/v1/wh%3A7?q=a%20b%26c", "/v1/wh%3A7?q=a%20b%26c"},
		{"the reserved characters of a path", "/v1/a:b;c=d,e(f)!*'$&+", "/v1/a:b;c=d,e(f)!*'$&+"},
		{"an encoded slash beside a space", "/files/a%2Fb c", "/files/a%2Fb%20c"},
		{"an encoded slash beside a #", "/files/a%2Fb#c", "/files/a%2Fb%23c"},
		{"letters outside ASCII", "/v1/caf\u00e9/a%2fb", "/v1/caf%C3%A9/a%2fb"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ReadAddress(c.written).Encoded()
			if err != nil || got.String() != c.want {
				t.Fatalf("sent %q, %v; want %q", got, err, c.want)
			}
			u, err := url.Parse("https://api.example.com" + got.String())
			if err != nil {
				t.Fatal(err)
			}
			if u.RequestURI() != c.want {
				t.Errorf("a request asks for %q; want %q", u.RequestURI(), c.want)
			}
		})
	}
}

func TestCheckQuery(t *testing.T) {
	for _, ok := range []string{"", "a=1&b=2", "a", "q=%7B%22x%22%3A1%7D", "f=(a,b:(c))&x=-._~!$'*+;:@/?[]"} {
		if err := CheckQuery(ok); err != nil {
			t.Errorf("CheckQuery(%q) = %v; want accepted", ok, err)
		}
	}
	for query, named := range map[string][]string{
		"q=two words":            {`" "`},
		"q=<a>|b":                {`"<"`, `">"`, `"|"`},
		"a=1#top":                {`"#"`},
		"q=100%":                 {`"%"`},
		"q=%zz":                  {`"%"`},
		"token={{secret:key}}":   {`"{"`, `"}"`},
		"q=caf\u00e9":            {`"\u00e9"`},
		"q=\xff":                 {`"\xff"`},
		"q=a\r\nX-Injected: yes": {`"\r"`, `"\n"`, `" "`},
		`q="\^` + "`":            {`"\""`, `"\\"`, `"^"`, "\"`\""},
	} {
		err := CheckQuery(query)
		if err == nil {
			t.Errorf("CheckQuery(%q) accepted; want it refused", query)
			continue
		}
		if want := "cannot hold: " + strings.Join(named, ", ") + "."; !strings.Contains(err.Error(), want) {
			t.Errorf("CheckQuery(%q) = %v; want it to name %s", query, err, want)
		}
	}
	if err := CheckQuery("api_key=hunter2hunter2 "); strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the refusal quotes the query: %v", err)
	}
}

func TestAddressOf(t *testing.T) {
	for link, want := range map[string]Address{
		"https://h.example/v1/items/a%3Ab?page=2":             {Path: "/v1/items/a%3Ab", Query: "page=2"},
		"https://h.example/v1/items/a%2Fb?f=(id,l:(sku))":     {Path: "/v1/items/a%2Fb", Query: "f=(id,l:(sku))"},
		"https://h.example/v1/items/a%2Fb c?q=two words|3":    {Path: "/v1/items/a%2Fb%20c", Query: "q=two%20words%7C3"},
		"https://h.example/v1/items#part":                     {Path: "/v1/items"},
		"https://h.example":                                   {},
		"https://h.example/v1/members/ana%40example.com?a=b=": {Path: "/v1/members/ana%40example.com", Query: "a=b="},
	} {
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		if got := AddressOf(u); got != want {
			t.Errorf("AddressOf(%q) = %+v; want %+v", link, got, want)
		}
	}
}

func TestRuleForm(t *testing.T) {
	for path, want := range map[string]string{
		"/v1/items/a%3Ab":               "/v1/items/a:b",
		"/v1/items/a%20b":               "/v1/items/a b",
		"/v1/items/a%2Fb":               "/v1/items/a%2Fb",
		"/v1/items/a%3fb%23c":           "/v1/items/a%3fb%23c",
		"/v1/items/100%25":              "/v1/items/100%25",
		"/v1/items/a%2541":              "/v1/items/a%2541",
		"/v1/members/ana%40example.com": "/v1/members/ana%40example.com",
		"/v1/items/a%0D%0Ab":            "/v1/items/a%0D%0Ab",
		"/v1/items/plain":               "/v1/items/plain",
	} {
		if got := RuleForm(path); got != want {
			t.Errorf("RuleForm(%q) = %q; want %q", path, got, want)
		}
	}
}

func TestQueryValues(t *testing.T) {
	for query, want := range map[string]map[string]any{
		"":                               {},
		"limit=5&page=2":                 {"limit": "5", "page": "2"},
		"id=1&id=2&id=3":                 {"id": []any{"1", "2", "3"}},
		"q=a%20b+c&flag&eq=a=b":          {"q": "a b c", "flag": "", "eq": "a=b"},
		"a=1;token=x&&b=2;":              {"a": "1", "token": "x", "b": "2"},
		"_%6Dethod=DELETE":               {"_method": "DELETE"},
		"api%5Fkey%=x&bad%zz=100%&b=%7B": {"api_key%": "x", "bad%zz": "100%", "b": "{"},
	} {
		if got := QueryValues(query); !maps.EqualFunc(got, want, reflect.DeepEqual) {
			t.Errorf("QueryValues(%q) = %v; want %v", query, got, want)
		}
	}
}

func TestSetQuery(t *testing.T) {
	for _, c := range []struct{ name, query, set, value, want string }{
		{"where it stands", "fields=(id,l:(sku))&page=1&limit=5", "page", "2", "fields=(id,l:(sku))&page=2&limit=5"},
		{"every repeat", "page=1&a=b&page=9;page=8", "page", "2", "page=2&a=b"},
		{"a name written encoded", "pa%67e=1&a=b", "page", "2", "page=2&a=b"},
		{"a name after a semicolon", "a=b;page=1", "page", "2", "a=b;page=2"},
		{"one with no value", "page&a=b", "page", "2", "page=2&a=b"},
		{"the first of two dropped with its separator", "x=1&page=1&y=2&page=3&z=4", "page", "2", "x=1&page=2&y=2&z=4"},
		{"one that is not there", "a=(b)", "next token", "a b/c==", "a=(b)&next%20token=a%20b%2Fc%3D%3D"},
		{"an empty query", "", "page", "2", "page=2"},
		{"a name that only starts the same", "pages=1", "page", "2", "pages=1&page=2"},
	} {
		if got := SetQuery(c.query, c.set, c.value); got != c.want {
			t.Errorf("%s: SetQuery(%q, %q, %q) = %q; want %q", c.name, c.query, c.set, c.value, got, c.want)
		}
	}
}

func TestEditQuery(t *testing.T) {
	hide := func(name, _ string) (string, bool) { return "HIDDEN", name == "api_key" }
	for query, want := range map[string]string{
		"a=1&api_key=x&b=(c,d)":  "a=1&api_key=HIDDEN&b=(c,d)",
		"api%5Fkey=x;a=1":        "api%5Fkey=HIDDEN;a=1",
		"&a=1&&api_key":          "&a=1&&api_key",
		"a=1&api_key=x=y&trail=": "a=1&api_key=HIDDEN&trail=",
		"":                       "",
	} {
		if got := EditQuery(query, hide); got != want {
			t.Errorf("EditQuery(%q) = %q; want %q", query, got, want)
		}
	}
}
