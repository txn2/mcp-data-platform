package foldermove

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// A folder moved by manage_resource action=move (#3570): folder names it with
// no filenames or references beside it, and scope, scope_id and path say where
// it goes.

// maxToolMoved is the most moved files a tool's answer lists.
const maxToolMoved = 50

// Call is the arguments of a move that names a folder.
type Call struct {
	// Folder is the folder to move: a path in the caller's own library, or
	// the folder's mcp:// address.
	Folder string
	// Scope, ScopeID and Path are where it goes: the library, its own when
	// Scope is empty, and the path it has there, its own when Path is empty.
	Scope, ScopeID, Path string
	DryRun               bool
	Confirm              string
}

// ToolMover carries a move out for a tool: the managed-resource writer.
type ToolMover interface {
	MoveFolderTo(ctx context.Context, req Request, sites SiteNames, claims resource.Claims) (*Answer, error)
}

// ToolAnswer is a move as a tool reports it.
type ToolAnswer struct {
	Action string `json:"action"`
	*Answer
	// MovedOmitted is how many moved files the list leaves out.
	MovedOmitted int    `json:"moved_omitted,omitempty"`
	Message      string `json:"message"`
}

// Run moves the folder call names.
func Run(ctx context.Context, mover any, call Call, sites SiteNames, claims resource.Claims) (*ToolAnswer, error) {
	m, ok := mover.(ToolMover)
	if !ok {
		return nil, resource.ErrFoldersUnsupported
	}
	req, err := call.request(claims)
	if err != nil {
		return nil, err
	}
	out, err := m.MoveFolderTo(ctx, req, sites, claims)
	if err != nil {
		return nil, err
	}
	answer := &ToolAnswer{Action: "move", Answer: out, Message: Summary(out)}
	if extra := len(out.Moved) - maxToolMoved; extra > 0 {
		answer.MovedOmitted, out.Moved = extra, out.Moved[:maxToolMoved]
	}
	return answer, nil
}

// request reads the two places a call names.
func (c Call) request(claims resource.Claims) (Request, error) {
	from, err := c.source(claims)
	if err != nil {
		return Request{}, err
	}
	to := Place{Library: from.Library, Path: strings.Trim(strings.TrimSpace(c.Path), "/")}
	if strings.TrimSpace(c.Scope) != "" || strings.TrimSpace(c.ScopeID) != "" {
		scope, id := resource.ResolveScopeFor(resource.Scope(strings.TrimSpace(c.Scope)), strings.TrimSpace(c.ScopeID), claims)
		to.Library = resource.ScopeFilter{Scope: scope, ScopeID: id}
	}
	if to.Path == "" {
		to.Path = from.Path
	}
	return Request{From: from, To: to, DryRun: c.DryRun, Confirm: strings.TrimSpace(c.Confirm)}, nil
}

// source is the folder to move.
func (c Call) source(claims resource.Claims) (Place, error) {
	folder := strings.TrimSpace(c.Folder)
	if !strings.Contains(folder, "://") {
		scope, id := resource.ResolveScopeFor("", "", claims)
		return Place{Library: resource.ScopeFilter{Scope: scope, ScopeID: id}, Path: strings.Trim(folder, "/")}, nil
	}
	parsed, err := resource.ParseURI(refscheme.StoredResourceScheme(), strings.TrimSuffix(folder, "/")+"/")
	if err != nil {
		return Place{}, fmt.Errorf("folder %q is neither a path in your own library nor an mcp:// folder address: %w", c.Folder, err)
	}
	return Place{Library: resource.ScopeFilter{Scope: parsed.Scope, ScopeID: parsed.ScopeID}, Path: strings.Trim(parsed.Path, "/")}, nil
}

// Summary says what a move did, or would do, in a few sentences.
func Summary(p *Answer) string {
	var b strings.Builder
	size := fmt.Sprintf("%d %s (%d bytes) in %d %s", p.Files, plural(p.Files, "file"), p.SizeBytes, p.Folders, plural(p.Folders, "folder"))
	if p.DryRun {
		fmt.Fprintf(&b, "Nothing was moved. The move carries %s.", size)
	} else {
		fmt.Fprintf(&b, "Moved %s. Each file keeps its id, versions and references, and its old address answers for whoever may read it now.", size)
	}
	if p.ConflictCount > 0 {
		_, _ = b.WriteString(" It would be refused: " + ConflictWords(p) + ".")
	}
	if p.Sites.any() {
		verb := "stopped"
		if p.DryRun {
			verb = "would stop"
		}
		fmt.Fprintf(&b, " Files of it %s being served by %s.", verb, siteList(p.Sites))
		if p.DryRun {
			_, _ = b.WriteString(" The move is refused until it passes this answer's confirm value.")
		}
	}
	fmt.Fprintf(&b, " Before the move, %s can open the files; after it, %s. A file shared with someone on its own stays shared with them.", p.ReadersNow, p.ReadersAfter)
	if p.Scope == resource.ScopeGlobal && p.ToScope != resource.ScopeGlobal {
		_, _ = b.WriteString(" Write grants on the folder end when it leaves Global.")
	}
	return b.String()
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
