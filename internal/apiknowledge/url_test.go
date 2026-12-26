package apiknowledge

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateURL(t *testing.T) {
	require.NoError(t, ValidateURL("https://kb.example/vl.zip?key=abc"))
	require.NoError(t, ValidateURL("http://kb.internal/vl.zip"), "the fetch's guard decides http")
	for _, bad := range []string{"", "ftp://kb.example/x", "kb.example/x", "https://", "::"} {
		require.Error(t, ValidateURL(bad), bad)
	}
	err := ValidateURL("https://user:pw@kb.example/x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "without a username and password")
}

func TestDisplayAndMaskedURL(t *testing.T) {
	raw := "https://kb.example/a%20b/vl.zip?key=sekret-123&v=2#frag"
	assert.Equal(t, "https://kb.example/a%20b/vl.zip", DisplayURL(raw))
	assert.Equal(t, "https://kb.example/a%20b/vl.zip?key=••••••&v=••••••", MaskedURL(raw))
	assert.Equal(t, "https://kb.example/vl.zip?••••••", MaskedURL("https://kb.example/vl.zip?sekret-123"),
		"a bare name may be the key")
	assert.Equal(t, "https://kb.example/vl.zip", MaskedURL("https://kb.example/vl.zip"))
	assert.Equal(t, "https://erp.example/Orders.svc?WSDL", MaskedURL("https://erp.example/Orders.svc?WSDL"))
	assert.Empty(t, DisplayURL("not a url"))
	assert.Empty(t, MaskedURL(""))
}

func TestAShownAddressStandsForTheStoredOne(t *testing.T) {
	const stored = "https://kb.example/vl.zip?key=sekret-123"
	shown := MaskedURL(stored)
	assert.Equal(t, stored, Unmasked(" "+shown+" ", stored))
	assert.Equal(t, "https://kb.example/new.zip?key=x", Unmasked("https://kb.example/new.zip?key=x", stored))
	assert.Equal(t, shown, Unmasked(shown, "https://other.example/vl.zip?key=sekret-123"), "not that of another address")
	assert.Empty(t, Unmasked("", "not an address"), "none is none")
	assert.True(t, IsMasked(shown))
	assert.True(t, IsMasked("https://kb.example/vl.zip?key="+url.QueryEscape(mask)))
	assert.False(t, IsMasked(stored))
}

func TestScrubEveryForm(t *testing.T) {
	const key = "sek ret/123+="
	raw := "https://kb.example/vl.zip?key=" + url.QueryEscape(key)
	quoted, err := json.Marshal(raw)
	require.NoError(t, err)
	forms := []string{key, url.QueryEscape(key), url.PathEscape(key), raw, string(quoted)}
	for _, f := range forms {
		got := Scrub("fetching "+f+" failed", raw)
		assert.NotContains(t, got, key, f)
		assert.NotContains(t, got, url.QueryEscape(key), f)
	}
	assert.Contains(t, Scrub("Get "+raw+": refused", raw), "Get https://kb.example/vl.zip: refused")
	assert.Equal(t, "plain", Scrub("plain", ""))

	pw := "https://u:pa55word@kb.example/x"
	assert.NotContains(t, Scrub("dial "+pw, pw), "pa55word")

	// A value is masked as written; base64 and hex of it never appear in a
	// fetch error, which quotes the URL, so they need no form of their own.
	assert.NotContains(t, Scrub(raw, raw), base64.StdEncoding.EncodeToString([]byte(key)))
	assert.NotContains(t, Scrub(raw, raw), hex.EncodeToString([]byte(key)))
}
