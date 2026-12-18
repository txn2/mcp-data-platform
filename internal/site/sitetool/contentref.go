package sitetool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// ResourceSources reads one managed resource a publish's file names by
// content_ref (#3095), as the caller, within the per-file limit. A file the
// caller cannot read and a file that is not there are refused alike.
type ResourceSources interface {
	File(ctx context.Context, ref string) ([]byte, error)
}

// fileRef is a publish's file whose bytes are a managed resource's.
type fileRef struct {
	index int
	path  string
	ref   string
}

// namesContentRef reports whether a publish's files name a resource.
func namesContentRef(files []File) bool {
	for _, f := range files {
		if strings.TrimSpace(f.ContentRef) != "" {
			return true
		}
	}
	return false
}

// readRefs reads each resource refs names into the file it stands for. It
// runs only after the caller is known to be able to publish to the site.
func (t *Tool) readRefs(ctx context.Context, files []sitesvc.InputFile, refs []fileRef) error {
	if len(refs) == 0 {
		return nil
	}
	rs, ok := t.Sources.(ResourceSources)
	if !ok {
		return &sitesvc.RefusedError{Msg: "this deployment has no managed resources to publish from"}
	}
	for _, r := range refs {
		body, err := rs.File(ctx, r.ref)
		if err != nil {
			return &sitesvc.RefusedError{Msg: fmt.Sprintf("file %q: %s", r.path, err.Error())}
		}
		files[r.index].Body = body
	}
	return nil
}

// fromResources is the files a publish took from resources, by path.
func fromResources(refs []fileRef) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.path)
	}
	return out
}

// withServedFrom adds to a publish's answer the files it took from
// resources and the environment now serving them to everyone who can open
// it (#3095).
func withServedFrom(v any, paths []string, env string) any {
	if len(paths) == 0 {
		return v
	}
	out, ok := v.(map[string]any)
	if !ok {
		raw, err := json.Marshal(v)
		if err != nil || json.Unmarshal(raw, &out) != nil {
			return v
		}
	}
	out["from_resources"] = paths
	out["served_note"] = fmt.Sprintf("%s now serves %s to everyone who can open %s.", env, strings.Join(paths, ", "), env)
	return out
}

// CmdCheckPaths answers what each of a list of paths gets on an environment
// (#3150).
const CmdCheckPaths = "check_paths"

// checkPaths reads the paths given inline or in a text resource, one per
// line, and answers the service's check of them.
func (t *Tool) checkPaths(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	lines := in.Paths
	if ref := strings.TrimSpace(in.PathsRef); ref != "" {
		if len(lines) > 0 {
			return nil, &sitesvc.RefusedError{Msg: "check_paths takes paths or paths_ref, not both"}
		}
		rs, ok := t.Sources.(ResourceSources)
		if !ok {
			return nil, &sitesvc.RefusedError{Msg: "this deployment has no managed resources to read paths from"}
		}
		body, err := rs.File(ctx, ref)
		if err != nil {
			return nil, &sitesvc.RefusedError{Msg: fmt.Sprintf("paths_ref %q: %s", ref, err.Error())}
		}
		lines = []string{string(body)}
	}
	return t.Paths.Check(ctx, actor, in.Site, in.Environment, lines) //nolint:wrapcheck // the service's own refusal is what the caller reads
}
