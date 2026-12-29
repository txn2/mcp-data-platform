package sitetool

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// camera draws every page as one picture.
type camera struct {
	contentType string
	drawn       int
	last        headless.Page
}

func (c *camera) Shot(_ context.Context, p headless.Page) (*headless.Shot, error) {
	c.drawn++
	c.last = p
	return &headless.Shot{Image: []byte("picture"), ContentType: c.contentType, Width: 390, Height: 844, PageWidth: 612, Status: http.StatusOK}, nil
}

func (*camera) RouteEnv(context.Context, string, string) (*site.Route, error) {
	return &site.Route{Release: &site.Release{Number: 1}}, nil
}

// shelf files what it is given.
type shelf struct {
	refuse, fail error
	dest         toolkit.ResourceDestination
	body         string
	// names is each file's name; failAt refuses the one at that place,
	// counted from 1.
	names  []string
	failAt int
}

func (s *shelf) CheckResourceDestination(context.Context, toolkit.ResourceDestination) error {
	return s.refuse
}

func (s *shelf) LandResource(_ context.Context, dest toolkit.ResourceDestination, r io.Reader, _ string) (*toolkit.ResourceLanding, error) {
	raw, err := io.ReadAll(r)
	s.dest, s.body = dest, string(raw)
	s.names = append(s.names, dest.Filename)
	if s.failAt == len(s.names) {
		return nil, errors.New("disk full")
	}
	return &toolkit.ResourceLanding{Reference: "mcp:resource:r1"}, errors.Join(err, s.fail) //nolint:wrapcheck // a fake
}

func TestCapture(t *testing.T) {
	// Every capture surface waits on the replica's gate, and this test draws
	// more pages than one person's minute allows when it runs repeatedly in
	// one process (go test -count). The limit is the gate's own test, not this.
	capturegate.Shared().SetPerMinute(math.MaxInt)
	t.Cleanup(func() { capturegate.Shared().SetPerMinute(0) })
	f := newFixture()
	createSite(t, f)
	in := Input{Command: CmdCapture, Site: siteName, Path: "/about/", Size: sitecapture.SizePhone}
	assert.Contains(t, refusal(t, f, admin(), in), "captures no pages")

	cam := &camera{contentType: "image/png"}
	f.tool.Captures = sitecapture.New(f.tool.Service, cam)
	f.tool.Captures.Bind(cam, func(context.Context, *site.Route, *epform.Viewer, tilepage.View) headless.Page {
		return headless.Page{}
	})

	res, _, err := f.tool.Handle(admin(), in)
	require.NoError(t, err)
	require.Len(t, res.Content, 2)
	said, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, said.Text, `"wider_than_screen"`)
	assert.NotContains(t, said.Text, "cGljdHVyZQ", "the picture is not in the text too")
	pic, ok := res.Content[1].(*mcp.ImageContent)
	require.True(t, ok)
	assert.Equal(t, "picture", string(pic.Data))
	assert.Equal(t, "image/png", pic.MIMEType)

	in.Resource = &toolkit.ResourceDestination{Path: "pictures", Filename: "about.png"}
	assert.Contains(t, refusal(t, f, admin(), in), "no resource library")

	file := &shelf{}
	f.tool.Lander = file
	res, _, err = f.tool.Handle(admin(), in)
	require.NoError(t, err)
	said, ok = res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, said.Text, "mcp:resource:r1")
	assert.Equal(t, "picture", file.body)
	assert.Equal(t, "about.png", file.dest.Filename)
	assert.Equal(t, "Capture of "+siteName+"/about/", file.dest.DisplayName)
	assert.NotEmpty(t, file.dest.Description)

	cam.contentType = "image/jpeg"
	_, _, err = f.tool.Handle(admin(), in)
	require.NoError(t, err)
	assert.Equal(t, "about.jpg", file.dest.Filename, "a large picture is a JPEG, and is named as one")

	cam.contentType = "image/webp"
	in.Options = sitecapture.Options{Format: sitecapture.FormatWebP, OutputWidth: 400}
	_, _, err = f.tool.Handle(admin(), in)
	require.NoError(t, err)
	assert.Equal(t, "about.webp", file.dest.Filename, "a picture is filed under its format's extension")
	assert.Equal(t, []any{sitecapture.FormatWebP, 400}, []any{cam.last.Format, cam.last.OutputWidth})
	in.Options = sitecapture.Options{}

	file.fail = errors.New("disk full")
	assert.Contains(t, refusal(t, f, admin(), in), "captured and not filed")

	drawn := cam.drawn
	file.refuse = errors.New("not your folder")
	assert.Contains(t, refusal(t, f, admin(), in), "not your folder")
	assert.Equal(t, drawn, cam.drawn, "a picture that cannot be filed is never drawn")
	file.refuse, in.Resource = nil, nil

	res, _, err = f.tool.Handle(admin(), in)
	require.NoError(t, err)
	said, ok = res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.NotContains(t, said.Text, `"writes"`, "a capture never lets a page write (#3693)")
	assert.Contains(t, said.Text, `"settled":true`)
	assert.Contains(t, said.Text, `"drawn_at"`)

	in.Paths = PathList{"/", "/guides/"}
	assert.Contains(t, refusal(t, f, admin(), in), `capture no longer takes "paths"`)
	in.Paths = nil

	in.Site = "nosuch"
	assert.Contains(t, refusal(t, f, admin(), in), "no such site")
}

