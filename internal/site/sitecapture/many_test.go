package sitecapture

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless"
)

func a11y(rules ...string) *headless.Accessibility {
	a := &headless.Accessibility{Problems: []headless.Problem{}, ByImpact: map[string]int{"serious": len(rules)}, Total: len(rules)}
	for _, r := range rules {
		a.Problems = append(a.Problems, headless.Problem{Rule: r, Impact: "serious", Help: r + " help"})
	}
	return a
}

// TestCaptureMany_EachPathAndSizeWithRepeatedProblemsOnce holds #3245: three
// paths at two sizes are six entries, a problem on every page is listed once
// with its paths, and a 404 is reported in its own complete entry.
func TestCaptureMany_EachPathAndSizeWithRepeatedProblemsOnce(t *testing.T) {
	f, s := newFakes()
	shots := []headless.Shot{
		{Status: http.StatusOK, Accessibility: a11y("color-contrast", "image-alt")},
		{Status: http.StatusOK, Accessibility: a11y("color-contrast", "image-alt")},
		{Status: http.StatusOK, Accessibility: a11y("color-contrast", "label")},
		{Status: http.StatusOK, Accessibility: a11y("color-contrast", "label")},
		{Status: http.StatusNotFound, Accessibility: a11y("color-contrast")},
		{Status: http.StatusNotFound, Accessibility: a11y("color-contrast")},
	}
	n := 0
	f.during = func(context.Context) { f.shot = shots[n]; n++ }
	req := ManyRequest{Site: "news", Sizes: []string{SizePhone, SizeDesktop}, Look: Look{Accessibility: true}, Paths: []string{"/", "/guides/", "/missing/"}, NoPictures: true}
	got, err := s.CaptureMany(as("pat"), pat, req)
	require.NoError(t, err)
	require.Len(t, got.Pages, 6)
	assert.Equal(t, []string{"/", "/", "/guides/", "/guides/", "/missing/", "/missing/"}, []string{got.Pages[0].Path, got.Pages[1].Path, got.Pages[2].Path, got.Pages[3].Path, got.Pages[4].Path, got.Pages[5].Path})
	assert.Equal(t, SizePhone, got.Pages[0].Size)
	assert.Equal(t, SizeDesktop, got.Pages[1].Size)
	require.Len(t, got.Repeated, 1)
	assert.Equal(t, "color-contrast", got.Repeated[0].Rule)
	assert.Equal(t, []string{"/", "/guides/", "/missing/"}, got.Repeated[0].Paths)
	assert.Equal(t, "image-alt", got.Pages[0].Accessibility.Problems[0].Rule, "a problem of one path stays in its entry")
	assert.Equal(t, 2, got.Pages[0].Accessibility.Total, "the totals stay the page's own")
	assert.Len(t, got.Pages[0].Accessibility.Problems, 1)
	assert.Equal(t, http.StatusNotFound, got.Pages[4].Status)
	assert.True(t, got.Pages[4].NotFound)
	assert.False(t, got.Pictures)
	assert.Zero(t, got.Pages[0].Picture)
	assert.Contains(t, got.Notes, "Not found: /missing/.")
	assert.Equal(t, 1, s.gate.Held(), "one person counted")
}

// TestCaptureMany_CountsEachPage: a call counts its pages, and the call that
// would go past the minute's limit is refused whole.
func TestCaptureMany_CountsEachPage(t *testing.T) {
	_, s := newFakes()
	now := time.Now()
	s.gate.Now = func() time.Time { return now }
	paths := []string{"/a/", "/b/", "/c/", "/d/", "/e/", "/f/", "/g/"}
	_, err := s.CaptureMany(as("pat"), pat, ManyRequest{Site: "news", Paths: paths})
	require.NoError(t, err)
	_, err = s.CaptureMany(as("pat"), pat, ManyRequest{Site: "news", Paths: paths[:4]})
	assert.Contains(t, refusal(t, err), "This call draws 4 pages, and you have captured 7 of your 10 in the last minute.")
	_, err = s.CaptureMany(as("pat"), pat, ManyRequest{Site: "news", Look: Look{Accessibility: true}, Paths: paths[:3], NoPictures: true})
	require.NoError(t, err, "a check with no picture counts as a capture, and three fit")
	_, err = s.Capture(as("pat"), pat, Request{Site: "news"})
	assert.Contains(t, refusal(t, err), "You have captured 10 pages")
}

func TestCaptureMany_Refusals(t *testing.T) {
	_, s := newFakes()
	eleven := make([]string, MaxPaths+1)
	for i := range eleven {
		eleven[i] = "/"
	}
	cases := map[string]ManyRequest{
		"paths is empty":                     {Site: "news", Paths: []string{}},
		"more than the 10 one capture draws": {Site: "news", Paths: eleven},
		"only for accessibility: true":       {Site: "news", Paths: []string{"/"}, NoPictures: true},
		"it is not with paths":               {Site: "news", FullPage: true, Paths: []string{"/"}},
		"allow_writes is accepted only":      {Site: "news", Environment: "prod", AllowWrites: true, Paths: []string{"/"}},
	}
	for want, req := range cases {
		_, err := s.CaptureMany(as("pat"), pat, req)
		assert.Contains(t, refusal(t, err), want)
	}
	assert.Zero(t, s.gate.Held(), "a refused call counts nothing")
}

// TestCaptureMany_APageThatFailsIsItsOwnEntry: a page that cannot be drawn is
// reported in its entry, the next page is still drawn, and the numbered
// pictures skip it.
func TestCaptureMany_APageThatFailsIsItsOwnEntry(t *testing.T) {
	f, s := newFakes()
	calls := 0
	f.during = func(context.Context) {
		calls++
		f.err["shot"] = nil
		if calls == 3 {
			f.err["shot"] = errors.New("the page crashed the tab")
		}
	}
	got, err := s.CaptureMany(as("pat"), pat, ManyRequest{Site: "news", Sizes: []string{SizePhone, SizeTablet}, Paths: []string{"/", "/b/", "/c/"}})
	require.NoError(t, err)
	require.Len(t, got.Pages, 5)
	assert.Equal(t, "/b/", got.Pages[2].Path)
	assert.Equal(t, "/b/ could not be drawn as a page.", got.Pages[2].Error, "the raw error is logged, never answered")
	assert.Equal(t, []int{1, 2, 0, 3, 4}, []int{got.Pages[0].Picture, got.Pages[1].Picture, got.Pages[2].Picture, got.Pages[3].Picture, got.Pages[4].Picture})
	assert.Equal(t, []string{"/ at phone", "/ at tablet", "/c/ at phone", "/c/ at tablet"}, got.Labels())
	assert.Contains(t, got.Notes, "1 could not be drawn; each says why in its error.")

	_, err = s.CaptureMany(as("jo"), pat, ManyRequest{Site: "news", Paths: []string{"/", "blog"}})
	assert.Contains(t, refusal(t, err), "path is a path of the site", "a path no page can have refuses the call before anything is drawn")
}
