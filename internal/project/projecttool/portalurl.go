package projecttool

import (
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// withPortalURLs sets portal_url on what a command answers (#3143): the
// project's address and, for each of its pages, the page's place inside the
// project, so an agent hands a person a link instead of composing the
// portal's routes itself. Nothing is set when the deployment names no public
// portal address.
func (t *Tool) withPortalURLs(projectID string, v any) any {
	if t.PortalBase == "" {
		return v
	}
	switch x := v.(type) {
	case *project.Project:
		x.PortalURL = knowledgepage.ProjectPortalURL(t.PortalBase, x.ID)
	case *project.View:
		x.PortalURL = knowledgepage.ProjectPortalURL(t.PortalBase, x.ID)
		t.pageURL(x.ID, x.Brief)
	case *project.Page:
		t.pageURL(projectID, x)
	case []project.Page:
		for i := range x {
			t.pageURL(projectID, &x[i])
		}
	}
	return v
}

// pageURL sets p's portal_url inside project projectID.
func (t *Tool) pageURL(projectID string, p *project.Page) {
	if p != nil {
		p.PortalURL = knowledgepage.PagePortalURL(t.PortalBase, projectID, p.ID)
	}
}

// addedPage is add_page's answer: the new page's id and where it is read.
func (t *Tool) addedPage(projectID, pageID string, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	out := map[string]any{"page_id": pageID}
	if u := knowledgepage.PagePortalURL(t.PortalBase, projectID, pageID); u != "" {
		out["portal_url"] = u
	}
	return out, nil
}
