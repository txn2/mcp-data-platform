package assetcapture

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
)

// fakeDrawer plays the page: a deck reports its slides as the step would.
type fakeDrawer struct {
	slides int
	// on is the slide the deck says it is on, 0 for one that says nothing.
	on     int
	pages  []headless.Page
	failed []headless.FailedFile
	// height is the page's; a full page is drawn in parts down to it.
	height int
	err    error
	// writes is whether each page was drawn with writes refused.
	writes []bool
	// report is what the page reports beside its picture.
	report headless.Shot
}

func (f *fakeDrawer) Shot(ctx context.Context, p headless.Page) (*headless.Shot, error) {
	f.pages = append(f.pages, p)
	f.writes = append(f.writes, !scriptsession.NoWrites(ctx))
	if f.err != nil {
		return nil, f.err
	}
	if f.slides > 0 {
		got, ok := p.Files(slidesPath+strconv.Itoa(f.slides), http.Header{})
		if !ok || got.Status != http.StatusNoContent {
			return nil, errors.New("the slide count was not answered")
		}
		if got, ok := p.Files(slidePath+strconv.Itoa(f.on), http.Header{}); !ok || got.Status != http.StatusNoContent {
			return nil, errors.New("the slide it is on was not answered")
		}
	}
	shot := &headless.Shot{
		Image: []byte("png"), ContentType: "image/png", Width: p.Width, Height: p.Height, PageWidth: p.Width + 10, PageHeight: max(f.height, 900),
		Failed:  append([]headless.FailedFile{{URL: slidesPath + "3"}, {URL: slidePath + "1"}}, f.failed...),
		ScrollY: f.report.ScrollY, Loaded: f.report.Loaded, Accessibility: f.report.Accessibility,
		Unsettled: f.report.Unsettled, MapsUnfinished: f.report.MapsUnfinished,
	}
	for y := 0; p.PartHeight > 0 && y < min(shot.PageHeight, p.FullHeight); y += p.PartHeight {
		h := min(p.PartHeight, shot.PageHeight-y)
		shot.Parts = append(shot.Parts, headless.Part{Image: []byte("at " + strconv.Itoa(y)), ContentType: "image/png", Y: y, PageHeight: h, Width: p.Width, Height: h})
	}
	if len(shot.Parts) > 0 {
		shot.Image, shot.Height = shot.Parts[0].Image, shot.Parts[0].Height
	}
	return shot, nil
}

func service(d *fakeDrawer) *Service {
	s := &Service{gate: capturegate.New()}
	s.Bind(d, func(p string, _ http.Header) (headless.File, bool) {
		return headless.File{Body: []byte(p)}, strings.HasPrefix(p, "/portal/refs/")
	}, tilepage.CaptureRoutes{})
	return s
}

const page = `<!DOCTYPE html><html><head><title>x</title></head><body><img src="mcp://resource/logo.png"></body></html>`

func TestCapture_APage(t *testing.T) {
	d := &fakeDrawer{failed: []headless.FailedFile{{URL: "/portal/refs/gone", Status: 404}}}
	got, err := service(d).Capture(context.Background(), Request{Document: []byte(page), Size: "phone", Undeclared: []string{"mcp://resource/logo.png"}, Who: "pat"})
	require.NoError(t, err)
	assert.Equal(t, "phone", got.Size)
	assert.Zero(t, got.Slides)
	require.Len(t, got.Pictures, 1)
	pic := got.Pictures[0]
	assert.Equal(t, 390, d.pages[0].Width, "a phone's width, as a site page is drawn at")
	assert.True(t, d.pages[0].Phone)
	assert.Equal(t, []headless.FailedFile{{URL: "/portal/refs/gone", Status: 404}, {URL: "mcp://resource/logo.png", Reason: "not declared"}}, pic.Failed)
	assert.True(t, pic.WiderThanScreen)
	assert.Contains(t, pic.Notes, "2 files did not load.")
	assert.Equal(t, []byte("png"), pic.Image)
	assert.Contains(t, string(d.pages[0].Document), "<head><script>(function(){", "the step runs before the document's scripts")
	assert.Equal(t, []string{}, got.Notes)

	f, ok := d.pages[0].Files("/portal/refs/abc", http.Header{})
	assert.True(t, ok)
	assert.Equal(t, "/portal/refs/abc", string(f.Body), "a declared reference is answered by the public routes")
	_, ok = d.pages[0].Files("/api/v1/portal/assets", http.Header{})
	assert.False(t, ok, "no other route of the platform answers the page")

	got, err = service(d).Capture(context.Background(), Request{Document: []byte(page), All: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"This asset is not a slide deck, so it was drawn as one page."}, got.Notes)
	assert.Equal(t, 1280, d.pages[len(d.pages)-1].Width)
}

