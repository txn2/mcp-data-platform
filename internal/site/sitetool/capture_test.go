package sitetool

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
}

func (c *camera) Shot(context.Context, headless.Page) (*headless.Shot, error) {
	c.drawn++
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
}

func (s *shelf) CheckResourceDestination(context.Context, toolkit.ResourceDestination) error {
	return s.refuse
}

func (s *shelf) LandResource(_ context.Context, dest toolkit.ResourceDestination, r io.Reader, _ string) (*toolkit.ResourceLanding, error) {
	raw, err := io.ReadAll(r)
	s.dest, s.body = dest, string(raw)
	return &toolkit.ResourceLanding{Reference: "mcp:resource:r1"}, errors.Join(err, s.fail) //nolint:wrapcheck // a fake
}

func TestCapture(t *testing.T) {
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

	file.fail = errors.New("disk full")
	assert.Contains(t, refusal(t, f, admin(), in), "captured and not filed")

	drawn := cam.drawn
	file.refuse = errors.New("not your folder")
	assert.Contains(t, refusal(t, f, admin(), in), "not your folder")
	assert.Equal(t, drawn, cam.drawn, "a picture that cannot be filed is never drawn")
	in.Site, in.Resource = "nosuch", nil
	assert.Contains(t, refusal(t, f, admin(), in), "no such site")
}
