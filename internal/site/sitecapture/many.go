package sitecapture

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// MaxPaths is how many pages one capture call draws (#3245).
const MaxPaths = 10

// Many is a capture of several pages of one environment, each at every size
// asked for (#3245).
type Many struct {
	Site        string `json:"site" example:"docs"`
	Environment string `json:"environment" example:"dev"`
	// Pages is each page and size drawn, in the order the paths and sizes
	// were given; a page that could not be drawn has its error and nothing
	// else.
	Pages []Page `json:"pages"`
	// Repeated is each accessibility problem found on more than one of the
	// paths, listed once with the paths it is on and kept out of each page's
	// own problems.
	Repeated []RepeatedProblem `json:"repeated_problems"`
	// Pictures says whether the pictures were returned; each is labeled with
	// its path and size.
	Pictures bool `json:"pictures"`
	// Notes says the above in words.
	Notes []string `json:"notes"`

	// Results are the captures behind Pages, one per path, nil for a path
	// that failed.
	Results []*Result `json:"-"`
	paths   []string
}

// Page is one path at one size.
type Page struct {
	Path string `json:"path" example:"/guides/"`
	Size string `json:"size" example:"phone"`
	// Status is what the page answered; NotFound is true for a 404.
	Status   int  `json:"status,omitempty" example:"200"`
	NotFound bool `json:"not_found,omitempty"`
	Settled  bool `json:"settled"`
	// Accessibility is the page's totals by impact, and the problems found
	// on this path alone.
	Accessibility *headless.Accessibility `json:"accessibility,omitempty"`
	// Picture is the number of the page's first picture among those
	// returned, from 1; 0 with no pictures.
	Picture int `json:"picture,omitempty" example:"1"`
	// Error is why this page could not be drawn; the others are complete.
	Error string `json:"error,omitempty"`
}

// RepeatedProblem is one problem several paths share.
type RepeatedProblem struct {
	headless.Problem
	Paths []string `json:"paths"`
}

// ManyRequest is the pages a capture of several draws.
type ManyRequest struct {
	Request
	Paths []string
	// NoPictures draws each page for its accessibility check alone and
	// returns no picture. It counts as a capture.
	NoPictures bool
}

// check refuses a call no drawing can answer, naming the bound and what to
// send.
func (m ManyRequest) check() error {
	switch {
	case len(m.Paths) == 0:
		return refused("paths is empty; name the pages to capture, such as [\"/\", \"/guides/\"].")
	case len(m.Paths) > MaxPaths:
		return refused("paths names %d pages, more than the %d one capture draws; split them over several calls.", len(m.Paths), MaxPaths)
	case m.NoPictures && !m.Look.Accessibility:
		return refused("pictures: false returns no picture, so it is only for accessibility: true.")
	case m.FullPage:
		return refused("full_page draws one page to its foot; it is not with paths.")
	}
	return nil
}

// gated counts the capture against the person's minute, unless CaptureMany
// already has, and waits for the replica's turn.
func (s *Service) gated(ctx context.Context, actor sitesvc.Actor, req Request) (func(), error) {
	if req.counted {
		return turn(ctx, s.gate)
	}
	return Gated(ctx, s.gate, Who(ctx, actor.Email))
}

// CaptureMany draws several pages of one environment as the person ctx
// carries. Every page is counted against the person's minute before the
// first is drawn, an accessibility check with no picture as much as a
// capture, since it holds the browser as long. A page that fails is reported
// in its own entry and the others are drawn.
func (s *Service) CaptureMany(ctx context.Context, actor sitesvc.Actor, req ManyRequest) (*Many, error) {
	if err := req.check(); err != nil {
		return nil, err
	}
	first := req.Request
	first.Path = req.Paths[0]
	as, err := s.admit(ctx, actor, first)
	if err != nil {
		return nil, err
	}
	if err := first.check(); err != nil {
		return nil, err
	}
	for _, p := range req.Paths {
		one := first
		one.Path = p
		if _, err := viewsOf(one); err != nil {
			return nil, err
		}
	}
	if err := s.gate.AllowN(Who(ctx, actor.Email), len(req.Paths)); err != nil {
		return nil, refused("%s", err.Error())
	}
	out := &Many{Site: as.site.Name, Environment: as.env, Pages: []Page{}, Repeated: []RepeatedProblem{}, Pictures: !req.NoPictures, Notes: []string{}, paths: req.Paths}
	for _, p := range req.Paths {
		one := req.Request
		one.Path, one.counted = p, true
		res, err := s.Capture(ctx, actor, one)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			out.Pages = append(out.Pages, Page{Path: p, Size: sizeOf(req.Request), Error: pageError(err)})
			out.Results = append(out.Results, nil)
			continue
		}
		out.Results = append(out.Results, res)
		out.Pages = append(out.Pages, pagesOf(p, res)...)
	}
	out.number()
	out.Repeated = repeated(out.Pages)
	out.Notes = out.notes()
	return out, nil
}

// sizeOf is the size a failed page is reported at: the first asked for.
func sizeOf(req Request) string {
	if len(req.Sizes) > 0 {
		return req.Sizes[0]
	}
	return cmp.Or(req.Size, SizeDesktop)
}