// TestCapture_AMapNotDrawnInTimeIsSaid holds #3729: every map on the asset is
// waited for within the time it has to settle, and one not drawn by then is a
// picture with settled false and a note.
func TestCapture_AMapNotDrawnInTimeIsSaid(t *testing.T) {
	d := &fakeDrawer{}
	got, err := service(d).Capture(context.Background(), Request{Document: []byte(page)})
	require.NoError(t, err)
	assert.True(t, got.Settled)
	assert.True(t, d.pages[0].Maps)
	assert.Equal(t, sitecapture.DrawTimeout, d.pages[0].SettleWithin)

	d = &fakeDrawer{report: headless.Shot{Unsettled: true, MapsUnfinished: true}}
	got, err = service(d).Capture(context.Background(), Request{Document: []byte(page)})
	require.NoError(t, err)
	assert.False(t, got.Settled)
	assert.NotEmpty(t, got.Pictures[0].Image)
	assert.Contains(t, got.Pictures[0].Notes, sitecapture.UnfinishedMapNote)
}

// A height goes with a size and with none (#3228).
func TestCapture_AHeight(t *testing.T) {
	d := &fakeDrawer{}
	for _, size := range []string{"phone", ""} {
		_, err := service(d).Capture(context.Background(), Request{Document: []byte(page), Size: size, Look: sitecapture.Look{Height: 1200}})
		require.NoError(t, err)
	}
	assert.Equal(t, []int{390, 1200, 1280, 1200}, []int{d.pages[0].Width, d.pages[0].Height, d.pages[1].Width, d.pages[1].Height})
	assert.True(t, d.pages[0].Phone, "a phone at another height is a phone")
	assert.False(t, d.pages[1].Phone)
	_, err := service(d).Capture(context.Background(), Request{Document: []byte(page), Size: "phone", Look: sitecapture.Look{Height: 200}})
	assert.ErrorContains(t, err, "from 480 to 2000")
}

func TestCapture_ADeck(t *testing.T) {
	d := &fakeDrawer{slides: 3}
	got, err := service(d).Capture(context.Background(), Request{Document: []byte(page), All: true})
	require.NoError(t, err)
	assert.Equal(t, 3, got.Slides)
	require.Len(t, got.Pictures, 3, "one picture per slide")
	for i, pic := range got.Pictures {
		assert.Equal(t, i+1, pic.Slide)
		assert.Contains(t, string(d.pages[i].Document), "var target="+strconv.Itoa(i+1)+";")
		assert.Empty(t, pic.Failed, "the slide count is not a failed load")
	}

	d = &fakeDrawer{slides: 3}
	got, err = service(d).Capture(context.Background(), Request{Document: []byte(page), Slide: 2})
	require.NoError(t, err)
	require.Len(t, got.Pictures, 1)
	assert.Equal(t, 2, got.Pictures[0].Slide)

	got, err = service(&fakeDrawer{slides: 3, on: 2}).Capture(context.Background(), Request{Document: []byte(page), Slide: 2})
	require.NoError(t, err)
	assert.NotContains(t, strings.Join(got.Pictures[0].Notes, " "), "was asked for")

	got, err = service(&fakeDrawer{slides: 3, on: 1}).Capture(context.Background(), Request{Document: []byte(page), Slide: 2})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Pictures[0].Slide, "the slide that is drawn (#3760)")
	assert.Contains(t, got.Pictures[0].Notes, "Slide 2 was asked for and slide 1 is drawn: the deck moves itself back to it.")

	_, err = service(&fakeDrawer{slides: 3, on: 3}).Capture(context.Background(), Request{Document: []byte(page), Slide: 7})
	assert.EqualError(t, err, "the deck has 3 slides; slide is a number from 1 to 3")

	d = &fakeDrawer{slides: MaxSlides + 5}
	got, err = service(d).Capture(context.Background(), Request{Document: []byte(page), All: true})
	require.NoError(t, err)
	assert.Len(t, got.Pictures, MaxSlides)
	assert.Equal(t, []string{"The deck has 25 slides; the first 20 were drawn. Draw a later one with slide set to its number."}, got.Notes)
}

