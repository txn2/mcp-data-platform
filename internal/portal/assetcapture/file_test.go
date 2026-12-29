package assetcapture

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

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
	raw, _ := io.ReadAll(r)
	s.dest, s.body = dest, string(raw)
	if s.fail != nil {
		return nil, s.fail
	}
	return &toolkit.ResourceLanding{Reference: "mcp:resource:r1", Filename: dest.Filename}, nil
}

// TestFiling_Destination holds #3131: a destination defaults its filename to
// the asset's with the format's extension, keeps one given, and is refused
// with no library, for several pictures, and where the lander refuses.
func TestFiling_Destination(t *testing.T) {
	ctx := context.Background()
	l := &shelf{}
	f := Filing{Lander: l, Asset: "Launch page.html"}
	d, refusal := f.Destination(ctx, toolkit.ResourceDestination{Path: "cards"}, Request{})
	require.Empty(t, refusal)
	assert.Equal(t, "Launch page.png", d.Filename)
	assert.Equal(t, "Capture of Launch page.html", d.DisplayName)
	assert.NotEmpty(t, d.Description)
	d, _ = f.Destination(ctx, toolkit.ResourceDestination{Path: "cards"}, Request{Look: sitecapture.Look{Options: sitecapture.Options{Format: sitecapture.FormatWebP}}})
	assert.Equal(t, "Launch page.webp", d.Filename)
	d, _ = f.Destination(ctx, toolkit.ResourceDestination{Path: "cards", Filename: "weekly.png"}, Request{})
	assert.Equal(t, "weekly.png", d.Filename)
	d, _ = Filing{Lander: l, Asset: " "}.Destination(ctx, toolkit.ResourceDestination{}, Request{})
	assert.Equal(t, "asset.png", d.Filename)

	for _, c := range []struct {
		f    Filing
		req  Request
		want string
	}{
		{Filing{}, Request{}, "no managed-resource library"},
		{f, Request{All: true}, "resource files one picture"},
		{f, Request{FullPage: true}, "resource files one picture"},
		{Filing{Lander: &shelf{refuse: errors.New("you cannot write to cards")}}, Request{}, "you cannot write to cards"},
	} {
		d, refusal := c.f.Destination(ctx, toolkit.ResourceDestination{Path: "cards"}, c.req)
		assert.Nil(t, d)
		assert.Contains(t, refusal, c.want)
	}
}

// TestFiling_File: the one picture is filed under its content's extension;
// several pictures file none, and a failure to land says the picture was
// drawn and not filed.
func TestFiling_File(t *testing.T) {
	ctx := context.Background()
	l := &shelf{}
	f := Filing{Lander: l, Asset: "card"}
	got, err := f.File(ctx, toolkit.ResourceDestination{Filename: "card.png"}, &Result{Pictures: []Picture{{Image: []byte("jpg"), ContentType: "image/jpeg"}}})
	require.NoError(t, err)
	assert.Equal(t, "card.jpg", got.Filename, "a large picture is a JPEG, and is named as one")
	assert.Equal(t, "jpg", l.body)

	_, err = f.File(ctx, toolkit.ResourceDestination{Filename: "a.png"}, &Result{Pictures: []Picture{{}, {}}})
	assert.ErrorContains(t, err, "captured as 2 pictures and none was filed")

	l.fail = errors.New("disk full")
	_, err = f.File(ctx, toolkit.ResourceDestination{Filename: "a.png"}, &Result{Pictures: []Picture{{ContentType: "image/png"}}})
	assert.ErrorContains(t, err, "captured and not filed: disk full")
}

// TestFiling_Capture: with a destination the picture is drawn and filed;
// a refused destination draws nothing; without one nothing is filed; a draw
// that fails is refused.
func TestFiling_Capture(t *testing.T) {
	ctx := context.Background()
	d := &fakeDrawer{}
	l := &shelf{}
	f := Filing{Lander: l, Asset: "card"}
	req := Request{Document: []byte(page), Who: "pat"}
	got, filed, refusal := f.Capture(ctx, service(d), req, &toolkit.ResourceDestination{Path: "cards"})
	require.Empty(t, refusal)
	require.NotNil(t, got)
	assert.Equal(t, "card.png", filed.Filename)
	assert.Equal(t, "png", l.body)

	got, filed, refusal = f.Capture(ctx, service(d), req, nil)
	assert.Empty(t, refusal)
	assert.NotNil(t, got)
	assert.Nil(t, filed)

	drawn := len(d.pages)
	_, _, refusal = Filing{Lander: &shelf{refuse: errors.New("not your folder")}}.Capture(ctx, service(d), req, &toolkit.ResourceDestination{})
	assert.Equal(t, "not your folder", refusal)
	assert.Len(t, d.pages, drawn, "nothing is drawn for a destination refused")

	l.fail = errors.New("disk full")
	_, _, refusal = f.Capture(ctx, service(d), req, &toolkit.ResourceDestination{})
	assert.Contains(t, refusal, "captured and not filed")
	_, _, refusal = f.Capture(ctx, service(&fakeDrawer{err: errors.New("crashed")}), req, nil)
	assert.NotEmpty(t, refusal)
}
