package headless

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pausedIn is a request of resource type kind that frame makes.
func pausedIn(id, frame, kind, address string) message {
	return event("page1", "Fetch.requestPaused", map[string]any{
		"requestId": id, "frameId": frame, "resourceType": kind,
		"request": map[string]any{"url": address, "method": http.MethodGet},
	})
}

// The page itself never goes to an address Stays does not accept (#3706): the
// request is refused before anything fetches it. One Stays accepts, a frame
// inside the page and a file of the page are answered as before.
func TestAnswer_ThePageStaysWhereItIsAllowed(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	rs.page.Stays = func(u *url.URL) bool { return u.Hostname() == "shop.example.com" }
	rs.page.Substitute = func(_ *url.URL, own bool, _ http.Header) (File, bool) {
		return File{Body: []byte("ours"), ContentType: "text/html"}, !own
	}
	rs.answer(pausedIn("doc", "main", "Document", "http://t-0.render.invalid/"))
	rs.answer(pausedIn("same", "main", "Document", "https://shop.example.com/news/"))
	rs.answer(pausedIn("frame", "child", "Document", "https://video.example.net/embed"))
	rs.answer(pausedIn("script", "main", "Script", "https://cdn.example.net/x.js"))
	assert.False(t, rs.gone)
	rs.answer(pausedIn("away", "main", "Document", "https://elsewhere.example.net/"))
	assert.True(t, rs.gone)

	did := map[string]string{}
	for _, c := range fb.recorded() {
		if id, _ := c.Params["requestId"].(string); id != "" {
			did[id] = c.Method
		}
	}
	for _, id := range []string{"doc", "same", "frame", "script"} {
		assert.Equal(t, "Fetch.fulfillRequest", did[id], id)
	}
	assert.Equal(t, "Fetch.failRequest", did["away"])
}

// Without Stays a page goes where it goes, as every other page drawn does.
func TestAnswer_APageThatDoesNotSayStaysNowhere(t *testing.T) {
	rs, _ := harness(t, nil, nil)
	rs.answer(pausedIn("doc", "main", "Document", "http://t-0.render.invalid/"))
	rs.answer(pausedIn("away", "main", "Document", "https://elsewhere.example.net/"))
	assert.False(t, rs.gone)
}

// A Shot of a page with a Scale below 1 is one screen, reduced as Render
// reduces it.
func TestShot_AReducedPage(t *testing.T) {
	painted := base64.StdEncoding.EncodeToString(pngOf(t, 1280, 960))
	got, _, err := shotOf(t, sized(1280, 960, func(call) answer { return ok(map[string]any{"data": painted}) }),
		Page{Address: "/", Ready: "x", Width: 1280, Height: 960, Scale: 0.625})
	require.NoError(t, err)
	assert.Equal(t, "image/png", got.ContentType)
	img, err := png.Decode(bytes.NewReader(got.Image))
	require.NoError(t, err)
	assert.Equal(t, 800, img.Bounds().Dx())
	assert.Equal(t, 600, img.Bounds().Dy())
}
