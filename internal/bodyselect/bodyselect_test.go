package bodyselect

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/calltransform"
	"github.com/txn2/mcp-data-platform/internal/jmespath"
)

const most = 1 << 20

func selector(t *testing.T, expr string) *Selector {
	t.Helper()
	s, err := New(context.Background(), expr)
	if err != nil || s == nil {
		t.Fatalf("New(%q) = %v, %v", expr, s, err)
	}
	return s
}

// mask is a transform covering a call.
type mask struct{ calltransform.Transformer }

func TestNew(t *testing.T) {
	if s, err := New(context.Background(), ""); s != nil || err != nil {
		t.Errorf("no expression = %v, %v; want nothing to apply", s, err)
	}
	_, err := New(context.Background(), "entries[")
	if err == nil || !strings.HasPrefix(err.Error(), ErrorPrefix) || !strings.Contains(err.Error(), "character 9") {
		t.Errorf("err = %v; want the parser's message", err)
	}
	covered := calltransform.With(context.Background(), mask{})
	if _, err := New(covered, "a"); err == nil || !strings.Contains(err.Error(), "a transform covers this call") {
		t.Errorf("err = %v; want it refused on a covered call", err)
	}
	if s, err := New(covered, ""); s != nil || err != nil {
		t.Errorf("a covered call with no select = %v, %v", s, err)
	}
}

func TestBody_PerItem(t *testing.T) {
	const body = `{"total": 2, "rows": [{"id": 1, "n": "a"}, {"id": 2, "n": null}]}`
	for _, tt := range []struct {
		expr, body string
		want       bool
	}{
		{"rows[].{id: id}", body, true},
		{"rows[*].id", body, true},
		{"{rows: rows[].id, total: total}", body, true},
		{"rows[?id > `0`].id", body, true},
		{"rows[].n", body, false}, // a null is left out
		{"rows[?id > `1`].id", body, false},
		{"rows[::-1].id", body, false},
		{"sort_by(rows, &id)", body, false},
		{"rows", body, false},
		{"[].id", `[{"id": 1}, {"id": 2}]`, true},
		{"[]", `[[1, 2], []]`, false}, // as many values as items, and not one for each
		{"[*]", `[[1, 2], []]`, true},
		{"rows[].id", `{"rows": [{"id": 1}], "other": [1]}`, false}, // which list pages is not known
		{"a[].id", `{"b": [{"id": 1}], "a": null}`, false},
	} {
		v, err := Parse([]byte(tt.body))
		if err != nil {
			t.Fatal(err)
		}
		got, err := selector(t, tt.expr).Body(context.Background(), v, Size{Most: most})
		if err != nil || got.PerItem != tt.want {
			t.Errorf("%s over %s: PerItem = %v, %v; want %v", tt.expr, tt.body, got.PerItem, err, tt.want)
		}
	}
}

func TestSelection_Note(t *testing.T) {
	v, _ := Parse([]byte(`{"rows": [{"id": 1}], "zero": 0}`))
	for expr, want := range map[string]string{"rows[].name": "an empty list", "row": "gives null", "rows": "", "zero": ""} {
		got, err := selector(t, expr).Body(context.Background(), v, Size{Most: most})
		if err != nil || (want == "") != (got.Note() == "") || !strings.Contains(got.Note(), want) {
			t.Errorf("%s: note = %q, %v; want %q", expr, got.Note(), err, want)
		}
	}
}

func TestPage(t *testing.T) {
	s := selector(t, "rows[].{id: id, t: t}")
	got, err := s.Page(context.Background(), []byte(`{"rows": [{"id": 12345678901234567890, "t": "<a>", "x": 1}, {"id": 2}]}`), most)
	if err != nil || len(got) != 2 || string(got[0]) != `{"id":12345678901234567890,"t":"<a>"}` || string(got[1]) != `{"id":2,"t":null}` {
		t.Errorf("= %s, %v", got, err)
	}
	for name, tt := range map[string]struct {
		expr, body string
		most       int64
		want       string
	}{
		"not JSON":         {"rows", "hunter2 not json", most, "not JSON"},
		"not a list":       {"rows | [0]", `{"rows": ["hunter2"]}`, most, "does not give a list"},
		"of another type":  {"abs(rows)", `{"rows": ["hunter2"]}`, most, "takes number"},
		"past the most":    {"rows", `{"rows": ["hunter2"]}`, 5, "more than 5 bytes"},
		"a misspelled key": {"row[].id", `{"rows": ["hunter2"]}`, most, "does not give a list"},
	} {
		_, err := selector(t, tt.expr).Page(context.Background(), []byte(tt.body), tt.most)
		if err == nil || !strings.HasPrefix(err.Error(), ErrorPrefix) || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: err = %v; want %q and no value", name, err, tt.want)
		}
	}
}

// What an evaluation builds is bounded by what was read, so the same
// expression that a large body admits is refused over a small one.
func TestBody_MemoryFollowsTheBody(t *testing.T) {
	s := selector(t, "@"+strings.Repeat("|[@,@][]", 17)+"|length(@)")
	v, _ := Parse([]byte("[1]"))
	if _, err := s.Body(context.Background(), v, Size{Read: 3, Most: most}); !errors.Is(err, jmespath.ErrLimit) {
		t.Errorf("over 3 bytes: err = %v; want it stopped", err)
	}
	if _, err := s.Body(context.Background(), v, Size{Read: 1 << 20, Most: most}); err != nil {
		t.Errorf("over a megabyte: %v", err)
	}
}

func TestDocument(t *testing.T) {
	v, _ := Parse([]byte(`{"rows": [{"id": 1, "x": "<b>"}]}`))
	got, err := selector(t, "rows[].x").Document(context.Background(), v, Size{Most: most})
	if err != nil || string(got) != `["<b>"]` {
		t.Errorf("= %s, %v", got, err)
	}
	if _, err := selector(t, "abs(rows)").Document(context.Background(), v, Size{Most: most}); err == nil {
		t.Error("an expression that fails wrote a document")
	}
}
