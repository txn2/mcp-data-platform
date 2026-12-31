package listquery

import (
	_ "embed"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// searches are what a search finds, and in which order (#3734). The lists in
// the database answer the same, and so does the portal for the rows it has read
// already: ui/src/lib/listSearch.test.ts reads this file too.
//
//go:embed testdata/searches.json
var searches []byte

// site is a thing that somebody owns, as an address and a name.
type site struct{ name, note, owner, person string }

var sites, ownerSearches = readSearches()

func readSearches() (things []site, found map[string][]string) {
	var in struct {
		Things []struct {
			Name   string `json:"name"`
			Note   string `json:"note"`
			Owner  string `json:"owner"`
			Person string `json:"person"`
		} `json:"things"`
		Searches map[string][]string `json:"searches"`
	}
	if err := json.Unmarshal(searches, &in); err != nil {
		panic(err)
	}
	for _, t := range in.Things {
		things = append(things, site{t.Name, t.Note, t.Owner, t.Person})
	}
	return things, in.Searches
}

var siteList = Memory[site]{
	Text:    func(s site) []string { return []string{s.name, s.note} },
	Owners:  func(s site) []Owner { return []Owner{{Address: s.owner, Name: s.person}} },
	Name:    func(s site) []string { return []string{s.name} },
	Sorts:   map[string]func(a, b site) int{"owner": func(a, b site) int { return strings.Compare(a.owner, b.owner) }},
	Default: func(a, b site) int { return strings.Compare(a.name, b.name) },
}

func siteNames(in []site) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, s.name)
	}
	return out
}

func TestAnOwnerIsFoundByNameOrTheAddressBeforeTheAt(t *testing.T) {
	for typed, want := range ownerSearches {
		got, counts := siteList.Of(sites, Request{Query: typed, Page: 1, PerPage: 50})
		assert.Equal(t, want, siteNames(got), typed)
		assert.Equal(t, len(want), counts.Total, typed)
	}
}

// A name that is only the address again, for somebody the directory has no
// name for, is compared as the address is.
func TestAnAddressInPlaceOfANameIsComparedAsOne(t *testing.T) {
	own := siteList
	own.Owners = func(s site) []Owner { return []Owner{{Address: s.owner, Name: s.owner}} }
	got, _ := own.Of(sites, Request{Query: "example.com", Page: 1, PerPage: 50})
	assert.Empty(t, got)
}

func TestTheBestMatchIsFirstOnlyWithoutAChosenOrder(t *testing.T) {
	ordered := func(req Request) []string {
		req.Page, req.PerPage = 1, 50
		got, _ := siteList.Of(sites, req)
		return siteNames(got)
	}
	assert.Equal(t, []string{"Zephyr examples", "Example", "Harbor", "The example shop"}, ordered(Request{Query: "example", Sort: "owner"}))
	assert.Equal(t, []string{"Atlas", "Example", "Harbor", "The example shop", "Zephyr examples"}, ordered(Request{}), "without words the order is the list's own")

	byTime := siteList
	byTime.Name = nil
	got, _ := byTime.Of(sites, Request{Query: "example", Page: 1, PerPage: 50})
	assert.Equal(t, []string{"Example", "Harbor", "The example shop", "Zephyr examples"}, siteNames(got), "a list that names no names keeps its order")

	second, counts := siteList.Of(sites, Request{Query: "example", Page: 2, PerPage: 1})
	assert.Equal(t, []string{"The example shop"}, siteNames(second), "a page is cut from the whole order")
	assert.Equal(t, 4, counts.Total)
}

// The groups a list is shown in stay together while words are typed, and the
// best match is first within each.
func TestTheBestMatchIsFirstWithinItsGroup(t *testing.T) {
	grouped := siteList
	grouped.Group = func(a, b site) int { return strings.Compare(a.owner, b.owner) }
	got, _ := grouped.Of(sites, Request{Query: "example", Page: 1, PerPage: 50})
	assert.Equal(t, groupedExamples, siteNames(got))
	got, _ = grouped.Of(sites, Request{Page: 1, PerPage: 50})
	assert.Equal(t, []string{"Zephyr examples", "Example", "Harbor", "Atlas", "The example shop"}, siteNames(got))
}

// groupedExamples are the sites a search for example finds, by owner.
var groupedExamples = []string{"Zephyr examples", "Example", "Harbor", "The example shop"}
