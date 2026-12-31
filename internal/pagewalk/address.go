package pagewalk

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// pathSep is the URL path separator.
const pathSep = "/"

// Target is where one page is requested from: the path and query joined
// to the connection's base URL, and the request body. An address writes
// all of it on every page, holding the parts it does not move, so the
// gateway applies a Target without knowing which kind produced it.
type Target struct {
	Path string
	// Ruled is Path as a persona's route rules read it, empty when that is
	// Path itself.
	Ruled string
	// RawQuery is sent as it is written: the query the caller wrote after
	// the path, or a next link's. Query is encoded and sent after it.
	RawQuery string
	Query    map[string]any
	Body     any
}

// Address is where a walk requests its next page from. A proxied
// connection's address is the path and query joined to base_url; the
// built-in util connection's fetch_url address is the url inside the
// request body, because that is the document being paged. The walk is
// one implementation over both; only the place the next page is written
// to differs. With paginate.in "body" it is a field of the request body.
type Address interface {
	// FollowURL moves the address to a next link. It refuses a link whose
	// scheme or host differs from the one the walk is pinned to.
	FollowURL(next string) error
	// Param reads a parameter of the address ("" when unset).
	Param(name string) string
	// SetParam sets a parameter of the address. value is a string, or a
	// json.Number for one that was a number where it was read.
	SetParam(name string, value any) error
	// Place is where the parameters are, as an error names it.
	Place() string
	// Target is the request the address currently points at.
	Target() Target
}

// AddressSpec is what NewAddress builds an Address from: the first page's
// request, the connection's base URL, whether the url in the body is the
// document walked (the util connection's fetch_url), where the paging
// parameter is (InBody, or the query for anything else), and the path rule
// a followed link must satisfy (the gateway's validatePath).
type AddressSpec struct {
	BaseURL      string
	Path         string
	Ruled        string
	RawQuery     string
	Query        map[string]any
	Body         any
	WalkBodyURL  bool
	In           string
	ValidatePath func(string) error
}

// NewAddress picks the address for a walk. With WalkBodyURL set and a
// body carrying a url string, the walk moves that url; everything else
// is addressed by path and query.
func NewAddress(spec AddressSpec) (Address, error) {
	if spec.In == InBody {
		return newBodyAddress(spec)
	}
	if spec.WalkBodyURL {
		if body, ok := BodyObject(spec.Body); ok {
			if raw, ok := body["url"].(string); ok {
				return newFetchAddress(spec, body, raw)
			}
		}
	}
	return newPathAddress(spec)
}

// pathAddress addresses a page by the path and query joined to the
// connection's base URL, the same join the gateway's buildURL performs.
type pathAddress struct {
	base         *url.URL
	path, ruled  string
	rawQuery     string
	query        map[string]any
	body         any
	validatePath func(string) error
}

func newPathAddress(spec AddressSpec) (*pathAddress, error) {
	base, err := url.Parse(spec.BaseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("apigateway: base_url %q must include scheme and host", spec.BaseURL)
	}
	validate := spec.ValidatePath
	if validate == nil {
		validate = func(string) error { return nil }
	}
	return &pathAddress{
		base: base, path: spec.Path, ruled: spec.Ruled, rawQuery: spec.RawQuery,
		query: cloneQuery(spec.Query), body: spec.Body, validatePath: validate,
	}, nil
}

// FollowURL pins the next link to the connection's host and re-derives
// the path relative to base_url, so the request the walk builds goes
// through the same buildURL join and validatePath checks as the first
// page, and the route policy sees the path it would see on a direct
// call. The path and the query are sent as the link has them. An "@" the
// link leaves readable is escaped: it is the same path, and validatePath
// refuses the readable one. The link's scheme is not compared: the page is
// requested through the connection's base_url whatever the link says, and an
// API behind a TLS-terminating proxy writes its links with the scheme it sees
// inside (#1543).
func (a *pathAddress) FollowURL(next string) error {
	u, err := pinnedNextURL(a.base, next, false)
	if err != nil {
		return err
	}
	link := pathtemplate.AddressOf(u)
	rel, err := pathUnderBase(pathtemplate.AddressOf(a.base).Path, link.Path)
	if err != nil {
		return err
	}
	rel = strings.ReplaceAll(rel, "@", "%40")
	if err := a.validatePath(rel); err != nil {
		return err
	}
	a.path, a.ruled = rel, pathtemplate.RuleForm(rel)
	a.rawQuery, a.query = link.Query, nil
	return nil
}

