package runexclusive

import (
	"encoding/json"
	"testing"
)

// TestParseExclusive reads every form the setting arrives in: the mode's
// name, and the boolean it was before it had a third value (#2209).
func TestParseExclusive(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want Mode
	}{
		{"off", Off},
		{"refuse", Refuse},
		{"queue", Queue},
		{" Queue ", Queue},
		{true, Refuse},
		{false, Off},
		{"true", Refuse},
		{"false", Off},
		{"", Off},
	} {
		got, err := Parse(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("Parse(%v) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []any{"sometimes", 1, nil} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%v) accepted", bad)
		}
	}
}

func TestExclusiveModeJSON(t *testing.T) {
	var v struct {
		E Mode `json:"e"`
	}
	for body, want := range map[string]Mode{`{"e":true}`: Refuse, `{"e":"queue"}`: Queue, `{"e":false}`: Off} {
		if err := json.Unmarshal([]byte(body), &v); err != nil || v.E != want {
			t.Errorf("%s = %q, %v", body, v.E, err)
		}
	}
	if err := json.Unmarshal([]byte(`{"e":"x"}`), &v); err == nil {
		t.Error("an unknown mode is refused")
	}
	if err := json.Unmarshal([]byte(`{"e":`), &v); err == nil {
		t.Error("malformed JSON is refused")
	}
	out, err := json.Marshal(struct {
		E Mode `json:"e"`
	}{})
	if err != nil || string(out) != `{"e":"off"}` {
		t.Errorf("the zero value marshals as off; got %s, %v", out, err)
	}
}

// TestModeOr reads the zero value as off and keeps every other mode.
func TestModeOr(t *testing.T) {
	if Mode("").Or() != Off || Queue.Or() != Queue {
		t.Fatal("the zero value is off and a set mode is kept")
	}
}
