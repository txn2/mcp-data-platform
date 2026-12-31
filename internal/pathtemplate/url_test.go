package pathtemplate

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestAddress_On(t *testing.T) {
	cases := []struct {
		name, base, path string
		params           map[string]any
		want             string
	}{
		{"no query", "https://api.example.com", "/v1/items", nil, "https://api.example.com/v1/items"},
		{"a base with a path", "https://api.example.com/api/", "/v1/items", nil, "https://api.example.com/api/v1/items"},
		{"query_params are encoded", "https://api.example.com", "/search", map[string]any{"q": "a b&c", "limit": 10}, "https://api.example.com/search?limit=10&q=a+b%26c"},
		{"a list is one pair an item, null none", "https://api.example.com", "/x", map[string]any{"tag": []any{"a", nil, "b"}, "none": nil}, "https://api.example.com/x?tag=a&tag=b"},
		{"every kind of value", "https://api.example.com", "/x", map[string]any{"b": true, "f": 3.5, "i": 5, "l": int64(7), "o": struct{ Name string }{"y"}}, "https://api.example.com/x?b=true&f=3.5&i=5&l=7&o=%7By%7D"},
		{"a query in path as written", "https://api.example.com", "/x?fields=(id,l:(a))&r=a%2Fb", nil, "https://api.example.com/x?fields=(id,l:(a))&r=a%2Fb"},
		{"query_params after it", "https://api.example.com", "/x?b=2", map[string]any{"a": 1}, "https://api.example.com/x?b=2&a=1"},
		{"the base's own first", "https://api.example.com?v=3", "/x?b=2", map[string]any{"a": 1}, "https://api.example.com/x?v=3&b=2&a=1"},
		{"an encoded slash", "https://api.example.com", `/a%2Fb"c`, nil, "https://api.example.com/a%2Fb%22c"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadAddress(tc.path).On(tc.base, tc.params)
			if err != nil || got != tc.want {
				t.Errorf("On = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

// A path that would name another host stays on the base's, or is refused, even
// when it was not checked before.
func TestAddress_OnStaysOnTheHost(t *testing.T) {
	for _, path := range []string{
		"/https://evil.example/foo", "/http://evil.example/foo", `/foo\bar`, "//evil.example/foo", "@evil.example/foo",
		"/../../evil.example", "/x?@evil.example", "https://evil.example/foo",
	} {
		got, err := ReadAddress(path).On("https://api.example.com", nil)
		if err != nil {
			continue
		}
		u, err := url.Parse(got)
		if err != nil || u.Host != "api.example.com" || u.Scheme != "https" {
			t.Errorf("%q is sent to %q (%v)", path, got, err)
		}
	}
}

func TestAddress_OnRefuses(t *testing.T) {
	cases := []struct {
		name, base, path string
		params           map[string]any
		want             string
	}{
		{"a base with no scheme", "/no-scheme", "/x", nil, "must include scheme and host"},
		{"a base with no host", "https://", "/x", nil, "must include scheme and host"},
		{"a base that is no URL", "https://api example.com", "/x", nil, "parsing base_url"},
		{"a query with a space", "https://api.example.com", "/x?q=a b", nil, `" "`},
		{"a name given twice", "https://api.example.com", "/x?page=1", map[string]any{"page": 2}, `"page" is given both`},
		{"a name given twice, encoded", "https://api.example.com", "/x?p%61ge=1", map[string]any{"page": 2}, `"page" is given both`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadAddress(tc.path).On(tc.base, tc.params)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("On = %q, %v; want an error with %q", got, err, tc.want)
			}
		})
	}
}

func TestAllAndSplitParams(t *testing.T) {
	params := map[string]any{"limit": 5}
	if got := AllParams("", params); !reflect.DeepEqual(got, params) {
		t.Errorf("AllParams with no query = %v", got)
	}
	query := "fields=(id)&page=1&tag=a&tag=b"
	all := AllParams(query, params)
	want := map[string]any{"fields": "(id)", "page": "1", "tag": []any{"a", "b"}, "limit": 5}
	if !reflect.DeepEqual(all, want) {
		t.Fatalf("AllParams = %v; want %v", all, want)
	}
	if len(params) != 1 {
		t.Errorf("AllParams changed the call's own query_params: %v", params)
	}
	all["page"] = float64(2)
	written, rest := SplitParams(query, all)
	if written != "fields=(id)&page=2&tag=a&tag=b" || !reflect.DeepEqual(rest, params) {
		t.Errorf("SplitParams = %q, %v", written, rest)
	}
	delete(all, "page")
	if written, _ := SplitParams(query, all); written != "fields=(id)&tag=a&tag=b" {
		t.Errorf("a parameter the call no longer passes: %q", written)
	}
}

func TestDropQuery(t *testing.T) {
	for query, want := range map[string]string{
		"key=x":              "",
		"a=1&key=x&b=(c)":    "a=1&b=(c)",
		"key=x&a=1&k%65y=y":  "a=1",
		"a=1;key=x&b=2":      "a=1&b=2",
		"a=1&&monkey=2&keys": "a=1&&monkey=2&keys",
		"":                   "",
	} {
		if got := DropQuery(query, "key"); got != want {
			t.Errorf("DropQuery(%q) = %q; want %q", query, got, want)
		}
	}
}

func TestScalarString(t *testing.T) {
	cases := map[any]string{"s": "s", true: "true", 7: "7", int64(8): "8", 1e21: "1000000000000000000000", 2.5: "2.5"}
	for in, want := range cases {
		if got := ScalarString(in); got != want {
			t.Errorf("ScalarString(%v) = %q; want %q", in, got, want)
		}
	}
	if got := ScalarString([]int{1}); got != "[1]" {
		t.Errorf("default case = %q", got)
	}
}
