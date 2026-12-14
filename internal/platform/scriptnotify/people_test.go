package scriptnotify

import (
	"reflect"
	"strings"
	"testing"
)

// people takes an address, a name or a list, and a message to people carries
// no link of the run's, which they could not open (#3044).
func TestPeople_InPlaceOfAChannel(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want map[string]any
	}{
		{
			`notify(people="dana@example.com", title="t")`,
			map[string]any{"action": "send", "people": "dana@example.com", "title": "t", "body": "", "link": ""},
		},
		{
			`notify(people=["dana@example.com", "Sam Lee"], title="t", body="b", link="https://example.com/d")`,
			map[string]any{
				"action": "send", "people": []any{"dana@example.com", "Sam Lee"}, "title": "t", "body": "b",
				"link": "https://example.com/d",
			},
		},
		{
			`publish(people=[], name="Weekly", access="existing", key="w", repeat_after="72h")`,
			map[string]any{
				"action": "publish", "people": []any{}, "asset": "Weekly", "message": "", "access": "existing",
				"key": "w", "repeat_after": "72h",
			},
		},
	} {
		got, err := call(t, tc.src)
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s\npayload = %#v\nwant %#v", tc.src, got, tc.want)
		}
	}
}

func TestPeople_Refusals(t *testing.T) {
	for src, want := range map[string]string{
		`notify(channel="ops", people="a@example.com", title="t")`: "a channel or people, not both",
		`publish("ops", "Weekly", people=["a@example.com"])`:       "a channel or people, not both",
		`notify(title="t")`:                     "people=[...]",
		`publish(name="Weekly")`:                "people=[...]",
		`notify(people=7, title="t")`:           "not int",
		`notify(people={"a": 1}, title="t")`:    "not dict",
		`notify(people="a@example.com")`:        "title is empty",
		`publish(people="a@example.com")`:       "name is empty",
		`notify(people=[lambda: 1], title="t")`: "people must be strings",
	} {
		if _, err := call(t, src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v, want it to say %q", src, err, want)
		}
	}
}

func TestTo_NamesWhoAPayloadIsFor(t *testing.T) {
	for want, payload := range map[string]map[string]any{
		"ops":                     {"channel": "ops"},
		"dana@example.com":        {"people": "dana@example.com"},
		"dana@example.com, Sam L": {"people": []any{"dana@example.com", "Sam L"}},
		"":                        {"people": 3},
	} {
		if got := To(payload); got != want {
			t.Errorf("To(%v) = %q, want %q", payload, got, want)
		}
	}
}