// Param implements Address: a parameter in either query.
func (a *pathAddress) Param(name string) string {
	v, ok := a.query[name]
	if !ok {
		v, ok = pathtemplate.QueryValues(a.rawQuery)[name]
	}
	if !ok {
		return ""
	}
	return pathtemplate.ScalarString(firstScalar(v))
}

// SetParam implements Address: a parameter is moved where it stands, and one
// that stands nowhere is added to the encoded query.
func (a *pathAddress) SetParam(name string, value any) error {
	if _, ok := pathtemplate.QueryValues(a.rawQuery)[name]; ok {
		a.rawQuery = pathtemplate.SetQuery(a.rawQuery, name, pathtemplate.ScalarString(value))
		return nil
	}
	if a.query == nil {
		a.query = map[string]any{}
	}
	a.query[name] = pathtemplate.ScalarString(value)
	return nil
}

// Place implements Address.
func (a *pathAddress) Place() string {
	if a.rawQuery != "" {
		return "the query"
	}
	return "query_params"
}

// Target implements Address; the body is the first page's, unchanged.
func (a *pathAddress) Target() Target {
	return Target{Path: a.path, Ruled: a.ruled, RawQuery: a.rawQuery, Query: a.query, Body: a.body}
}

// fetchAddress addresses a page by the url in a fetch_url body. The walk
// is pinned to the host of the url it started on; the util handler's
// own destination guard still runs on every page.
type fetchAddress struct {
	u     *url.URL
	first Target
	body  map[string]any
}

func newFetchAddress(spec AddressSpec, body map[string]any, raw string) (*fetchAddress, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, errors.New("apigateway: body.url must be an absolute URL to walk")
	}
	first := Target{Path: spec.Path, Ruled: spec.Ruled, RawQuery: spec.RawQuery, Query: spec.Query}
	return &fetchAddress{u: u, first: first, body: maps.Clone(body)}, nil
}

// FollowURL implements Address, pinned to the scheme and host of the
// first url: a fetched page is requested at the link itself, so a link
// that changes the scheme would change the wire.
func (a *fetchAddress) FollowURL(next string) error {
	u, err := pinnedNextURL(a.u, next, true)
	if err != nil {
		return err
	}
	a.u = u
	return nil
}

// Param implements Address over the url's query.
func (a *fetchAddress) Param(name string) string {
	return a.u.Query().Get(name)
}

// SetParam implements Address over the url's query, the rest of which is left
// as it is written.
func (a *fetchAddress) SetParam(name string, value any) error {
	a.u.RawQuery = pathtemplate.SetQuery(a.u.RawQuery, name, pathtemplate.ScalarString(value))
	return nil
}

// Place implements Address.
func (*fetchAddress) Place() string { return "the query of body.url" }

// Target implements Address; the path and query are the first page's,
// unchanged, and the body carries the moved url.
func (a *fetchAddress) Target() Target {
	a.body["url"] = a.u.String()
	at := a.first
	at.Body = a.body
	return at
}

// pinnedNextURL parses a next link and refuses one that would move the
// walk to another host, or, with matchScheme, to another scheme. The
// refusal names where the link pointed so the caller can see it without
// the walk having sent it anything. Userinfo is refused outright: a
// credential in a link the upstream chose is not one this connection
// holds.
func pinnedNextURL(pin *url.URL, next string, matchScheme bool) (*url.URL, error) {
	u, err := url.Parse(next)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("apigateway: next link is not an absolute URL: %q", next)
	}
	if u.User != nil {
		return nil, errors.New("apigateway: next link carries userinfo; refusing")
	}
	if !strings.EqualFold(u.Host, pin.Host) {
		return nil, fmt.Errorf("apigateway: next link points at %s://%s; the walk is pinned to %s", u.Scheme, u.Host, pin.Host)
	}
	if matchScheme && !strings.EqualFold(u.Scheme, pin.Scheme) {
		return nil, fmt.Errorf("apigateway: next link points at %s://%s; the walk is pinned to %s://%s", u.Scheme, u.Host, pin.Scheme, pin.Host)
	}
	return u, nil
}

