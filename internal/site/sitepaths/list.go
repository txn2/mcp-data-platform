package sitepaths

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	// maxAddress bounds one address; a longer line is not one.
	maxAddress = 2048
	// batch is how many addresses are checked between two reports.
	batch = 100
)

// ListRequest is a list of addresses to check (#3386).
type ListRequest struct {
	Site, Environment string
	// Text is the list, one address on each line, or a sitemap.
	Text string
	// Similar answers a page with a similar name, "" for none; nil suggests
	// none.
	Similar func(address string) string
	// Progress is told how many of how many are checked.
	Progress func(done, total int)
}

// Checked is one address and what it leads to.
type Checked struct {
	Address string `json:"address" example:"https://www.example.org/opening-hours.php"`
	// Result is page, file, redirect, not_found, endpoint, offline, unreadable
	// or invalid.
	Result string `json:"result" enums:"page,file,redirect,not_found,endpoint,offline,unreadable,invalid" example:"not_found"`
	Status int    `json:"status,omitempty" example:"404"`
	// Target is where a redirect leads.
	Target      string `json:"target,omitempty" example:"/opening-hours"`
	ContentType string `json:"content_type,omitempty" example:"application/pdf"`
	// Similar is a page with a similar name, for an address that is not found.
	Similar string `json:"similar,omitempty" example:"/opening-hours"`
	// Folder is the folder of Resources that did not answer, for the people
	// who manage the site.
	Folder string `json:"folder,omitempty" example:"store photos"`
}

// List is what a list of addresses leads to.
type List struct {
	Environment string `json:"environment" example:"dev"`
	Release     int    `json:"release" example:"19"`
	// Status is the environment's, when it is not online; AsOnline is true
	// when the results are what visitors get once it is online again.
	Status   string `json:"status,omitempty" enums:"offline,redirect" example:"offline"`
	AsOnline bool   `json:"as_online,omitempty"`
	// Sitemap is whether the list was a sitemap, and Repeated how many lines
	// were there already.
	Sitemap  bool           `json:"sitemap,omitempty"`
	Repeated int            `json:"repeated" example:"1"`
	Counts   map[string]int `json:"counts"`
	Items    []Checked      `json:"items"`
}

var location = regexp.MustCompile(`(?is)<loc>\s*(?:<!\[CDATA\[)?\s*(.*?)\s*(?:\]\]>)?\s*</loc>`)

var entities = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'")

// Read is the addresses of a pasted list or a sitemap, each once, whether it
// was a sitemap, and how many were there already.
func Read(text string) (addresses []string, sitemap bool, repeated int) {
	var found []string
	if locations := location.FindAllStringSubmatch(text, -1); len(locations) > 0 {
		sitemap = true
		for _, m := range locations {
			found = append(found, entities.Replace(m[1]))
		}
	} else {
		found = Lines([]string{text})
	}
	seen := map[string]bool{}
	for _, a := range found {
		if a == "" || seen[a] {
			if a != "" {
				repeated++
			}
			continue
		}
		seen[a] = true
		addresses = append(addresses, a)
	}
	return addresses, sitemap, repeated
}

// Admit refuses a list that cannot be checked, and answers its addresses.
func (c *Checker) Admit(ctx context.Context, actor sitesvc.Actor, req ListRequest) (addresses []string, err error) {
	if c == nil || c.Router == nil {
		return nil, errNoRouter
	}
	addresses, _, _ = Read(req.Text)
	switch {
	case len(addresses) == 0:
		return nil, &sitesvc.RefusedError{Msg: "Paste at least one address."}
	case len(addresses) > MaxPaths:
		return nil, &sitesvc.RefusedError{Msg: fmt.Sprintf("The list has %d addresses. It can have at most %d.", len(addresses), MaxPaths)}
	}
	_, _, err = c.route(ctx, actor, req.Site, envOrDev(req.Environment))
	return addresses, err
}

// CheckList answers what each address of a list leads to. For the people who
// manage the site, an environment that is offline or sends its visitors away
// is checked as if it were online.
func (c *Checker) CheckList(ctx context.Context, actor sitesvc.Actor, req ListRequest) (*List, error) {
	addresses, err := c.Admit(ctx, actor, req)
	if err != nil {
		return nil, err
	}
	env := envOrDev(req.Environment)
	found, manages, err := c.route(ctx, actor, req.Site, env)
	if err != nil {
		return nil, err
	}
	route := *found
	out := &List{Environment: env, Release: route.Release.Number, Counts: map[string]int{}, Items: make([]Checked, 0, len(addresses))}
	_, out.Sitemap, out.Repeated = Read(req.Text)
	out.online(&route, manages)
	resolve, err := c.Router(ctx, &route)
	if err != nil {
		return nil, fmt.Errorf("reading %s's release: %w", env, err)
	}
	folder, err := c.folders(ctx, req.Site, manages)
	if err != nil {
		return nil, err
	}
	for at := 0; at < len(addresses); at += batch {
		part := addresses[at:min(at+batch, len(addresses))]
		answers, err := Answers(ctx, &route, resolve, part, manages)
		if err != nil {
			return nil, err
		}
		for _, a := range answers {
			out.add(checkedOf(a, req.Similar, folder))
		}
		if req.Progress != nil {
			req.Progress(at+len(part), len(addresses))
		}
	}
	return out, nil
}

// online says what the environment does with its visitors instead, and checks
// it as if it were online for the people who manage it.
func (l *List) online(route *site.Route, manages bool) {
	if s := route.Status.Status; s != "" && s != site.StatusOnline {
		l.Status, l.AsOnline = s, manages
		if manages {
			route.Status = site.EnvironmentStatus{}
		}
	}
}

func (l *List) add(c Checked) {
	l.Counts[c.Result]++
	l.Items = append(l.Items, c)
}

func checkedOf(a Answer, similar, folder func(string) string) Checked {
	out := Checked{Address: a.Path, Result: a.Result, Status: a.Status, Target: a.Target, ContentType: a.ContentType}
	if utf8.RuneCountInString(a.Path) > maxAddress {
		out.Result, out.Status, out.Target, out.ContentType = Invalid, 0, "", ""
		return out
	}
	p, ok := PathOf(a.Path)
	if !ok {
		return out
	}
	switch {
	case a.Result == Unreadable:
		out.Folder = folder(p)
	case a.Result == NotFound && a.Status == http.StatusNotFound && similar != nil:
		out.Similar = similar(p)
	}
	return out
}

// folders answers the folder of Resources that an address of the site is in,
// for the people who manage the site.
func (c *Checker) folders(ctx context.Context, ref string, manages bool) (func(string) string, error) {
	if !manages {
		return func(string) string { return "" }, nil
	}
	st, err := c.Sites.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	return func(p string) string {
		m, _, _ := site.MountFor(st.Media, p)
		return m.Folder
	}, nil
}
