package shareview

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/contentviewer"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// page.html is the page in the frame every page outside the portal has. The
// server draws the frame, and what a reader needs without a script: the name,
// who shared it, and the way to the content. The viewer bundle draws the rest
// in its place, with the portal's own parts.
//
//go:embed page.html
var pageHTML string

// embedded.html is the content alone, for a frame.
//
//go:embed embedded.html
var embeddedHTML string

var (
	wide  = pageframe.NewWide(pageHTML)
	alone = template.Must(pageframe.WithTheme(template.New("embedded")).Parse(embeddedHTML))
)

// view is what the templates are drawn with.
type view struct {
	*Page
	Data  template.JS
	Entry string
	Style template.CSS
	Site  string
	URL   string
}

// draw writes a page.
func draw(w io.Writer, site pageframe.Deployment, p *Page) error {
	data, err := wirejson.Marshal(p)
	if err != nil {
		return fmt.Errorf("encoding the page: %w", err)
	}
	v := view{
		Page: p, Entry: contentviewer.EntryURL(), Site: site.Name(),
		Data:  template.JS(data),               // #nosec G203 -- json.Marshal escapes <, > and &; inside <script type="application/json">
		Style: template.CSS(contentviewer.CSS), // #nosec G203 -- a build artifact embedded at compile time
	}
	if p.base != "" {
		v.URL = p.base + viewPrefix + p.token
	} else {
		p.Image = "" // a link preview needs a whole address
	}
	if p.Embedded {
		if err := alone.Execute(w, v); err != nil {
			return fmt.Errorf("drawing the content: %w", err)
		}
		return nil
	}
	return wide.Execute(w, pageframe.Page{Title: p.Name, Brand: siteBrand(site), Body: v})
}

// siteBrand is the brand in the header, which is never empty.
func siteBrand(site pageframe.Deployment) pageframe.Brand {
	b := site.Brand
	if b.Name == "" {
		b.Name = pageframe.DefaultName
	}
	return b
}

// Meta is the line under the name.
func (v view) Meta() string {
	parts := make([]string, 0, 3)
	if v.SharedBy != "" {
		parts = append(parts, "Shared by "+v.SharedBy)
	}
	if v.Item != nil && v.Item.Section != "" {
		parts = append(parts, "In "+v.Item.Section)
	}
	return strings.Join(parts, ", ")
}
