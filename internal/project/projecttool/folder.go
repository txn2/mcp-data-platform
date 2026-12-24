package projecttool

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/libscope"
)

// Folder is where a project's files go (#3567): the scope and scope_id
// manage_resource, an export and a site's mount take as they are, and how
// many files are there.
type Folder struct {
	Scope   string `json:"scope"`
	ScopeID string `json:"scope_id"`
	Files   int    `json:"files"`
}

// addFolder adds the project's Resources folder to an answer, for a caller get
// has already answered the project to; a deployment with no resource library
// has none.
func (t *Tool) addFolder(ctx context.Context, out *projectView) error {
	if t.CountFiles == nil {
		return nil
	}
	n, err := t.CountFiles(ctx, out.ID)
	if err != nil {
		return err
	}
	out.ResourcesFolder = &Folder{Scope: libscope.Project, ScopeID: out.ID, Files: n}
	return nil
}
