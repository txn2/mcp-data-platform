package bodyfind

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/calltransform"
)

func finder(t *testing.T, find, pattern string) *Finder {
	t.Helper()
	f, err := New(context.Background(), find, pattern)
	if err != nil || f == nil {
		t.Fatalf("New(%q, %q) = %v, %v", find, pattern, f, err)
	}
	return f
}

type mask struct{ calltransform.Transformer }

func TestNew(t *testing.T) {
	if f, err := New(context.Background(), "", ""); f != nil || err != nil {
		t.Errorf("neither = %v, %v; want nothing to search", f, err)
	}
	for _, tt := range []struct {
		find, pattern, want string
	}{
		{"a", "b", "not both"},
		{"", "(", "does not compile"},
		{"", "a*", "matches empty text"},
	} {
		_, err := New(context.Background(), tt.find, tt.pattern)
		if err == nil || !strings.HasPrefix(err.Error(), ErrorPrefix) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("New(%q, %q) err = %v; want %q", tt.find, tt.pattern, err, tt.want)
		}
	}
	covered := calltransform.With(context.Background(), mask{})
	if _, err := New(covered, "a", ""); err == nil || !strings.Contains(err.Error(), "transform covers") {
		t.Errorf("covered err = %v", err)
	}
	if f, err := New(covered, "", ""); f != nil || err != nil {
		t.Errorf("covered with nothing = %v, %v", f, err)
	}
}

func TestSearch_LongField(t *testing.T) {
	long := strings.Repeat("lorem ipsum ", 7000) + "the discontinued part XK-4410 is gone. " + strings.Repeat("dolor sit ", 1000)
	body := map[string]any{"page": map[string]any{"id": json.Number("7"), "body_html": long}}
	r := finder(t, "XK-4410", "").Search(body)
	if r.Total != 1 || len(r.Matches) != 1 {
		t.Fatalf("result = %+v; want one match", r)
	}
	m := r.Matches[0]
	if m.Path != "$.page.body_html" || m.Text != "XK-4410" {
		t.Errorf("match = %+v", m)
	}
	if want := strings.Index(long, "XK-4410"); m.Offset != want {
		t.Errorf("offset = %d; want %d", m.Offset, want)
	}
	if n := utf8.RuneCountInString(m.Context); n != ContextChars || !strings.Contains(m.Context, "the discontinued part XK-4410 is gone") {
		t.Errorf("context (%d chars) = %q", n, m.Context)
	}
	if r.Note() != "" {
		t.Errorf("note = %q; want none", r.Note())
	}
}

func TestSearch_Pattern(t *testing.T) {
	body := []any{
		map[string]any{"sku": "AB-12", "note": "replaces AB-9"},
		map[string]any{"sku": "CD-345", "qty": json.Number("12"), "ok": true},
	}
	r := finder(t, "", `[A-Z]{2}-\d+`).Search(body)
	got := make([]string, 0, len(r.Matches))
	for _, m := range r.Matches {
		got = append(got, m.Path+"="+m.Text)
	}
	want := "$[0].note=AB-9 $[0].sku=AB-12 $[1].sku=CD-345"
	if strings.Join(got, " ") != want || r.Total != 3 {
		t.Errorf("matches = %v (total %d); want %s", got, r.Total, want)
	}
	if r := finder(t, "12", "").Search(body); r.Total != 2 {
		t.Errorf("numbers are searched as written: %+v", r)
	}
	if r := finder(t, "true", "").Search(body); r.Total != 1 || r.Matches[0].Path != "$[1].ok" {
		t.Errorf("booleans are searched as written: %+v", r)
	}
	if r := finder(t, "1", "").Search([]any{1.5}); r.Total != 1 {
		t.Errorf("a float is searched as written: %+v", r)
	}
}

func TestSearch_NoMatchIsEmptyList(t *testing.T) {
	r := finder(t, "zzz", "").Search(map[string]any{"a": "b"})
	if r.Matches == nil || len(r.Matches) != 0 || r.Total != 0 {
		t.Errorf("result = %#v; want an empty, non-nil list", r)
	}
	if b, _ := json.Marshal(r.Matches); string(b) != "[]" {
		t.Errorf("marshaled = %s; want []", b)
	}
}

func TestSearch_TextBody(t *testing.T) {
	r := finder(t, "needle", "").Search("hay needle hay needle")
	if r.Total != 2 || r.Matches[0].Path != "$" || r.Matches[1].Offset != 15 {
		t.Errorf("result = %+v", r)
	}
}

func TestSearch_Cap(t *testing.T) {
	r := finder(t, "x", "").Search(strings.Repeat("x.", 120))
	if len(r.Matches) != MaxMatches || r.Total != 120 {
		t.Fatalf("matches %d total %d", len(r.Matches), r.Total)
	}
	if r.Matches[49].Offset != 98 {
		t.Errorf("offset of the 50th = %d; want 98", r.Matches[49].Offset)
	}
	if !strings.Contains(r.Note(), "first 50 of 120") {
		t.Errorf("note = %q", r.Note())
	}
	// A second field past the cap is counted, not returned.
	r = finder(t, "x", "").Search(map[string]any{"a": strings.Repeat("x", 60), "b": "x"})
	if len(r.Matches) != MaxMatches || r.Total != 61 {
		t.Errorf("matches %d total %d", len(r.Matches), r.Total)
	}
}

func TestSearch_ContextEdgesAndRunes(t *testing.T) {
	r := finder(t, "é", "").Search("aé" + strings.Repeat("ü", 400))
	m := r.Matches[0]
	if m.Offset != 1 || !strings.HasPrefix(m.Context, "aé") || utf8.RuneCountInString(m.Context) != ContextChars {
		t.Errorf("match = %+v (%d chars)", m, utf8.RuneCountInString(m.Context))
	}
	long := strings.Repeat("q", 500)
	r = finder(t, "", "q+").Search(long)
	if m := r.Matches[0]; utf8.RuneCountInString(m.Text) != ContextChars || m.Context != m.Text {
		t.Errorf("a long match is cut to the window: %d %d", len(m.Text), len(m.Context))
	}
}

func TestChildPath(t *testing.T) {
	r := finder(t, "v", "").Search(map[string]any{"a b": "v", "_ok1": "v", "1x": "v"})
	got := make([]string, 0, len(r.Matches))
	for _, m := range r.Matches {
		got = append(got, m.Path)
	}
	if strings.Join(got, " ") != `$["1x"] $._ok1 $["a b"]` {
		t.Errorf("paths = %v", got)
	}
}

func TestSearch_MergedPages(t *testing.T) {
	pages := []json.RawMessage{json.RawMessage(`{"id": 21, "n": "a"}`), json.RawMessage(`not json 21`)}
	r := finder(t, "21", "").Search(pages)
	if r.Total != 2 || r.Matches[0].Path != "$[0].id" || r.Matches[1].Path != "$[1]" {
		t.Errorf("result = %+v", r)
	}
}
