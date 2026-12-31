package assettags

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Listed is a tag as Admin > Tags lists it (#3452).
type Listed struct {
	Tag
	// LooksLike is a tag more assets carry that this one is a variant of.
	LooksLike string `json:"looks_like,omitempty" example:"finance"`
}

// Listing is a page of them.
type Listing struct {
	Items []Listed `json:"items"`
	listquery.Counts
}

const yes = "yes"

func flagged(is func(Listed) bool) func(Listed) []string {
	return func(t Listed) []string {
		if is(t) {
			return []string{yes}
		}
		return nil
	}
}

func byName(a, b Listed) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Tag.Tag), strings.ToLower(b.Tag.Tag)), cmp.Compare(a.Tag.Tag, b.Tag.Tag))
}

// spelled is every way a tag is written.
func spelled(t Listed) []string {
	out := make([]string, len(t.Spellings))
	for i, s := range t.Spellings {
		out[i] = s.Tag
	}
	return out
}

var listing = listquery.Memory[Listed]{
	Text: spelled, Name: spelled,
	Filters: map[string]func(Listed) []string{
		"looks_like": flagged(func(t Listed) bool { return t.LooksLike != "" }),
		"many_ways":  flagged(func(t Listed) bool { return len(t.Spellings) > 1 }),
		"one_asset":  flagged(func(t Listed) bool { return t.Count == 1 }),
	},
	Sorts: map[string]func(a, b Listed) int{
		"name":       byName,
		"assets":     func(a, b Listed) int { return cmp.Compare(a.Count, b.Count) },
		"spellings":  func(a, b Listed) int { return cmp.Compare(len(a.Spellings), len(b.Spellings)) },
		"looks_like": func(a, b Listed) int { return cmp.Compare(strings.ToLower(a.LooksLike), strings.ToLower(b.LooksLike)) },
	},
	Default: func(a, b Listed) int { return cmp.Or(cmp.Compare(b.Count, a.Count), byName(a, b)) },
}

// digits keeps what tells q3 from q4: tags that differ by a number are
// different on purpose.
func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}

// first groups the tags that are compared: a variant starts with the same
// letter.
func first(s string) string {
	for _, r := range squash(strings.ToLower(s)) {
		return string(r)
	}
	return ""
}

// lookAlikes finds for each tag the most used tag that it is a variant of.
func lookAlikes(tags []Tag) []Listed {
	out := make([]Listed, len(tags))
	groups := map[string][]int{}
	for i, t := range tags {
		out[i].Tag = t
		groups[first(t.Tag)] = append(groups[first(t.Tag)], i)
	}
	for _, g := range groups {
		slices.SortFunc(g, func(a, b int) int { return listing.Default(out[a], out[b]) })
		for n, i := range g {
			for _, more := range g[:n] {
				if digits(tags[i].Tag) == digits(tags[more].Tag) && Close(tags[i].Tag, tags[more].Tag) {
					out[i].LooksLike = tags[more].Tag
					break
				}
			}
		}
	}
	return out
}

// listAll handles GET /api/v1/admin/tags/list.
//
// @Summary      List every tag with filters
// @Description  Every tag on an asset, compared without case (#3452): how many assets carry it, the ways it is written with how many use each, and looks_like, a tag more assets carry that is one or two letters away. q finds words anywhere in a tag.
// @Tags         Assets
// @Produce      json
// @Param        q             query  string  false  "Text to find anywhere in a tag"
// @Param        f.looks_like  query  string  false  "yes: tags that look like another"
// @Param        f.many_ways   query  string  false  "yes: tags written in more than one way"
// @Param        f.one_asset   query  string  false  "yes: tags on one asset"
// @Param        sort          query  string  false  "assets, name, spellings or looks_like; a leading minus turns it around"
// @Param        page          query  int     false  "Page, from 1"
// @Param        per_page      query  int     false  "Tags a page, at most 200 (default 50)"
// @Success      200  {object}  Listing
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tags/list [get]
func (a *admin) listAll(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, listing.Fields())
	if err != nil {
		if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
			httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
			return
		}
		httpjson.WriteError(w, http.StatusBadRequest, errBadBody)
		return
	}
	tags, err := a.cfg.Store.All(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errStore)
		return
	}
	var out Listing
	out.Items, out.Counts = listing.Of(lookAlikes(tags), req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// TagsRequest names tags.
type TagsRequest struct {
	Tags []string `json:"tags" example:"fin,Finance"`
}

// Together is how many assets several tags have.
type Together struct {
	Assets int `json:"assets" example:"41"`
}

func readTags(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var req TagsRequest
	if err := httpjson.DecodeBody(w, r, &req, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, errBadBody)
		return nil, false
	}
	out, err := Retag{Sources: req.Tags, Remove: true}.Normalize()
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return out.Sources, true
}

// together handles POST /api/v1/admin/tags/count.
//
// @Summary      Count the assets of several tags
// @Description  How many assets carry any of the tags, each asset counted once (#3452): what the tags have when they are put together.
// @Tags         Assets
// @Accept       json
// @Produce      json
// @Param        body  body  TagsRequest  true  "The tags"
// @Success      200  {object}  Together
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tags/count [post]
func (a *admin) together(w http.ResponseWriter, r *http.Request) {
	tags, ok := readTags(w, r)
	if !ok {
		return
	}
	n, err := a.cfg.Store.Together(r.Context(), tags)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errStore)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Together{Assets: n})
}

// remove handles POST /api/v1/admin/tags/remove.
//
// @Summary      Remove tags from every asset
// @Description  Takes the tags, in any spelling, off every asset, those in Trash included (#3452). undo.id gives each asset its tags back as it wrote them, for ten minutes. Recorded in the audit log.
// @Tags         Assets
// @Accept       json
// @Produce      json
// @Param        body  body  TagsRequest  true  "The tags"
// @Success      200  {object}  RetagResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tags/remove [post]
func (a *admin) remove(w http.ResponseWriter, r *http.Request) {
	tags, ok := readTags(w, r)
	if !ok {
		return
	}
	a.retag(w, r, ToolRemove, Retag{Sources: tags, Remove: true})
}
