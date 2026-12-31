package callsent

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWhatACallSentIsWithoutItsCredentials(t *testing.T) {
	const template = "/orders/{order_id}"
	assert.Nil(t, of(nil, template))
	assert.Nil(t, of(map[string]any{"connection": "shop"}, template))
	got := of(map[string]any{
		"path": "/orders/10482?api_key=abc", "query_params": map[string]any{"api_key": "abc", "since": "2026-12-14"},
		"headers": map[string]any{"Authorization": "Bearer abc", "X-Note": "hi", "Cookie": "a=b"},
		"body":    map[string]any{"password": "abc", "lines": []any{map[string]any{"token": "abc", "amount": 1}}},
	}, template)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"path_params":{"order_id":"10482"},"query_params":{"since":"2026-12-14"},"headers":{"X-Note":"hi"},"body":{"lines":[{"amount":1}]}}`, string(raw))
	got = of(map[string]any{"path": "/orders/10482?api_key=abc&since=2026-12-14&f=(id)&tag=a&tag=b", "query_params": map[string]any{"page": 2}}, template)
	raw, err = json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"path_params":{"order_id":"10482"},"query_params":{"since":"2026-12-14","f":"(id)","tag":["a","b"],"page":2}}`, string(raw),
		"a query written in the path is what the call sent too")
	assert.Empty(t, shownInPath("/orders/{id}", "/returns/1"))
	assert.Empty(t, shownInPath("/orders/{id}", "/orders/1/lines"))
	assert.Equal(t, map[string]string{"id": "1"}, shownInPath("/reset/{api_key}/{id}", "/reset/abc/1"), "a credential in the path is one too")
}

func TestAnExampleShowsOnlyWhatWasKeptOfItsOwnCall(t *testing.T) {
	const template = "/orders/{order_id}"
	keep := func(s string) json.RawMessage { return json.RawMessage(s) }
	whole := keep(`{"call":"one","template":"/orders/{order_id}","values":{"path_params":{"order_id":"10482"},"query_params":{"since":"2026-12-14"}}}`)
	got := Kept(whole, "one", template)
	require.NotNil(t, got)
	assert.Equal(t, map[string]string{"order_id": "10482"}, got.Path)
	assert.Equal(t, map[string]any{"since": "2026-12-14"}, got.Query)
	byName := keep(`{"call":"one","values":{"path_params":{"order_id":"10482"}}}`)
	assert.Equal(t, "10482", Kept(byName, "one", template).Path["order_id"], "a call by the name of its operation has no path")
	for name, v := range map[string]*Values{
		"one published without its values":    Kept(nil, "one", template),
		"another call took its place":         Kept(whole, "two", template),
		"a call that sent nothing":            Kept(keep(`{"call":"one","values":{}}`), "one", "/orders"),
		"something else":                      Kept(keep(`[]`), "one", template),
		"the operation has another path":      Kept(whole, "one", "/customers/{order_id}"),
		"the operation has not a value of it": Kept(byName, "one", "/orders/{id}"),
	} {
		assert.Nil(t, v, name)
	}
}

func TestAPathIsPublishedOnlyWithTheValuesThatAreShown(t *testing.T) {
	const template = "/orders/{order_id}/{token}"
	shown := &Values{Path: map[string]string{"order_id": "10482"}}
	assert.Equal(t, "/orders/10482", shown.published("/orders/10482?since=2026-12-14", "/orders/{order_id}"))
	assert.Equal(t, "/orders", (&Values{}).published("/orders", "/orders"))
	assert.Equal(t, "/orders/a%20b", (&Values{Path: map[string]string{"order_id": "a b"}}).published("/orders/a%20b", "/orders/{order_id}"))
	assert.Equal(t, "/orders/ana%40example.com", (&Values{Path: map[string]string{"order_id": "ana@example.com"}}).published("/orders/ana%40example.com", "/orders/{order_id}"))
	assert.Equal(t, "/orders/wh%3A7", (&Values{Path: map[string]string{"order_id": "wh:7"}}).published("/orders/wh%3A7", "/orders/{order_id}"))
	assert.Equal(t, "/orders/wh%3A7", (&Values{Path: map[string]string{"order_id": "wh%3A7"}}).published("/orders/wh%3A7", "/orders/{order_id}"), "a value written in the path")
	assert.Empty(t, shown.published("/orders/10482/abc", template), "one value is left out")
	assert.Empty(t, shown.published("/orders/{x}", "/orders/{order_id}"), "a value with a brace is one too")
	assert.Empty(t, shown.published("/orders/10482", ""), "nothing says which part is a value")
}
