//go:build integration

package headless

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless/policynotes"
)

// hashOf is the hash a policy allows inline code by.
func hashOf(code string) string {
	sum := sha256.Sum256([]byte(code))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}

// TestRendererIntegration_WhatThePagesPolicyStops_RealDB holds #3743 in a real
// browser: what a page's Content-Security-Policy stops is listed with the hash
// of each piece of inline code, each hash that of its own code, and adding a
// hash to the policy runs the script and takes it off the list. What the
// renderer refuses, its own scripts and a report the browser would send of a
// violation are not on it.
func TestRendererIntegration_WhatThePagesPolicyStops_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	const (
		menu    = `document.title="menu";fetch("/ran");`
		style   = `body{color:rgb(1,2,3)}`
		handler = `document.title="clicked"`
		framed  = `document.title="framed"`
	)
	doc := `<!DOCTYPE html><html><head><style>` + style + `</style><script>` + menu + `</script></head><body><p style="margin:3px">Menu</p>
<button id="b" onclick='` + handler + `'>Open</button><script src="/app.js"></script>
<img alt="" src="https://pics.example.com/a.png?token=secret"><img alt="" src="https://pics.example.com/a.png?token=other"><img alt="" src="data:image/png;base64,AAAA">
<iframe srcdoc="<script>` + strings.ReplaceAll(framed, `"`, "&quot;") + `</script>"></iframe></body></html>`
	shoot := func(policy, doc string) (*Shot, bool) {
		t.Helper()
		ran := make(chan struct{}, 1)
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		got, err := r.Shot(ctx, Page{
			Address: "/", Host: "shop.example.com", Width: 400, Height: 300, Scale: 1, ListBlocked: true, Accessibility: true,
			Quiet: 300 * time.Millisecond, QuietMax: 3 * time.Second, Ready: AfterLoad(`""`), Steps: []Step{{Action: StepClick, Selector: "#b"}},
			Files: func(path string, _ http.Header) (File, bool) {
				switch path {
				case "/":
					return File{Body: []byte(doc), ContentType: "text/html; charset=utf-8", Header: map[string]string{"Content-Security-Policy": policy}}, true
				case "/app.js":
					return File{Body: []byte(`fetch("https://api.example.com/v?key=1").catch(function(){});try{eval("1")}catch(e){}`), ContentType: "text/javascript"}, true
				case "/ran":
					ran <- struct{}{}
					return File{ContentType: "text/plain"}, true
				}
				return File{}, false
			},
		})
		require.NoError(t, err)
		return got, len(ran) > 0
	}

	const policy = "default-src 'self'; script-src 'self'; report-uri /csp-report; frame-ancestors 'self'"
	got, ran := shoot(policy, doc)
	assert.False(t, ran, "the policy stopped the script")
	assert.ElementsMatch(t, []policynotes.Blocked{
		{Directive: "script-src", Address: "inline", Count: 1, Hash: hashOf(menu)},
		{Directive: "default-src", Address: "inline", Count: 1, Hash: hashOf(style)},
		{Directive: "default-src", Address: "inline", Count: 1, Hash: hashOf("margin:3px"), Attribute: true},
		{Directive: "script-src", Address: "inline", Count: 1, Attribute: true},
		{Directive: "script-src", Address: "inline", Count: 1, Hash: hashOf(framed)},
		{Directive: "script-src", Address: "eval", Count: 1},
		{Directive: "default-src", Address: "https://pics.example.com/a.png", Count: 2},
		{Directive: "default-src", Address: "https://api.example.com/v", Count: 1},
		{Directive: "default-src", Address: "data:", Count: 1},
	}, got.Blocked)
	assert.Empty(t, got.Failed, "what the policy stopped was never asked for, and a report of it is not the page's file")
	require.NotNil(t, got.Accessibility)
	assert.Empty(t, got.Accessibility.Error, "the rules run whatever the page's policy is")

	got, ran = shoot(strings.Replace(policy, "script-src 'self'", "script-src 'self' '"+hashOf(menu)+"'", 1), doc)
	assert.True(t, ran, "the script runs once its hash is in the policy")
	for _, b := range got.Blocked {
		assert.NotEqual(t, hashOf(menu), b.Hash)
	}

	// Many different files, and no policy at all.
	var many strings.Builder
	for i := range 200 {
		fmt.Fprintf(&many, `<img alt="" src="https://pics.example.com/%d.png">`, i)
	}
	const start = `<!DOCTYPE html><html><body><button id="b">Open</button>`
	got, _ = shoot("img-src 'self'", start+many.String())
	assert.Len(t, got.Blocked, 200)
	got, ran = shoot("", strings.Replace(doc, `<img alt="" src="https://pics.example.com/a.png?token=secret">`, "", 1))
	assert.True(t, ran)
	assert.Nil(t, got.Blocked)
	assert.NotEmpty(t, got.Failed, "a file the renderer refuses is one that did not load")
}