// TestCapture_SeveralPictures holds #3006's sizes through the tool: each
// picture is answered in order, and each is filed under a name of its own.
func TestCapture_SeveralPictures(t *testing.T) {
	capturegate.Shared().SetPerMinute(math.MaxInt)
	t.Cleanup(func() { capturegate.Shared().SetPerMinute(0) })
	f := newFixture()
	createSite(t, f)
	cam := &camera{contentType: "image/png"}
	f.tool.Captures = sitecapture.New(f.tool.Service, cam)
	f.tool.Captures.Bind(cam, func(context.Context, *site.Route, *epform.Viewer, tilepage.View) headless.Page {
		return headless.Page{}
	})
	file := &shelf{}
	f.tool.Lander = file
	in := Input{Command: CmdCapture, Site: siteName, Path: "/", Sizes: []string{sitecapture.SizePhone, sitecapture.SizeDesktop}, Resource: &toolkit.ResourceDestination{Path: "pictures", Filename: "home.png"}}
	res, _, err := f.tool.Handle(admin(), in)
	require.NoError(t, err)
	require.Len(t, res.Content, 3, "what was found, then a picture of each size")
	assert.Equal(t, []string{"home.png", "home-2.png"}, file.names)
	assert.Equal(t, "Capture of "+siteName+"/ (2)", file.dest.DisplayName)
	said, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, said.Text, `"resources"`)

	file.names, file.failAt = nil, 2
	assert.Contains(t, refusal(t, f, admin(), in), "1 of its 2 pictures were filed: disk full")
}

func TestPictureName_TakesTheFormatsExtension(t *testing.T) {
	for _, c := range []struct{ name, contentType, want string }{
		{"a.png", "image/png", "a.png"},
		{"a.png", "image/jpeg", "a.jpg"},
		{"a.PNG", "image/webp", "a.webp"},
		{"a.jpeg", "image/png", "a.png"},
		{"a.webp", "image/webp", "a.webp"},
		{"a", "image/webp", "a"},
		{"a.txt", "image/webp", "a.txt"},
		{"a.png", "text/html", "a.png"},
	} {
		assert.Equal(t, c.want, pictureName(c.name, c.contentType), c.name+" as "+c.contentType)
	}
}

// TestPathList_ReadsAListOrAStringHoldingOne: paths sent as a JSON array and
// as a string of JSON are one list; anything else says to send a list.
func TestPathList_ReadsAListOrAStringHoldingOne(t *testing.T) {
	for _, raw := range []string{`["/","/guides/"]`, `"[\"/\",\"/guides/\"]"`} {
		var p PathList
		require.NoError(t, json.Unmarshal([]byte(raw), &p), raw)
		assert.Equal(t, PathList{"/", "/guides/"}, p, raw)
	}
	for _, raw := range []string{`"/guides/"`, `42`, `{"a":1}`} {
		var p PathList
		err := json.Unmarshal([]byte(raw), &p)
		require.Error(t, err, raw)
		assert.Contains(t, err.Error(), "send it as a list", raw)
	}
}
