package appprepare

import (
	"context"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/schemaref"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// loading is one script of an application as prepare read it: its text
// without the schema's name, and the libraries it loads.
type loading struct {
	sc    *script.Script
	after string
	names int
	loads []scriptlib.Ref
}

// foundLibraries are the libraries that name a schema: the files to save, and
// for each loaded version the one that scripts load instead afterwards. there
// has only those whose prepared version is saved already.
type foundLibraries struct {
	files          []File
	there, planned map[scriptlib.Ref]int
}

// addScripts adds each script that names a schema or loads a library version
// that a prepared one replaces.
func (plan *Plan) addScripts(parts []*loading, libs foundLibraries) {
	for _, l := range parts {
		if l.names > 0 {
			plan.Counts.Scripts++
		}
		after := schemaref.WithLoads(l.after, libs.planned, l.loads)
		if after == l.sc.Source {
			continue
		}
		plan.Files = append(plan.Files, File{
			Kind: KindScript, ID: l.sc.ID, Name: l.sc.Name, Version: l.sc.Version, Names: l.names, Before: l.sc.Source, After: after,
			tested: schemaref.WithLoads(l.after, libs.there, l.loads), loads: l.loads,
		})
	}
}

// readLibraries finds each loaded library version that names a schema.
func (p *Preparer) readLibraries(ctx context.Context, plan *Plan, libs map[scriptlib.Ref]bool, names []string) (foundLibraries, error) {
	out := foundLibraries{there: map[scriptlib.Ref]int{}, planned: map[scriptlib.Ref]int{}}
	if p.Libraries == nil {
		return out, nil
	}
	refs := make([]scriptlib.Ref, 0, len(libs))
	for ref := range libs {
		refs = append(refs, ref)
	}
	slices.SortFunc(refs, compareRefs)
	for _, ref := range refs {
		source, err := p.Libraries.LibrarySource(ctx, ref.Name, ref.Version)
		if err != nil {
			continue // a load the script cannot make fails its own save; prepare names what it can read
		}
		after, n, _ := schemaref.Script(source, names)
		plan.addValues(KindLibrary, ref.Name, schemaref.Values(source, names))
		if n == 0 {
			continue
		}
		lib, err := p.Libraries.LibraryNamed(ctx, ref.Name)
		if err != nil {
			return out, fmt.Errorf("reading library %s: %w", ref.Name, err)
		}
		if lib == nil {
			continue // deleted since its source was read; its loads fail their own save
		}
		plan.Counts.Libraries++
		out.add(File{Kind: KindLibrary, ID: lib.ID, Name: ref.Name, Version: ref.Version, Names: n, Before: source, After: after}, lib)
	}
	return out, nil
}

// add adds f, a library's loaded version, beside lib, the newest there is.
func (l *foundLibraries) add(f File, lib *script.Script) {
	ref := scriptlib.Ref{Name: f.Name, Version: f.Version}
	if lib.Version > f.Version && lib.Source == f.After {
		// An earlier prepare saved it and stopped before the scripts.
		l.there[ref], l.planned[ref] = lib.Version, lib.Version
		return
	}
	if lib.Version == f.Version {
		l.planned[ref] = lib.Version + 1
	}
	l.files = append(l.files, f)
}

func compareRefs(x, y scriptlib.Ref) int {
	if x.Name != y.Name {
		if x.Name < y.Name {
			return -1
		}
		return 1
	}
	return x.Version - y.Version
}
