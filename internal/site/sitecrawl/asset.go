package sitecrawl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// assetHops is how many redirects a copy follows to a file a page loads.
const assetHops = 5

// assetRels are the <link> relations that load a file; the others (canonical,
// alternate, next) name a page.
var assetRels = []string{"stylesheet", "icon", "apple-touch-icon", "mask-icon", "preload", "modulepreload", "manifest"}

// loadsFile reports whether n's addresses are files the page loads rather than
// pages it names or frames.
func loadsFile(n *html.Node) bool {
	switch n.DataAtom {
	case atom.A, atom.Iframe:
		return false
	case atom.Link:
		for _, a := range n.Attr {
			if a.Key == "rel" {
				return slices.ContainsFunc(strings.Fields(strings.ToLower(a.Val)), func(rel string) bool {
					return slices.Contains(assetRels, rel)
				})
			}
		}
		return false
	default:
		return true
	}
}

// enqueueAsset queues the file a page loads at p, linked with query. A file
// already asked for and not copied, as a page or with no query, is asked for
// again now that more is known about it.
func (r *run) enqueueAsset(p, query string) {
	known, isAsset := r.assets[p]
	if isAsset && (known != "" || query == "") {
		return
	}
	r.assets[p] = query
	if r.fetched[p] && !r.stored[p] {
		delete(r.fetched, p)
		delete(r.seen, p)
		r.redirects = slices.DeleteFunc(r.redirects, func(d site.Redirect) bool { return d.From == p })
		r.skipped = slices.DeleteFunc(r.skipped, func(s site.Skipped) bool { return s.Address == p })
	}
	r.enqueue(p)
}

// fetchAsset copies the file a page loads at p: by its path alone and, when
// that fails, with the query it was linked with (#2915). Where it redirects is
// followed and the bytes are stored at p, since a page keeps its own link.
func (r *run) fetchAsset(ctx context.Context, p, query string) error {
	res, err := r.asset(ctx, &url.URL{Path: p})
	if err != nil && query != "" {
		res, err = r.asset(ctx, &url.URL{Path: p, RawQuery: query})
	}
	if err != nil {
		r.skip(p, err.Error())
		return nil //nolint:nilerr // a file that cannot be fetched is reported, not fatal
	}
	defer func() { _ = res.Body.Close() }()
	return r.store(p, res)
}

// asset is the 200 answer for a file a page loads, its redirects followed, each
// hop through the egress guard. An error's text is the reason the file is
// skipped, so it names no address: a redirect's often carries a token.
func (r *run) asset(ctx context.Context, ref *url.URL) (*http.Response, error) {
	target := r.root.ResolveReference(ref)
	for hop := range assetHops + 1 {
		res, err := r.get(ctx, target)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusOK && (hop == 0 || !isPage(res)) {
			return res, nil
		}
		_ = res.Body.Close()
		if target, err = nextHop(res); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("redirected more than %d times", assetHops)
}

// nextHop is where an answer that is not the file redirects.
func nextHop(res *http.Response) (*url.URL, error) {
	switch {
	case res.StatusCode == http.StatusOK:
		return nil, errors.New("redirected to a page")
	case !isRedirect(res):
		return nil, fmt.Errorf("answered %d", res.StatusCode)
	}
	target, err := res.Location()
	if err != nil {
		return nil, errors.New("redirected with no usable address")
	}
	if !isWeb(target) || target.User != nil {
		return nil, errors.New("redirected somewhere a copy cannot follow")
	}
	return target, nil
}

// get requests one address. Its error names no address (the client's names what
// the guard resolved).
func (r *run) get(ctx context.Context, target *url.URL) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), http.NoBody) // #nosec G107 -- through the egress guard
	if err != nil {
		return nil, errors.New("the address cannot be requested")
	}
	res, err := r.c.Client.Do(req) // #nosec G704 -- the client's transport is the egress guard's
	if err != nil {
		return nil, errors.New("the address did not answer, or is not one a copy may reach")
	}
	return res, nil
}

func isWeb(u *url.URL) bool { return u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") }

func isRedirect(res *http.Response) bool {
	return res.StatusCode >= http.StatusMultipleChoices && res.StatusCode < http.StatusBadRequest
}

func isPage(res *http.Response) bool {
	return strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/html")
}
