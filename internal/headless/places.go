package headless

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/headless/axe"
)

// placesScript finds what is on a page: a function of the selectors to mark.
//
//go:embed places.js
var placesScript string

const (
	// maxName and maxSelectorLen bound what is listed of one element.
	maxName        = 120
	maxSelectorLen = 500
)

// Place is an element of a page (#3385): what a person calls it, a selector
// that matches it, and where it is, in the page's CSS pixels from its top left
// corner. A field is named by its label, never by what it holds.
type Place struct {
	Name string `json:"name" example:"Menu"`
	Kind string `json:"kind,omitempty" enums:"button,link,field,heading,picture" example:"button"`
	// Selector is absent for the place of a problem, which is found by its own.
	Selector string `json:"selector,omitempty" example:"#open-menu"`
	X        int    `json:"x" example:"330"`
	Y        int    `json:"y" example:"8"`
	Width    int    `json:"width" example:"44"`
	Height   int    `json:"height" example:"40"`
}

// Places are the elements a person can see on a page.
type Places struct {
	Elements []Place `json:"elements"`
	// Total is how many there are; Elements has the first 300.
	Total int `json:"total" example:"24"`
	// Marked are the elements that accessibility problems name, by the
	// selector the problem has. One that cannot be found is left out.
	Marked map[string]Place `json:"marked"`
}

// readPlaces is what is on the page. A page it cannot be read from has none,
// and fails nothing: the picture is the capture.
func (rs *render) readPlaces(ctx context.Context, session string, found *Accessibility) *Places {
	ctx, cancel := context.WithTimeout(ctx, a11yTimeout)
	defer cancel()
	marked := []string{}
	if found != nil {
		for _, p := range found.Problems {
			marked = append(marked, p.Selectors...)
		}
	}
	list, err := json.Marshal(marked)
	if err != nil {
		return nil
	}
	world, err := rs.isolated(ctx, session)
	if err != nil {
		return nil
	}
	raw, err := rs.evaluateIn(ctx, session, world, fmt.Sprintf("(%s)(%s)", placesScript, list))
	if err != nil {
		return nil
	}
	return placesOf(raw)
}

// placesOf reads placesScript's answer, bounded: its text is the page's own.
func placesOf(raw string) *Places {
	got := Places{}
	if json.Unmarshal([]byte(raw), &got) != nil {
		return nil
	}
	out := &Places{Elements: []Place{}, Total: got.Total, Marked: map[string]Place{}}
	for _, p := range got.Elements {
		if p.Selector == "" || len(p.Selector) > maxSelectorLen || axe.Plain(p.Selector, maxSelectorLen) != p.Selector {
			continue
		}
		out.Elements = append(out.Elements, p.plain())
	}
	for s, p := range got.Marked {
		out.Marked[s] = p.plain()
	}
	return out
}

func (p Place) plain() Place {
	p.Name, p.Kind = axe.Plain(p.Name, maxName), axe.Plain(p.Kind, maxName)
	return p
}
