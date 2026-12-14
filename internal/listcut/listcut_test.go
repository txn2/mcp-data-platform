package listcut

import (
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/pagenext"
)

// A cut names the parameters that read on from it, from the query or from the
// body, and none for a value that cannot be advanced.
func TestFit(t *testing.T) {
	t.Parallel()
	body := decode(t, `{"rows":[1,2,3,4,5,6,7,8,9,10]}`)
	four := func(c Cut) bool { return c.Shown <= 4 }
	query, ok := pagenext.Detect([]pagenext.Param{{Name: "offset"}, {Name: "limit"}})
	if !ok {
		t.Fatal("offset and limit are not read as paging")
	}
	inBody, ok := pagenext.DetectBody([]pagenext.Param{{Name: "offset"}, {Name: "limit"}})
	if !ok {
		t.Fatal("offset and limit in a body are not read as paging")
	}
	for name, tt := range map[string]struct {
		plan   *pagenext.Plan
		offset any
		next   bool
	}{
		"by the query":               {&query, 20, true},
		"by the body":                {&inBody, 20, true},
		"an offset that is no count": {&query, "first", false},
		"no paging":                  {nil, 20, false},
	} {
		c, ok := Fit(body, map[string]any{"offset": tt.offset, "limit": 10}, tt.plan, four)
		if !ok || c.Shown != 4 || c.Total != 10 || (c.Next != nil) != tt.next {
			t.Errorf("%s: cut = %+v, %v; want 4 of 10, next %v", name, c, ok, tt.next)
			continue
		}
		if tt.next && (c.Next["offset"] != 24 || c.InBody != tt.plan.InBody) {
			t.Errorf("%s: next = %v, in the body %v; want offset 24", name, c.Next, c.InBody)
		}
	}
	if _, ok := Fit(decode(t, `{"a":1}`), nil, nil, four); ok {
		t.Error("a body with no list was cut")
	}
	if _, ok := Fit(body, nil, nil, func(Cut) bool { return false }); ok {
		t.Error("a cut where nothing fits was accepted")
	}
}

func TestHint(t *testing.T) {
	t.Parallel()
	next := map[string]any{"offset": 4}
	for name, tt := range map[string]struct {
		cut        Cut
		exportTool string
		want, not  string
	}{
		"by offset":       {Cut{Shown: 4, Total: 10, Next: next}, "api_export", "Call api_call with next_arguments to read the items after these", "declares no paging"},
		"by cursor":       {Cut{Shown: 4, Total: 10, Next: next, Style: pagenext.StyleCursor}, "", "asks for this page again 4 items at a time", "api_export"},
		"no paging":       {Cut{Shown: 4, Total: 10}, "api_export", "This operation declares no paging parameters", "next_arguments"},
		"a reason of its": {Cut{Shown: 4, Total: 10, NoNext: "The items were reordered."}, "api_export", "The items were reordered.", "declares no paging"},
	} {
		h := Hint(tt.cut, 100, "api_call", tt.exportTool)
		if !strings.Contains(h, tt.want) || strings.Contains(h, tt.not) || !strings.Contains(h, "holds 10 items and the first 4 are shown") {
			t.Errorf("%s: hint = %q; want %q and not %q", name, h, tt.want, tt.not)
		}
	}
}
