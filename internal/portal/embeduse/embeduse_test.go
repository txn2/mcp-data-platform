package embeduse

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHosts(t *testing.T) {
	for name, c := range map[string]struct {
		content string
		want    []string
	}{
		"a player":              {`<iframe width="560" src="https://WWW.youtube-nocookie.com/embed/x?rel=0" allowfullscreen></iframe>`, []string{"www.youtube-nocookie.com"}},
		"a video's sources":     {"<video controls>\n<source src='https://cdn.example.com:8443/a.mp4'><source src=//cdn.example.com:443/a.webm></video>", []string{"cdn.example.com", "cdn.example.com:8443"}},
		"a component":           {`return <iframe title="a" onLoad={() => setReady(true)} src="https://fast.wistia.net/embed/iframe/1" />`, []string{"fast.wistia.net"}},
		"each once":             {`<audio src="https://a.example.com/1"></audio><audio src="https://a.example.com/2"></audio>`, []string{"a.example.com"}},
		"own files and links":   {`<iframe src="/portal/x"></iframe><a href="https://b.example.com">b</a><img src="https://c.example.com/i.png"><script src="https://d.example.com/x.js"></script>`, []string{}},
		"http is never shown":   {`<iframe src="http://e.example.com"></iframe>`, []string{}},
		"another element's src": {`<iframe srcdoc="x"></iframe><img src="https://f.example.com/i.png">`, []string{}},
		"built by code":         {"<iframe src={`https://${host}/x`} />", []string{}},
	} {
		assert.Equal(t, c.want, Hosts([]byte(c.content)), name)
	}
}
