package scriptnotify

import (
	"reflect"
	"strings"
	"testing"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// call evaluates a script calling notify or publish and returns what the
// binding read, or its error.
func call(t *testing.T, src string) (map[string]any, error) {
	t.Helper()
	var (
		got    map[string]any
		gotErr error
	)
	record := func(read func(*starlark.Builtin, starlark.Tuple, []starlark.Tuple) (map[string]any, error)) *starlark.Builtin {
		return starlark.NewBuiltin("", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			got, gotErr = read(b, args, kwargs)
			return starlark.None, nil
		})
	}
	predeclared := starlark.StringDict{
		"notify": record(func(b *starlark.Builtin, a starlark.Tuple, k []starlark.Tuple) (map[string]any, error) {
			return Send(b, a, k, "https://portal.example.com/portal/automations/s1/runs/r1")
		}),
		"publish": record(Publish),
	}
	if _, err := starlark.ExecFileOptions(&syntax.FileOptions{}, &starlark.Thread{}, "t.star", src, predeclared); err != nil {
		t.Fatalf("exec: %v", err)
	}
	return got, gotErr
}

func TestSend_TheFullCall(t *testing.T) {
	got, err := call(t, `notify(channel="ops", title="Feed stale", body="41m", key="feed:orders", repeat_after="6h",
		attachments=["a1", {"resource_id": "r1", "name": "raw.csv"}])`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"action": "send", "channel": "ops", "title": "Feed stale", "body": "41m",
		"link": "https://portal.example.com/portal/automations/s1/runs/r1",
		"key":  "feed:orders", "repeat_after": "6h",
		"attachments": []any{"a1", map[string]any{"resource_id": "r1", "name": "raw.csv"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %#v\nwant %#v", got, want)
	}
}

func TestSend_OmitsWhatTheScriptDidNotGive(t *testing.T) {
	got, err := call(t, `notify(channel="ops", title="t", link="https://example.com/d", attachments=["a1"])`)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"key", "repeat_after", "data", "reply_to"} {
		if _, ok := got[k]; ok {
			t.Errorf("payload carries %q the script did not give", k)
		}
	}
	if got["link"] != "https://example.com/d" {
		t.Errorf("link = %v, want the script's own", got["link"])
	}
	if !reflect.DeepEqual(got["attachments"], []any{"a1"}) {
		t.Errorf("attachments read as %#v", got["attachments"])
	}
}

func TestSend_Refusals(t *testing.T) {
	cases := map[string]string{
		`notify(channel="", title="t")`:                       "channel is empty",
		`notify(channel="ops", title="")`:                     "title is empty",
		`notify(channel="ops", title="t", attachments="a1")`:  "attachments must be a list",
		`notify(channel="ops", title="t", attachments=[len])`: "attachments must be strings and dicts",
		`notify(channel="ops", title="t", data=len)`:          "data must be JSON-shaped",
		`notify(channel="ops", title="t", repeat_after=3600)`: "repeat_after",
		`notify(channel="ops")`:                               "missing argument for title",
	}
	for src, want := range cases {
		if _, err := call(t, src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to mention %q", src, err, want)
		}
	}
}

func TestPublish(t *testing.T) {
	got, err := call(t, `publish(channel="reports", name="Weekly", message="Monday", key="weekly", repeat_after="24h")`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"action": "publish", "channel": "reports", "asset": "Weekly", "message": "Monday", "key": "weekly", "repeat_after": "24h"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %#v, want %#v", got, want)
	}
	for src, msg := range map[string]string{
		`publish(channel="", name="x")`:   "channel is empty",
		`publish(channel="ops", name="")`: "name is empty",
		`publish(channel="ops")`:          "missing argument for name",
	} {
		if _, err := call(t, src); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: err = %v", src, err)
		}
	}
}

func TestPublish_AccessExpiryAndTarget(t *testing.T) {
	got, err := call(t, `publish(channel="slack", name="Weekly", access="public", expires_in="168h", target="C1")`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"action": "publish", "channel": "slack", "asset": "Weekly", "message": "",
		"access": "public", "expires_in": "168h", "target": "C1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %v, want %v", got, want)
	}
	got, err = call(t, `publish(channel="slack", name="Weekly")`)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"access", "expires_in", "target"} {
		if _, ok := got[key]; ok {
			t.Errorf("%s was sent although the script gave none, so the tool's default would not apply", key)
		}
	}
}

func TestSend_Target(t *testing.T) {
	got, err := call(t, `notify(channel="slack", title="t", target="C9")`)
	if err != nil {
		t.Fatal(err)
	}
	if got["target"] != "C9" {
		t.Errorf("target = %v", got["target"])
	}
}

// TestSend_ReplyTo (#2903): reply_to reaches the call as the script gave it,
// a line break included, so the recording a test asserts on is the value sent
// and the tool, not the binding, decides it is not one plain address.
func TestSend_ReplyTo(t *testing.T) {
	got, err := call(t, `notify(channel="forms", title="t", reply_to="dana@example.org\r\nBcc: x@example.com")`)
	if err != nil {
		t.Fatal(err)
	}
	if got["reply_to"] != "dana@example.org\r\nBcc: x@example.com" {
		t.Errorf("reply_to = %q", got["reply_to"])
	}
	if _, err := call(t, `notify(channel="forms", title="t", reply_to=["a@example.com"])`); err == nil {
		t.Error("a list as reply_to was accepted")
	}
}

// TestSend_LinkNoneOrEmptySendsNone (#2743): no link is the run's page, None
// and "" send none, and a link of another type is refused naming the forms
// it takes.
func TestSend_LinkNoneOrEmptySendsNone(t *testing.T) {
	for src, want := range map[string]string{
		`notify(channel="ops", title="t")`:            "https://portal.example.com/portal/automations/s1/runs/r1",
		`notify(channel="ops", title="t", link=None)`: "",
		`notify(channel="ops", title="t", link="")`:   "",
	} {
		got, err := call(t, src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got["link"] != want {
			t.Errorf("%s: link = %q, want %q", src, got["link"], want)
		}
	}
	if _, err := call(t, `notify(channel="ops", title="t", link=3)`); err == nil || !strings.Contains(err.Error(), "link must be a string, or None to send no link") {
		t.Errorf("link=3: err = %v", err)
	}
}
