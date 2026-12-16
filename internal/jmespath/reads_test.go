package jmespath

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func readsOf(t *testing.T, expr string, bodies ...string) []Missing {
	t.Helper()
	e, err := Compile(expr)
	if err != nil {
		t.Fatal(err)
	}
	reads := &Reads{}
	for _, raw := range bodies {
		v, err := Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.SearchReads(context.Background(), v, Limits{}, reads); err != nil {
			t.Fatal(err)
		}
	}
	return reads.Missing()
}

func TestReads_Missing(t *testing.T) {
	for _, tt := range []struct {
		expr string
		data []string
		want []Missing
	}{
		{"orders[].{i: id, s: State}", []string{shop}, []Missing{{Name: "State", Keys: []string{"id", "price", "state", "tags", "to"}}}},
		{"orders[].to.city", []string{shop}, []Missing{}}, // null on one, an object on two
		{"none", []string{shop}, []Missing{}},             // a key whose value is null
		{"orders[?State == 'open'].id", []string{shop}, []Missing{{Name: "State", Keys: []string{"id", "price", "state", "tags", "to"}}}},
		{"grid[].x", []string{shop}, []Missing{}}, // read from no object
		{"a.b", []string{`{"a":{"c":1}}`, `{"a":{"b":2}}`}, []Missing{}},
		{"z", []string{`{"a":1}`, `{"b":2}`}, []Missing{{Name: "z", Keys: []string{"a", "b"}}}},
	} {
		if got := readsOf(t, tt.expr, tt.data...); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: missing = %+v; want %+v", tt.expr, got, tt.want)
		}
	}
}

// The keys of at most sampledObjects objects are kept for a missing name.
func TestReads_SamplesBounded(t *testing.T) {
	items := make([]string, sampledObjects+4)
	for i := range items {
		items[i] = fmt.Sprintf(`{"k%02d": 1}`, i)
	}
	got := readsOf(t, "[].x", "["+strings.Join(items, ",")+"]")
	if len(got) != 1 || len(got[0].Keys) != sampledObjects {
		t.Errorf("missing = %+v; want %d keys", got, sampledObjects)
	}
}

func TestReads_Nil(t *testing.T) {
	var reads *Reads
	if got := reads.Missing(); got == nil || len(got) != 0 {
		t.Errorf("missing = %#v; want []", got)
	}
}
