package sitegw

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	lobbyStored   = "/media/team-photos/lobby-front.png"
	lobbyOriginal = "/media/Team%20Photos/Lobby%20(front).PNG"
)

// lobbyHarness mounts a file filed under a name other than its own.
func lobbyHarness(t *testing.T) (*harness, *fakeMedia) {
	t.Helper()
	h, media := mediaHarness(t)
	h.mapHost(h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML}))
	const tail = "sites/m/team-photos/lobby-front.png"
	media.files[tail] = "image/png"
	media.original = map[string]string{tail: "Lobby-front.PNG"}
	h.objects.bodies[objectName(mediaBucket, "resources/global/"+tail)] = []byte("LOBBY")
	return h, media
}

// A mounted file answers at the path it had before it was filed (#3568).
func TestMedia_AFileAnswersAtItsOriginalPath(t *testing.T) {
	h, _ := lobbyHarness(t)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, hdr := range []http.Header{nil, {"Range": {"bytes=0-2"}}} {
			stored, original := h.do(method, testSiteHost, lobbyStored, hdr), h.do(method, testSiteHost, lobbyOriginal, hdr)
			require.Less(t, stored.Code, 300)
			assert.Equal(t, stored.Code, original.Code)
			assert.Equal(t, stored.Body.String(), original.Body.String())
			assert.Equal(t, stored.Header().Get(headerETag), original.Header().Get(headerETag))
			assert.NotEmpty(t, original.Header().Get(headerETag))
		}
	}
}

func TestMedia_OnlyTheOriginalNameAnswers(t *testing.T) {
	h, media := lobbyHarness(t)
	for _, p := range []string{
		"/media/Team%20Photos/LOBBY%20(front).png", "/media/Team%20Photos%2FLobby%20(front).PNG",
		"/media/Team%20Photos/Lobby%20(front).PNG%00", "/media/Team%20Photos/Lobby%0A%20(front).PNG",
		"/media/Team%5CPhotos/Lobby%20(front).PNG", "/other/Team%20Photos/Lobby%20(front).PNG",
	} {
		assert.Equal(t, http.StatusNotFound, h.get(testSiteHost, p).Code, p)
	}
	media.from = time.Now().Add(time.Hour)
	h.gateway.Invalidate("")
	assert.Equal(t, http.StatusNotFound, h.get(testSiteHost, lobbyOriginal).Code, "hidden until its time at its second path too")
}

// A path that matches nothing costs one more lookup at most, and none again.
func TestMedia_AMissIsLookedUpTwiceAtMost(t *testing.T) {
	h, media := lobbyHarness(t)
	for _, c := range []struct {
		path  string
		finds int64
	}{{"/media/nothing.png", 1}, {"/media/No%20Such/File.PNG", 2}} {
		media.finds.Store(0)
		for range 3 {
			require.Equal(t, http.StatusNotFound, h.get(testSiteHost, c.path).Code)
		}
		assert.Equal(t, c.finds, media.finds.Load(), c.path)
	}
}

func TestMedia_AContentRecordIsNotServedAtItsOriginalPath(t *testing.T) {
	h, media := lobbyHarness(t)
	media.mounts[0].Content = true
	const tail = "sites/m/posts/launch.json"
	media.files[tail], media.original[tail] = "application/json", "Launch.JSON"
	h.objects.bodies[objectName(mediaBucket, "resources/global/"+tail)] = []byte(strings.Repeat("x", 9))
	assert.Equal(t, http.StatusNotFound, h.get(testSiteHost, "/media/Posts/Launch.JSON").Code)
	assert.Equal(t, http.StatusOK, h.get(testSiteHost, lobbyOriginal).Code)
}