func TestCapture_Refusals(t *testing.T) {
	ctx := context.Background()
	_, err := service(&fakeDrawer{}).Capture(ctx, Request{Size: "watch"})
	assert.EqualError(t, err, sitecapture.SizeRefusal)
	_, err = service(&fakeDrawer{}).Capture(ctx, Request{Slide: -1})
	assert.ErrorContains(t, err, "counted from 1")
	_, err = New().Capture(ctx, Request{})
	assert.EqualError(t, err, noRenderer)
	_, err = service(&fakeDrawer{err: headless.ErrUnavailable}).Capture(ctx, Request{})
	assert.EqualError(t, err, noRenderer)
	_, err = service(&fakeDrawer{err: errors.New("crashed")}).Capture(ctx, Request{})
	assert.EqualError(t, err, "The asset could not be drawn as a page.")
	done, cancel := context.WithCancel(ctx)
	cancel()
	assert.EqualError(t, drawFailed(done, errors.New("x")), "The asset did not finish drawing in 60 seconds.")
	var r *sitesvc.RefusedError
	assert.ErrorAs(t, err, &r)
	assert.NotNil(t, Default())

	s := service(&fakeDrawer{})
	for range capturegate.PerMinute {
		_, err = s.Capture(ctx, Request{Who: "pat"})
		require.NoError(t, err)
	}
	_, err = s.Capture(ctx, Request{Who: "pat"})
	assert.ErrorContains(t, err, "You have captured 10 pages in the last minute.")
}

func TestWithCaptureStep(t *testing.T) {
	assert.True(t, strings.HasPrefix(string(WithCaptureStep([]byte("<p>hi</p>"), 0)), "<script>"), "no head or html tag: the step goes first")
	assert.Contains(t, string(WithCaptureStep([]byte("<p>hi</p>"), 0)), "var target=1;")
	got := string(WithCaptureStep([]byte(`<!DOCTYPE html><html lang="en"><body>x</body></html>`), 4))
	assert.True(t, strings.HasPrefix(got, `<!DOCTYPE html><html lang="en"><script>`))
	assert.Contains(t, got, "var target=4;")
}

func TestCapture_DrawsEachPictureAsItsLookAsks(t *testing.T) {
	d := &fakeDrawer{slides: 2}
	look := sitecapture.Look{Format: sitecapture.FormatJPEG, Quality: 50, ClipSelector: ".chart", ColorScheme: sitecapture.SchemeDark}
	_, err := service(d).Capture(context.Background(), Request{Document: []byte(page), All: true, Look: look})
	require.NoError(t, err)
	require.Len(t, d.pages, 2)
	for _, p := range d.pages {
		assert.True(t, p.Dark)
		assert.Equal(t, []any{".chart", sitecapture.FormatJPEG, 50}, []any{p.ClipSelector, p.Format, p.Quality})
	}

	_, err = service(&fakeDrawer{}).Capture(context.Background(), Request{Look: sitecapture.Look{Options: sitecapture.Options{Format: "bmp"}}})
	assert.EqualError(t, err, "format is png, jpeg or webp")
	_, err = service(&fakeDrawer{err: &headless.PageError{Msg: `clip_selector ".chart" matches no element on the page`}}).Capture(context.Background(), Request{})
	assert.EqualError(t, err, `clip_selector ".chart" matches no element on the page`)
}

