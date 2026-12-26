package headless

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/headless/axe"
)

const (
	// maxLoaded bounds the files a Shot lists as loaded (#3075); Loaded.Total
	// counts every one.
	maxLoaded = 200
	// maxChosen bounds the images a Shot lists with the file each chose.
	maxChosen = 50
	// maxImageName bounds how much of an image's selector is listed.
	maxImageName = 120
	// refsPrefix is the platform's reference route and contentPrefix its
	// signed content link, each with the token that authorizes it in its
	// path (assetrefs.PathPrefix, contenturl.Path).
	refsPrefix    = "/portal/refs/"
	contentPrefix = "/api/v1/portal/content/"
	// hidden stands in for what a listed address leaves out.
	hidden = "…"
)

// Loaded is every file a page loaded (#3075): each address with the status it
// was answered with, and the file each image on the screen chose. Addresses
// are listed as ListedURL lists them, with no query value and no reference
// token, since an address can carry a signed token.
type Loaded struct {
	Files []LoadedFile `json:"files"`
	// Total is how many files the page loaded; Files holds at most 200.
	Total  int           `json:"total"`
	Images []ChosenImage `json:"images"`
	// ImagesTotal is how many images on the screen chose a file; Images
	// holds at most 50.
	ImagesTotal int `json:"images_total"`
}

// LoadedFile is one file a page loaded and what it was answered with.
type LoadedFile struct {
	URL    string `json:"url" example:"/img/hero-1280.webp"`
	Status int    `json:"status" example:"200"`
}

// ChosenImage is an image on the screen and the file it chose from its srcset
// or picture sources.
type ChosenImage struct {
	// Image is a selector for the image: its tag, id and first class.
	Image string `json:"image" example:"img.hero"`
	URL   string `json:"url" example:"/img/hero-1280.webp"`
}

// ListedURL is an address as a capture lists it: a URL of the page's own
// origin as its path, another whole, each query value and the token of a
// reference or a signed content link left out. "/portal/refs/a1/tok?thumbnail=1"
// is listed as "/portal/refs/…?thumbnail=".
func ListedURL(raw, host string) string {
	shown := ownPath(raw, host)
	base, query, hasQuery := strings.Cut(shown, "?")
	for _, prefix := range []string{refsPrefix, contentPrefix} {
		if i := strings.Index(base, prefix); i >= 0 {
			base = base[:i+len(prefix)] + hidden
		}
	}
	if hasQuery {
		keys := []string{}
		for part := range strings.SplitSeq(query, "&") {
			key, _, _ := strings.Cut(part, "=")
			keys = append(keys, key+"=")
		}
		base += "?" + strings.Join(keys, "&")
	}
	if len(base) > maxFailedURL {
		base = strings.ToValidUTF8(base[:maxFailedURL], "") + "..."
	}
	return base
}

// load notes a file the page loaded, once per address.
func (d *drawn) load(url string, status int) {
	if d.loaded == nil || d.loadedSeen[url] {
		return
	}
	d.loadedSeen[url] = true
	d.loaded.Total++
	if len(d.loaded.Files) < maxLoaded {
		d.loaded.Files = append(d.loaded.Files, LoadedFile{URL: url, Status: status})
	}
}

// chosenImages reads the file each image on the screen chose: the images whose
// box meets the screen, with the address the browser picked for each.
const chosenImages = `(function(){var out=[];for(var i of document.images){var r=i.getBoundingClientRect();` +
	`if(!(r.width>0&&r.height>0&&r.bottom>0&&r.right>0&&r.top<innerHeight&&r.left<innerWidth)||!i.currentSrc)continue;` +
	`var n="img"+(i.id?"#"+i.id:"")+(i.classList.length?"."+i.classList[0]:"");out.push([n,i.currentSrc]);}return JSON.stringify(out);})()`

