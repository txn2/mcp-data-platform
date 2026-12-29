package sitecapture

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type fakes struct {
	tree    string
	opens   bool
	route   site.Route
	err     map[string]error
	shot    headless.Shot
	viewers []*epform.Viewer
	routes  []*site.Route
	views   []tilepage.View
	drawn   []headless.Page
	// during is run while a page is drawn.
	during func(ctx context.Context)
}

func (f *fakes) Find(context.Context, string) (*site.Site, error) {
	return &site.Site{ID: "site_1", Name: "news", Environments: []site.Environment{{Name: site.EnvDev}, {Name: site.EnvProd}}}, f.err["find"]
}

func (f *fakes) Sees(context.Context, sitesvc.Actor, *site.Site, string) (string, error) {
	return f.tree, f.err["sees"]
}

func (f *fakes) Opens(context.Context, sitesvc.Actor, *site.Site, string) (bool, error) {
	return f.opens, f.err["opens"]
}

func (f *fakes) RouteEnv(context.Context, string, string) (*site.Route, error) {
	r := f.route
	return &r, f.err["route"]
}

func (f *fakes) Shot(ctx context.Context, p headless.Page) (*headless.Shot, error) {
	f.drawn = append(f.drawn, p)
	if f.during != nil {
		f.during(ctx)
	}
	s := f.shot
	return &s, f.err["shot"]
}

func (f *fakes) page(_ context.Context, r *site.Route, v *epform.Viewer, view tilepage.View) headless.Page {
	f.routes, f.viewers, f.views = append(f.routes, r), append(f.viewers, v), append(f.views, view)
	u, _ := url.Parse(view.Origin)
	return headless.Page{Host: u.Host}
}

func newFakes() (*fakes, *Service) {
	f := &fakes{tree: site.TreeSource, err: map[string]error{}, route: site.Route{Release: &site.Release{Number: 1}}, shot: headless.Shot{Status: http.StatusOK, PageWidth: 390}}
	s := New(f, f)
	s.gate = capturegate.New() // a gate of each test's own
	s.Bind(f, f.page)
	return f, s
}

var pat = sitesvc.Actor{Email: "pat@example.com", Persona: "analyst"}

func as(id string) context.Context {
	pc := middleware.NewPlatformContext("")
	pc.UserID, pc.Roles = id, []string{"analyst"}
	return middleware.WithPlatformContext(context.Background(), pc)
}

func refusal(t *testing.T, err error) string {
	t.Helper()
	var r *sitesvc.RefusedError
	require.ErrorAs(t, err, &r)
	return r.Msg
}