// TestCapture_AFullPage holds #3066: an asset page is drawn to its foot, in
// pictures that cover it with no gap, past the bound it says where it stopped,
// and a part of an asset is refused with it.
func TestCapture_AFullPage(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		height, pictures, reach int
		notes                   []string
	}{
		{3000, 1, 3000, []string{}},
		{14_000, 3, 14_000, []string{"The page is 3 pictures, each starting where the one before it ends."}},
		{130_000, 20, 100_000, []string{"The page is 20 pictures, each starting where the one before it ends.", "The capture stops 100000 px down a page 130000 px long."}},
	} {
		d := &fakeDrawer{height: c.height, failed: []headless.FailedFile{{URL: "/gone", Status: http.StatusNotFound}}}
		got, err := service(d).Capture(ctx, Request{Document: []byte(page), Size: "phone", FullPage: true})
		require.NoError(t, err)
		require.Len(t, got.Pictures, c.pictures)
		next := 0
		for i, p := range got.Pictures {
			assert.Equal(t, next, p.Y)
			assert.Equal(t, "at "+strconv.Itoa(p.Y), string(p.Image))
			assert.NotNil(t, p.Failed)
			assert.NotNil(t, p.Notes)
			assert.Equal(t, i == 0, len(p.Failed) == 1, "a file that failed is listed once")
			next = p.Y + p.Height
		}
		assert.Equal(t, c.reach, next)
		assert.Equal(t, c.height > c.reach, got.CutOff)
		assert.Equal(t, c.notes, got.Notes)
		assert.Len(t, d.pages, 1, "the page is loaded once")
		assert.Contains(t, d.pages[0].Ready, "loading", "images below the fold are waited on")
	}

	deck, err := service(&fakeDrawer{slides: 3}).Capture(ctx, Request{Document: []byte(page), FullPage: true})
	require.NoError(t, err)
	assert.Len(t, deck.Pictures, 1)
	assert.Contains(t, deck.Notes[0], "slide deck")

	for want, req := range map[string]Request{
		"give full_page or slide, not both":         {Slide: 2},
		"give full_page or clip, not both":          {Look: sitecapture.Look{Options: sitecapture.Options{Clip: &headless.Rect{Width: 1, Height: 1}}}},
		"give full_page or clip_selector, not both": {Look: sitecapture.Look{Options: sitecapture.Options{ClipSelector: ".hero"}}},
	} {
		d := &fakeDrawer{}
		req.FullPage = true
		_, err := service(d).Capture(ctx, req)
		require.EqualError(t, err, want)
		assert.Empty(t, d.pages)
	}
	_, err = service(&fakeDrawer{}).Capture(ctx, Request{All: true, FullPage: true})
	require.EqualError(t, err, "give full_page or slide, not both")
}

// formRoutes stands in for the platform's routes: a form's page, and a
// record of what reached them.
type formRoutes struct{ seen []*http.Request }

func (m *formRoutes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.seen = append(m.seen, r)
	w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
	_, _ = w.Write([]byte("<label>Email</label>"))
}

