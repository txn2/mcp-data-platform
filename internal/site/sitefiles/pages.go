package sitefiles

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	// maxTitle bounds the title of a page that is held.
	maxTitle = 200
	// notFoundFile is the page for an address that does not exist.
	notFoundFile = "404.html"
)

// titleOf is what a page calls itself, "" for a file that is no page.
func titleOf(name, text string) string {
	if !strings.EqualFold(path.Ext(name), htmlExt) {
		return ""
	}
	z := html.NewTokenizer(strings.NewReader(text))
	for inside := false; ; {
		switch kind := z.Next(); kind {
		case html.ErrorToken:
			return ""
		case html.StartTagToken:
			tag, _ := z.TagName()
			inside = atom.Lookup(tag) == atom.Title
			if atom.Lookup(tag) == atom.Body {
				return ""
			}
		case html.TextToken:
			if inside {
				words := []rune(strings.Join(strings.Fields(string(z.Text())), " "))
				return string(words[:min(len(words), maxTitle)])
			}
		}
	}
}

// Pages finds the pages of what an environment serves by their address or
// title, those that start with the words first (#3385, #3386, #3394).
func (s *Service) Pages(ctx context.Context, actor sitesvc.Actor, ref site.Ref, query string) (*Uses, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if utf8.RuneCountInString(query) > maxQuery {
		return nil, &listquery.RefusedError{Msg: fmt.Sprintf("q: up to %d characters", maxQuery)}
	}
	w, err := s.Sites.Working(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	g, err := s.graphOf(ctx, w)
	if err != nil {
		return nil, err
	}
	starting, others := g.named(w.Output, query)
	byAddress := func(a, b string) int { return nearer(addressOf(a), addressOf(b)) }
	slices.SortFunc(starting, byAddress)
	slices.SortFunc(others, byAddress)
	return firstOf(g, append(starting, others...)), nil
}

// named are the pages whose address or title has the words, those that start
// with them apart.
func (g *graph) named(files []site.File, query string) (starting, others []string) {
	for _, f := range files {
		if !strings.EqualFold(path.Ext(f.Path), htmlExt) || f.Path == notFoundFile {
			continue
		}
		address, title := strings.ToLower(addressOf(f.Path)), strings.ToLower(g.titles[f.Path])
		switch {
		case strings.HasPrefix(title, query) || strings.HasPrefix(address, slash+strings.TrimPrefix(query, slash)):
			starting = append(starting, f.Path)
		case strings.Contains(title, query) || strings.Contains(address, query):
			others = append(others, f.Path)
		}
	}
	return starting, others
}
