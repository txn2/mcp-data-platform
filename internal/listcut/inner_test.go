package listcut

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFindInner(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body, key string
		ok              bool
	}{
		{"no list", `{"a":1}`, "", false},
		{"empty list", `[]`, "", false},
		{"scalar items", `[1,2]`, "", false},
		{"item without array", `[{"a":"x"}]`, "", false},
		{"one element", `[{"a":[1]}]`, "a", false},
		{"largest wins", `[{"a":[1,2],"b":[1,2,3]}]`, "b", true},
		{"tie goes to the first key", `[{"b":[1,2],"a":[3,4]}]`, "a", true},
		{"under an object", `{"data":[{"r":[1,2]}]}`, "r", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, ok := FindInner(decode(t, tc.body))
			if ok != tc.ok || in.Key != tc.key {
				t.Errorf("FindInner(%s) = %q, %v; want %q, %v", tc.body, in.Key, ok, tc.key, tc.ok)
			}
		})
	}
}

// Keep cuts the inner list, keeps the item's other fields and drops the
// outer list's other items, and leaves the body handed in whole.
func TestInnerKeep(t *testing.T) {
	t.Parallel()
	body := decode(t, `{"d":[{"r":[1,2,3],"f":"x"},{"r":[9]}]}`)
	in, ok := FindInner(body)
	if !ok {
		t.Fatal("no inner list")
	}
	kept, _ := json.Marshal(in.Keep(body, 1))
	if string(kept) != `{"d":[{"f":"x","r":[1]}]}` {
		t.Errorf("kept = %s", kept)
	}
	whole, _ := json.Marshal(body)
	if string(whole) != `{"d":[{"f":"x","r":[1,2,3]},{"r":[9]}]}` {
		t.Errorf("body changed: %s", whole)
	}
}

func TestInnerHint(t *testing.T) {
	t.Parallel()
	in, _ := FindInner(decode(t, `[{"r":[1,2,3,4,5]},{"r":[1]},{"r":[1]}]`))
	h := in.Hint(2, 100, "api_export")
	for _, want := range []string{`5 items in "r"`, "first 2 are shown", "(100, tools.result_budget)", "other 2 items are left out", "api_export"} {
		if !strings.Contains(h, want) {
			t.Errorf("hint %q lacks %q", h, want)
		}
	}
	one, _ := FindInner(decode(t, `[{"r":[1,2]}]`))
	if h := one.Hint(1, 100, ""); strings.Contains(h, "left out") || strings.Contains(h, "export_arguments") {
		t.Errorf("hint = %q; want no left-out or export sentence", h)
	}
}

// FitInner keeps the most elements fits accepts, and declines a body with
// no inner list or one where not even one element fits.
func TestFitInner(t *testing.T) {
	t.Parallel()
	body := decode(t, `[{"r":[1,2,3,4,5,6,7,8,9,10],"f":"x"}]`)
	c, ok := FitInner(body, func(c Cut, _ Inner) bool { return c.Shown <= 4 })
	if !ok || c.Shown != 4 || c.Total != 10 {
		t.Fatalf("cut = %+v, %v; want 4 of 10", c, ok)
	}
	if _, ok := FitInner(body, func(Cut, Inner) bool { return false }); ok {
		t.Error("a cut where nothing fits was accepted")
	}
	if _, ok := FitInner(decode(t, `{"a":1}`), func(Cut, Inner) bool { return true }); ok {
		t.Error("a body with no list was cut")
	}
}