// TestCapture_LoadsTheFormsItEmbeds holds #3074 on an asset: a capture loads
// a form at the platform's address and on the page's own origin, as from a
// reader's sandboxed frame and with writes refused; any other platform path
// is declined saying why, and a page drawn for a person is drawn with writes
// refused.
func TestCapture_LoadsTheFormsItEmbeds(t *testing.T) {
	d := &fakeDrawer{}
	m := &formRoutes{}
	s := service(d)
	s.Bind(d, s.files, tilepage.CaptureRoutes{Routes: m, Host: "platform.example.com"})
	_, err := s.Capture(context.Background(), Request{Document: []byte(page), Size: "phone", Who: "pat"})
	require.NoError(t, err)
	require.Len(t, d.pages, 1)
	assert.Equal(t, []bool{false}, d.writes, "a page being captured writes nothing")
	sub := d.pages[0].Substitute
	form, _ := url.Parse("https://platform.example.com/forms/signup?form_embed=m&form_viewer=s3cr3t")
	f, ok := sub(form, false, http.Header{"Origin": {"https://t-1.render.invalid"}})
	require.True(t, ok)
	assert.Equal(t, "<label>Email</label>", string(f.Body))
	assert.Equal(t, "https://t-1.render.invalid", f.Header["Access-Control-Allow-Origin"])
	require.Len(t, m.seen, 1)
	assert.Equal(t, "null", m.seen[0].Header.Get("Origin"), "as from the portal's sandboxed frame")
	assert.Equal(t, "form_embed=m", m.seen[0].URL.RawQuery, "the person capturing's viewer token is removed")
	assert.True(t, scriptsession.NoWrites(m.seen[0].Context()))

	own, _ := url.Parse("https://t-1.render.invalid/endpoints/orders?x=1")
	_, ok = sub(own, true, nil)
	assert.True(t, ok, "an endpoint named by its path is the platform's")
	ref, _ := url.Parse("https://t-1.render.invalid/portal/refs/a/b")
	_, ok = sub(ref, true, nil)
	assert.False(t, ok, "a reference is the page's own file")
	other, _ := url.Parse("https://cdn.example.com/forms/x")
	_, ok = sub(other, false, nil)
	assert.False(t, ok, "another host is fetched as before")
	admin, _ := url.Parse("https://platform.example.com/api/v1/admin/users")
	f, ok = sub(admin, false, nil)
	require.True(t, ok)
	assert.Equal(t, tilepage.DeclinedReason, f.Reason)
	assert.Len(t, m.seen, 2, "a declined path never reaches the routes")
}

// TestCapture_AtAWidthWithWhatThePageReports holds #3075 and #3076 on an
// asset.
func TestCapture_AtAWidthWithWhatThePageReports(t *testing.T) {
	a := &headless.Accessibility{Problems: []headless.Problem{}, Total: 0, ByImpact: map[string]int{}}
	d := &fakeDrawer{report: headless.Shot{ScrollY: 40, Loaded: &headless.Loaded{Files: []headless.LoadedFile{}}, Accessibility: a}}
	got, err := service(d).Capture(context.Background(), Request{Document: []byte(page), Look: sitecapture.Look{Options: sitecapture.Options{Loaded: true, Accessibility: true}, Width: 1100, Height: 700, KeepScroll: true}, Who: "pat"})
	require.NoError(t, err)
	assert.Equal(t, "1100px", got.Size)
	assert.Equal(t, []int{1100, 700}, []int{d.pages[0].Width, d.pages[0].Height})
	assert.True(t, d.pages[0].KeepScroll && d.pages[0].ListLoaded && d.pages[0].Accessibility)
	p := got.Pictures[0]
	assert.Equal(t, 40, p.ScrollY)
	assert.Same(t, a, p.Accessibility)
	assert.NotNil(t, p.Loaded)
	assert.Contains(t, p.Notes, "Accessibility: the rules found no problem.")

	_, err = service(d).Capture(context.Background(), Request{Document: []byte(page), Size: "phone", Look: sitecapture.Look{Width: 1100}, Who: "pat"})
	assert.ErrorContains(t, err, "give size or width, not both")
	_, err = service(d).Capture(context.Background(), Request{Document: []byte(page), Look: sitecapture.Look{Width: 3000}, Who: "pat"})
	assert.ErrorContains(t, err, "from 320 to 2560")
}