// pathUnderBase returns the part of a next link's path below the
// connection's base path, so joining it back onto base_url reproduces
// the link. A link outside the base path is refused: the connection was
// registered for what lives under its base_url, and a route policy
// written against those paths must see them as written. The two are compared
// segment by segment, since a link may escape a character the base path
// writes readable.
func pathUnderBase(basePath, linkPath string) (string, error) {
	base := strings.TrimSuffix(basePath, pathSep)
	if base == "" {
		return linkPath, nil
	}
	want, have := strings.Split(base, pathSep), strings.Split(linkPath, pathSep)
	if len(have) < len(want) || !slices.EqualFunc(want, have[:len(want)], sameSegment) {
		return "", fmt.Errorf("apigateway: next link path %q is outside the connection's base path %q", linkPath, basePath)
	}
	return pathSep + strings.Join(have[len(want):], pathSep), nil
}

// sameSegment reports whether two path segments are the same one, however
// each is escaped.
func sameSegment(a, b string) bool {
	return a == b || pathtemplate.RuleForm(a) == pathtemplate.RuleForm(b)
}

func cloneQuery(q map[string]any) map[string]any {
	if q == nil {
		return nil
	}
	return maps.Clone(q)
}

// nextPage decides from a page's signal how the walk reaches the page
// after it, moves the address there, and returns the signal it acted on
// (nil when the walk is at its end). A next URL wins over a cursor, a
// cursor over page numbering, because each is more specific than the
// one below it about where the next page is. The one refusal is a cursor
// the walk has no way to send back: the caller named neither a
// cursor_param to carry it nor a page_param to number past it.
func nextPage(addr Address, p PaginateInput, sig *PaginationInfo, pageNo int) (*PaginationInfo, error) {
	switch {
	case sig != nil && sig.NextURL != "":
		return sig, addr.FollowURL(sig.NextURL)
	case sig != nil && sig.NextCursor != "" && p.CursorParam != "":
		if addr.Param(p.CursorParam) == sig.NextCursor {
			return nil, errCursorRepeats
		}
		return sig, addr.SetParam(p.CursorParam, sig.cursor())
	case p.PageParam != "":
		return advancePageParam(addr, p)
	case sig != nil && sig.NextCursor != "":
		return nil, fmt.Errorf("apigateway: page %d carries a cursor (%s) but paginate names no cursor_param to send it as", pageNo, sig.Source)
	}
	return nil, nil //nolint:nilnil // no signal and no page parameter: the walk is at its end
}

// advancePageParam steps the page parameter and reports the step as a
// signal, so a walk stopped at max_pages hands back the page number it
// would have requested next.
func advancePageParam(addr Address, p PaginateInput) (*PaginationInfo, error) {
	cur, err := strconv.Atoi(addr.Param(p.PageParam))
	if err != nil {
		return nil, fmt.Errorf("apigateway: paginate.page_param %q is not an integer on the request: %w", p.PageParam, err)
	}
	next := strconv.Itoa(cur + p.PageStep)
	return &PaginationInfo{HasMore: true, NextCursor: next, Source: sourcePageParam}, addr.SetParam(p.PageParam, json.Number(next))
}

// FinalCursor is the cursor or link that addressed the last page of a
// walk, for provenance. Empty on a one-page walk.
func FinalCursor(lead *PaginationInfo) string {
	if lead == nil {
		return ""
	}
	if lead.NextURL != "" {
		return lead.NextURL
	}
	return lead.NextCursor
}
