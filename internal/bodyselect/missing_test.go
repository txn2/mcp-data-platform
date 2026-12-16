package bodyselect

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// noteFor applies expr to each body in turn and answers the note.
func noteFor(t *testing.T, expr string, bodies ...string) string {
	t.Helper()
	s := selector(t, expr)
	for _, raw := range bodies {
		body, err := Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Body(context.Background(), body, Size{Read: int64(len(raw)), Most: most}); err != nil {
			t.Fatal(err)
		}
	}
	return s.MissingNote()
}

func TestMissingNote(t *testing.T) {
	const orders = `{"items":[{"createdAt":"2026-11-02","orderTotal":41.5,"secret":"hunter2"},{"createdAt":"2026-11-03","orderTotal":12,"secret":"hunter2"}]}`
	for name, tt := range map[string]struct {
		expr   string
		bodies []string
		want   string
	}{
		"the ticket's example": {
			"items[].{created: created_at, total: orderTotal}",
			[]string{orders},
			"created_at is not in the response; did you mean createdAt?",
		},
		"another case":  {"items[].ordertotal", []string{orders}, "ordertotal is not in the response; did you mean orderTotal?"},
		"separators":    {`items[]."order-total"`, []string{orders}, "order-total is not in the response; did you mean orderTotal?"},
		"a typo":        {"items[].secrte", []string{orders}, "secrte is not in the response; did you mean secret?"},
		"nothing close": {"items[].customer", []string{orders}, "customer is not in the response."},
		"present in some items": {
			"items[].note",
			[]string{`{"items":[{"note":"a"},{"id":2}]}`},
			"",
		},
		"null everywhere":   {"items[].note", []string{`{"items":[{"note":null},{"note":null}]}`}, ""},
		"every field there": {"items[].{c: createdAt}", []string{orders}, ""},
		"no object read":    {"items[].x", []string{`{"items":[1,2]}`}, ""},
		"under a missing parent": {
			"meta.count",
			[]string{`{"Meta":{"count":1}}`},
			"meta is not in the response; did you mean Meta?",
		},
		"found on a later page": {"data[].id", []string{`{"data":[{"ID":1}]}`, `{"data":[{"id":2}]}`}, ""},
		"missing on every page": {
			"data[].Id",
			[]string{`{"data":[{"id":1}]}`, `{"data":[{"id":2}]}`},
			"Id is not in the response; did you mean id?",
		},
		"two names": {
			"items[].{a: created_at, b: total}",
			[]string{orders},
			"created_at is not in the response; did you mean createdAt? total is not in the response.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := noteFor(t, tt.expr, tt.bodies...)
			if got != tt.want {
				t.Errorf("note = %q; want %q", got, tt.want)
			}
			if strings.Contains(got, "hunter2") || strings.Contains(got, "2026-11") {
				t.Errorf("note %q repeats a value", got)
			}
		})
	}
}

func TestMissingNote_NamesAtMostTen(t *testing.T) {
	fields := make([]string, 12)
	for i := range fields {
		fields[i] = fmt.Sprintf("f%d: missing%d", i, i)
	}
	got := noteFor(t, "{"+strings.Join(fields, ", ")+"}", `{"other":1}`)
	if strings.Count(got, "is not in the response") != 10 || !strings.HasSuffix(got, "2 more names select reads are not in it either.") {
		t.Errorf("note = %q", got)
	}
	if strings.Contains(got, "missing10") || !strings.Contains(got, "missing9") {
		t.Errorf("note = %q; want the first ten named", got)
	}
}

func TestMissingNote_NoSelector(t *testing.T) {
	var s *Selector
	if got := s.MissingNote(); got != "" {
		t.Errorf("note = %q", got)
	}
	if got := selector(t, "a").MissingNote(); got != "" {
		t.Errorf("note before any body = %q", got)
	}
}

func TestClosest(t *testing.T) {
	keys := []string{"createdAt", "created", "id", "zone"}
	for name, want := range map[string]string{
		"CREATEDAT":                         "createdAt",
		"created_at":                        "createdAt",
		"crated":                            "created",
		"ix":                                "id",
		"zzzzzz":                            "",
		strings.Repeat("a", mostMeasured+1): "",
	} {
		if got := closest(name, keys); got != want {
			t.Errorf("closest(%q) = %q; want %q", name, got, want)
		}
	}
}

func TestDistance(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want int
	}{
		{"kitten", "sitten", 1},
		{"abc", "abc", 0},
		{"abc", "acb", 2},
		{"a", "abcd", 3},
		{"café", "cafe", 1},
		{"abcd", "wxyz", 3},
	} {
		if got := distance(tt.a, tt.b, 2); got != tt.want {
			t.Errorf("distance(%q, %q) = %d; want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