// readChosen adds the images on the screen and the file each chose to out.
func (rs *render) readChosen(ctx context.Context, session string, out *Loaded) error {
	got, _, err := rs.evaluate(ctx, session, chosenImages)
	if err != nil {
		return err
	}
	pairs, ok := chosenPairs(got)
	if !ok {
		return nil
	}
	out.ImagesTotal = len(pairs)
	for _, p := range pairs[:min(len(pairs), maxChosen)] {
		out.Images = append(out.Images, ChosenImage{Image: axe.Plain(p[0], maxImageName), URL: ListedURL(p[1], rs.host)})
	}
	return nil
}

// chosenPairs reads chosenImages' answer as [selector, address] pairs, and
// false for an answer that is not that list: readChosen then lists no images
// and fails nothing, since the picture is the capture.
func chosenPairs(got string) ([][2]string, bool) {
	var pairs [][2]string
	if json.Unmarshal([]byte(got), &pairs) != nil {
		return nil, false
	}
	return pairs, true
}

// Accessibility is what the accessibility rules found on a page (axe).
type Accessibility = axe.Accessibility

// Problem is one rule a page breaks (axe).
type Problem = axe.Problem

// CheckFailed is what Accessibility.Error says when the rules could not run.
const CheckFailed = axe.CheckFailed

const (
	// a11yTimeout bounds the check on one page.
	a11yTimeout = 20 * time.Second
	// a11yWorld names the isolated world the rule set runs in: the page's own
	// script never sees it, and cannot replace a function it calls.
	a11yWorld = "capture-a11y"
)

// checkAccessibility runs the rule set on the page's main document, in a world
// of its own, and reads what it found. A check that cannot run says so and
// fails nothing: the picture is the capture.
func (rs *render) checkAccessibility(ctx context.Context, session string) *Accessibility {
	ctx, cancel := context.WithTimeout(ctx, a11yTimeout)
	defer cancel()
	raw, err := rs.axeViolations(ctx, session)
	if err != nil {
		return axe.Failed()
	}
	return axe.Read(raw)
}

// axeViolations is the rule set's violations on the page, as runAxe encodes
// them.
func (rs *render) axeViolations(ctx context.Context, session string) (string, error) {
	world, err := rs.isolated(ctx, session)
	if err != nil {
		return "", err
	}
	if _, err := rs.evaluateIn(ctx, session, world, axe.Source+";void 0"); err != nil {
		return "", err
	}
	return rs.evaluateIn(ctx, session, world, axe.Run)
}

// isolated is a world of the page's main document that its own script neither
// sees nor changes.
func (rs *render) isolated(ctx context.Context, session string) (int, error) {
	var tree struct {
		FrameTree frameTree `json:"frameTree"`
	}
	if err := rs.c.call(ctx, session, "Page.getFrameTree", nil, &tree); err != nil {
		return 0, err
	}
	var world struct {
		ExecutionContextID int `json:"executionContextId"`
	}
	if err := rs.c.call(ctx, session, "Page.createIsolatedWorld", map[string]any{"frameId": tree.FrameTree.Frame.ID, "worldName": a11yWorld}, &world); err != nil {
		return 0, err
	}
	return world.ExecutionContextID, nil
}

// errThrown is an evaluation that threw. What the page threw is not
// repeated: it is the page's text.
var errThrown = errors.New("headless: the accessibility check did not run")

// evaluateIn runs expr in one execution context, awaiting a promise, and
// returns the string it resolved to.
func (rs *render) evaluateIn(ctx context.Context, session string, contextID int, expr string) (string, error) {
	var res struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		ExceptionDetails *exceptionDetails `json:"exceptionDetails"`
	}
	if err := rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{
		keyExpression: expr, "contextId": contextID, keyAwaitPromise: true, keyReturnByValue: true,
	}, &res); err != nil {
		return "", err
	}
	if d := res.ExceptionDetails; d != nil {
		return "", errThrown
	}
	value, _ := res.Result.Value.(string)
	return value, nil
}