// pagesOf is one entry per size of a path's capture.
func pagesOf(path string, res *Result) []Page {
	if len(res.Pictures) == 0 {
		return []Page{{Path: path, Size: res.Size, Status: res.Status, NotFound: res.NotFound, Settled: res.Settled, Accessibility: res.Accessibility}}
	}
	out := []Page{}
	for _, pic := range res.Pictures {
		if pic.Y != 0 {
			continue
		}
		out = append(out, Page{Path: path, Size: pic.Size, Status: res.Status, NotFound: res.NotFound, Settled: res.Settled, Accessibility: pic.Accessibility})
	}
	return out
}

// number gives each page drawn the number of its first picture among those
// returned, in order.
func (m *Many) number() {
	if !m.Pictures {
		return
	}
	n, i := 1, 0
	for _, res := range m.Results {
		if res == nil {
			i++
			continue
		}
		for _, pic := range images(res) {
			if pic.first && i < len(m.Pages) {
				m.Pages[i].Picture = n
				i++
			}
			n++
		}
	}
}

// labeled is one picture of a capture, with whether it is the first of its
// size.
type labeled struct {
	first bool
}

// images is a capture's pictures, marking the first of each size.
func images(res *Result) []labeled {
	if len(res.Pictures) == 0 {
		return []labeled{{first: true}}
	}
	out := make([]labeled, 0, len(res.Pictures))
	for _, p := range res.Pictures {
		out = append(out, labeled{first: p.Y == 0})
	}
	return out
}

// Labels is, for each picture a capture of several returns, in order, the
// path and size it shows.
func (m *Many) Labels() []string {
	out := []string{}
	for i, res := range m.Results {
		if res == nil {
			continue
		}
		path := m.paths[i]
		if len(res.Pictures) == 0 {
			out = append(out, fmt.Sprintf("%s at %s", path, res.Size))
			continue
		}
		for _, p := range res.Pictures {
			label := fmt.Sprintf("%s at %s", path, p.Size)
			if p.Y > 0 {
				label += fmt.Sprintf(", from %d px down", p.Y)
			}
			out = append(out, label)
		}
	}
	return out
}

// repeated takes each problem found on more than one path out of the pages'
// own lists and lists it once, with its paths. A problem is its rule: the
// same rule on two pages is one problem to fix in a shared template.
func repeated(pages []Page) []RepeatedProblem {
	paths, first := problemPaths(pages)
	out := []RepeatedProblem{}
	for _, rule := range slices.Sorted(maps.Keys(paths)) {
		if len(paths[rule]) > 1 {
			out = append(out, RepeatedProblem{Problem: first[rule], Paths: paths[rule]})
		}
	}
	shared := map[string]bool{}
	for _, r := range out {
		shared[r.Rule] = true
	}
	for i := range pages {
		pages[i].Accessibility = withoutShared(pages[i].Accessibility, shared)
	}
	return out
}

// problemPaths is each rule the pages' checks found, with the paths it was
// found on and the first problem reported for it.
func problemPaths(pages []Page) (paths map[string][]string, first map[string]headless.Problem) {
	paths, first = map[string][]string{}, map[string]headless.Problem{}
	for _, p := range pages {
		if p.Accessibility == nil {
			continue
		}
		for _, pr := range p.Accessibility.Problems {
			if _, ok := first[pr.Rule]; !ok {
				first[pr.Rule] = pr
			}
			if !slices.Contains(paths[pr.Rule], p.Path) {
				paths[pr.Rule] = append(paths[pr.Rule], p.Path)
			}
		}
	}
	return paths, first
}

// withoutShared is a page's check with the problems listed as repeated taken
// out of its list; its totals stay the page's own.
func withoutShared(a *headless.Accessibility, shared map[string]bool) *headless.Accessibility {
	if a == nil || len(shared) == 0 {
		return a
	}
	own := *a
	own.Problems = slices.DeleteFunc(slices.Clone(a.Problems), func(p headless.Problem) bool { return shared[p.Rule] })
	return &own
}

// notes says what the capture found, in words.
func (m *Many) notes() []string {
	failed, missing := 0, []string{}
	for _, p := range m.Pages {
		switch {
		case p.Error != "":
			failed++
		case p.NotFound && !slices.Contains(missing, p.Path):
			missing = append(missing, p.Path)
		}
	}
	drawn := len(m.Pages) - failed
	out := []string{fmt.Sprintf("%d pages drawn.", drawn)}
	if drawn == 1 {
		out[0] = "1 page drawn."
	}
	if failed > 0 {
		out = append(out, fmt.Sprintf("%d could not be drawn; each says why in its error.", failed))
	}
	if len(missing) > 0 {
		out = append(out, "Not found: "+strings.Join(missing, ", ")+".")
	}
	if len(m.Repeated) > 0 {
		out = append(out, fmt.Sprintf("%d accessibility problems are on more than one page and are listed once in repeated_problems.", len(m.Repeated)))
	}
	if !m.Pictures {
		out = append(out, "No pictures were taken back: pictures is false.")
	}
	return out
}

// pageError is what one page's entry says of its failure: a refusal as it
// was written, anything else as a failure to draw it.
func pageError(err error) string {
	if r, ok := errors.AsType[*sitesvc.RefusedError](err); ok {
		return r.Msg
	}
	return "The page could not be drawn: " + err.Error()
}