func TestCapture_IsDrawnAsThePersonAskingWithWritesRefused(t *testing.T) {
	f, s := newFakes()
	f.route.Status.Status = site.StatusOffline
	f.during = func(ctx context.Context) {
		assert.True(t, scriptsession.NoWrites(ctx))
		_, bounded := ctx.Deadline()
		assert.True(t, bounded)
	}
	got, err := s.Capture(as("sub-pat"), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.Equal(t, []string{"news", "dev", "/", "desktop"}, []string{got.Site, got.Environment, got.Path, got.Size})
	assert.Equal(t, &epform.Viewer{UserID: "sub-pat", Email: pat.Email, Persona: pat.Persona, Roles: []string{"analyst"}}, f.viewers[0])
	assert.Equal(t, tilepage.View{Address: "/", Width: 1280, Height: 800, Origin: "https://news--dev.pages.example"}, f.views[0])
	assert.True(t, f.routes[0].Private)
	assert.Empty(t, f.routes[0].Status.Status, "someone who manages the site sees the release of an environment that is offline")

	f.tree, f.route.Status.Status = site.TreeOutput, ""
	_, err = s.Capture(as("sub-pat"), pat, Request{Site: "news", Environment: "prod", Path: "/a b/?q=1#x", Size: SizePhone, FullPage: true})
	require.NoError(t, err)
	assert.Nil(t, f.viewers[1], "someone who sees only what anyone does is nobody on the page")
	assert.False(t, f.routes[1].Private)
	assert.Equal(t, tilepage.View{Address: "/a%20b/?q=1#x", Width: 390, Height: 844, Phone: true, FullHeight: PartHeight * MaxPictures, PartHeight: PartHeight}, f.views[1])

	f.opens = true
	_, err = s.Capture(as("sub-pat"), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.NotNil(t, f.viewers[2])
	_, err = s.Capture(context.Background(), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.Nil(t, f.viewers[3])
}

// TestAddressOf_KeepsTheFragmentOnTheSitesOwnPage holds #3005: the fragment a
// single-page application routes by is kept, escaped, after the path and
// query, and a fragment holding a whole address is still a fragment of the
// site's own page: no host or scheme is ever taken from it.
func TestAddressOf_KeepsTheFragmentOnTheSitesOwnPage(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "/",
		"/":                     "/",
		"/#":                    "/",
		"/#/orders":             "/#/orders",
		"/app#/orders/42":       "/app#/orders/42",
		"/app?tab=2#/orders/42": "/app?tab=2#/orders/42",
		"/#https://example.com": "/#https://example.com",
		"/#//example.com/x":     "/#//example.com/x",
		"/#a b":                 "/#a%20b",
		"/a b/?q=1#section two": "/a%20b/?q=1#section%20two",
	} {
		got, err := addressOf(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
		u, err := url.Parse("http://own.invalid" + got)
		require.NoError(t, err, in)
		assert.Equal(t, "own.invalid", u.Host, "%s is loaded on the site's own host", in)
	}
}

func TestCapture_NoAccessIsNoSite(t *testing.T) {
	f, s := newFakes()
	f.tree = ""
	for _, env := range []string{"dev", "nosuch"} {
		_, err := s.Capture(as("x"), pat, Request{Site: "news", Environment: env})
		assert.Equal(t, site.ErrNotFound, err)
	}
	f.tree = site.TreeSource
	_, err := s.Capture(as("x"), pat, Request{Site: "news", Environment: "nosuch"})
	assert.Equal(t, site.ErrNoEnvironment, err)
}

func TestCapture_Refusals(t *testing.T) {
	for _, c := range []struct {
		set  func(*fakes, *Service)
		req  Request
		want string
	}{
		{req: Request{Size: "watch"}, want: SizeRefusal},
		{req: Request{Size: SizePhone, Sizes: []string{SizeTablet}}, want: "give size or sizes, not both"},
		{req: Request{Sizes: []string{SizePhone, "watch"}}, want: "each entry of sizes is one size: " + SizeRefusal},
		{req: Request{Sizes: []string{""}}, want: "each entry of sizes is one size: " + SizeRefusal},
		{req: Request{FullPage: true, Look: Look{Options: Options{Clip: &headless.Rect{Width: 1, Height: 1}}}}, want: "give full_page or clip, not both"},
		{req: Request{FullPage: true, Look: Look{Options: Options{ClipSelector: ".hero"}}}, want: "give full_page or clip_selector, not both"},
		{req: Request{Path: "//other.example/"}, want: "path is a path"},
		{req: Request{Path: "https://other.example/"}, want: "path is a path"},
		{req: Request{Path: "about"}, want: "path is a path"},
		{req: Request{Path: "/%zz"}, want: "path is a path"},
		{req: Request{Path: "/" + strings.Repeat("a", maxPath)}, want: "path is a path"},
		{set: func(f *fakes, _ *Service) { f.route.Release = nil }, want: "serves nothing yet"},
		{set: func(f *fakes, _ *Service) { f.tree, f.route.Status.Status = site.TreeOutput, site.StatusRedirect }, want: "not online"},
		{set: func(_ *fakes, s *Service) { s.Bind(nil, nil) }, want: noRenderer},
		{set: func(f *fakes, _ *Service) { f.err["shot"] = fmt.Errorf("x: %w", headless.ErrUnavailable) }, want: noRenderer},
		{set: func(f *fakes, _ *Service) { f.err["shot"] = errors.New("secret detail") }, req: Request{Path: "/x.pdf"}, want: "/x.pdf could not be drawn as a page."},
	} {
		f, s := newFakes()
		if c.set != nil {
			c.set(f, s)
		}
		_, err := s.Capture(as("x"), pat, c.req)
		assert.Contains(t, refusal(t, err), c.want)
	}
	for _, at := range []string{"find", "sees", "opens", "route"} {
		f, s := newFakes()
		f.tree = site.TreeOutput
		f.err[at] = errors.New("down")
		_, err := s.Capture(as("x"), pat, Request{})
		assert.ErrorContains(t, err, "down", at)
	}
	ctx, cancel := context.WithCancel(as("x"))
	cancel()
	assert.Contains(t, refusal(t, drawFailed(ctx, "/slow", errors.New("x"))), "/slow did not finish drawing in 60 seconds.")
}

func TestCapture_TenAMinuteEach(t *testing.T) {
	_, s := newFakes()
	now := time.Now()
	s.gate.Now = func() time.Time { return now }
	for range capturegate.PerMinute {
		_, err := s.Capture(as("pat"), pat, Request{})
		require.NoError(t, err)
		now = now.Add(2 * time.Second)
	}
	_, err := s.Capture(as("pat"), pat, Request{})
	assert.Equal(t, "You have captured 10 pages in the last minute. Try again in 40 seconds.", refusal(t, err))
	_, err = s.Capture(as("jo"), pat, Request{})
	require.NoError(t, err)
	now = now.Add(40 * time.Second)
	_, err = s.Capture(as("pat"), pat, Request{})
	require.NoError(t, err)
	now = now.Add(time.Hour)
	_, err = s.Capture(as("jo"), pat, Request{})
	require.NoError(t, err)
	assert.Equal(t, 1, s.gate.Held(), "only the last minute's people are held")
}

func TestCapture_OneAtATime(t *testing.T) {
	f, s := newFakes()
	ctx, cancel := context.WithCancel(as("jo"))
	f.during = func(context.Context) {
		f.during = nil
		cancel()
		_, err := s.Capture(ctx, pat, Request{})
		assert.ErrorIs(t, err, context.Canceled, "a capture waits for the one being drawn")
	}
	_, err := s.Capture(as("pat"), pat, Request{})
	require.NoError(t, err)
	_, err = s.Capture(as("pat"), pat, Request{})
	require.NoError(t, err, "the turn is given back")
}

func TestCapture_ReportsThePage(t *testing.T) {
	f, s := newFakes()
	f.shot = headless.Shot{
		Image: []byte("png"), ContentType: "image/png", Width: 390, Height: PartHeight, PageWidth: 612, PageHeight: 120_000, Status: http.StatusNotFound,
		Failed: []headless.FailedFile{{URL: "/a"}, {URL: "/b"}}, Parts: partsTo(MaxPictures * PartHeight),
	}
	got, err := s.Capture(as("x"), pat, Request{Path: "/gone", Size: SizePhone, FullPage: true})
	require.NoError(t, err)
	assert.True(t, got.NotFound && got.WiderThanScreen && got.CutOff)
	assert.Equal(t, []string{
		"This site has no page at /gone. This is its Not found page.", "The page is wider than the screen: it is 612 px wide on a 390 px phone.",
		"2 files did not load.", "The page is 20 pictures, each starting where the one before it ends.", "The capture stops 100000 px down a page 120000 px long.",
	}, got.Notes)
	assert.Len(t, got.Pictures, MaxPictures)

	f.shot = headless.Shot{Status: http.StatusInternalServerError, PageHeight: 9000, Failed: []headless.FailedFile{{URL: "/a"}}}
	got, err = s.Capture(as("x"), pat, Request{})
	require.NoError(t, err)
	assert.Equal(t, []string{"The page answered 500.", "1 file did not load."}, got.Notes)

	f.shot = headless.Shot{Status: http.StatusOK}
	got, err = s.Capture(as("x"), pat, Request{})
	require.NoError(t, err)
	assert.Equal(t, []string{}, got.Notes)
	assert.NotNil(t, got.Failed, "an empty list is [], never null")
}

// TestCapture_AHeightIsEverySizes is #3228: sizes drawn at one height, each
// with everything else its size means.
func TestCapture_AHeightIsEverySizes(t *testing.T) {
	f, s := newFakes()
	_, err := s.Capture(as("x"), pat, Request{Sizes: []string{SizePhone, SizeTablet}, Look: Look{Height: 1400}})
	require.NoError(t, err)
	assert.Equal(t, []tilepage.View{
		{Address: "/", Width: 390, Height: 1400, Phone: true, Origin: "https://news--dev.pages.example"},
		{Address: "/", Width: 820, Height: 1400, Phone: true, Origin: "https://news--dev.pages.example"},
	}, f.views)
}

// partsTo is a page's pictures down to height.
func partsTo(height int) []headless.Part {
	out := make([]headless.Part, 0, height/PartHeight+1)
	for y := 0; y < height; y += PartHeight {
		h := min(PartHeight, height-y)
		out = append(out, headless.Part{Image: fmt.Appendf(nil, "at %d", y), ContentType: "image/png", Y: y, PageHeight: h, Width: 390, Height: h})
	}
	return out
}

// TestCapture_AFullPageIsItsPicturesInOrder holds #3066 on a site page: the
// pictures cover it with no gap, a page one picture holds answers as it did,
// and the call is one capture.
func TestCapture_AFullPageIsItsPicturesInOrder(t *testing.T) {
	f, s := newFakes()
	f.shot = headless.Shot{Status: http.StatusOK, PageWidth: 390, PageHeight: 14_000, Parts: partsTo(14_000)}
	got, err := s.Capture(as("x"), pat, Request{Size: SizePhone, FullPage: true})
	require.NoError(t, err)
	require.Len(t, got.Pictures, 3)
	next := 0
	for _, p := range got.Pictures {
		assert.Equal(t, next, p.Y)
		assert.Equal(t, fmt.Sprintf("at %d", p.Y), string(p.Image))
		next = p.Y + p.Height
	}
	assert.Equal(t, 14_000, next)
	assert.False(t, got.CutOff)
	assert.Equal(t, []string{"The page is 3 pictures, each starting where the one before it ends."}, got.Notes)
	assert.Equal(t, "at 0", string(got.Image))

	f.shot = headless.Shot{Status: http.StatusOK, PageWidth: 390, PageHeight: 3000, Parts: partsTo(3000)}
	got, err = s.Capture(as("x"), pat, Request{Size: SizePhone, FullPage: true})
	require.NoError(t, err)
	assert.Nil(t, got.Pictures)
	assert.Equal(t, []int{390, 3000}, []int{got.Width, got.Height})
	assert.Equal(t, []string{}, got.Notes)
}

// TestCapture_EachSizeIsAPicture holds #3006's sizes: one drawing each, in the
// order given, a repeated one once, counted as one capture, with a full page's
// bound shared between them.
func TestCapture_EachSizeIsAPicture(t *testing.T) {
	f, s := newFakes()
	f.shot = headless.Shot{Status: http.StatusOK, Width: 390, Height: 844, PageWidth: 1000, PageHeight: 844, Failed: []headless.FailedFile{{URL: "/a"}}}
	got, err := s.Capture(as("x"), pat, Request{Sizes: []string{SizePhone, SizeTablet, SizeDesktop, SizePhone}})
	require.NoError(t, err)
	assert.Equal(t, []tilepage.View{
		{Address: "/", Width: 390, Height: 844, Phone: true, Origin: "https://news--dev.pages.example"},
		{Address: "/", Width: 820, Height: 1180, Phone: true, Origin: "https://news--dev.pages.example"},
		{Address: "/", Width: 1280, Height: 800, Origin: "https://news--dev.pages.example"},
	}, f.views)
	require.Len(t, got.Pictures, 3)
	assert.Equal(t, []string{SizePhone, SizeTablet, SizeDesktop}, []string{got.Pictures[0].Size, got.Pictures[1].Size, got.Pictures[2].Size})
	assert.Equal(t, []bool{true, true, false}, []bool{got.Pictures[0].WiderThanScreen, got.Pictures[1].WiderThanScreen, got.Pictures[2].WiderThanScreen})
	assert.Equal(t, SizePhone, got.Size)
	assert.Len(t, got.Failed, 1, "a file missing at every size is listed once")
	assert.Contains(t, got.Notes, "tablet: The page is wider than the screen: it is 1000 px wide on a 820 px tablet.")

	one, err := s.Capture(as("x"), pat, Request{Sizes: []string{SizeTablet}})
	require.NoError(t, err)
	assert.Len(t, one.Pictures, 1, "sizes always answers its list")

	_, err = s.Capture(as("x"), pat, Request{Sizes: []string{SizePhone, SizeTablet, SizeDesktop}, FullPage: true})
	require.NoError(t, err)
	assert.Equal(t, 6*PartHeight, f.views[len(f.views)-1].FullHeight)

	for range capturegate.PerMinute - 3 {
		_, err = s.Capture(as("x"), pat, Request{})
		require.NoError(t, err, "each call counted once, however many pictures it returned")
	}
	_, err = s.Capture(as("x"), pat, Request{})
	require.Error(t, err)
}

// A size's failed files join the others': an entry another size listed is
// kept once, and entries alike within one size, other requests with their
// query values blanked, are each kept (#3075).
func TestMergeFailed_KeepsEachRequestOfOneSize(t *testing.T) {
	a := headless.FailedFile{URL: "/endpoints/e/?how=", Status: 500, Reason: "refused"}
	b := headless.FailedFile{URL: "/img/x.png", Status: 404}
	got := mergeFailed([]headless.FailedFile{}, []headless.FailedFile{a, a, b})
	got = mergeFailed(got, []headless.FailedFile{a, b, b})
	assert.Equal(t, []headless.FailedFile{a, a, b, b}, got)
}
