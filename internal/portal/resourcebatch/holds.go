package resourcebatch

import "fmt"

// Holds counts the records still pointing at a managed resource
// (#1665): assets whose content references it, and prompts that attach it as
// reference material.
//
// Neither is a foreign key -- deleting the file leaves the row behind so the
// thing that depended on it reports the material as missing -- which is why the
// count has to be gathered and put to whoever is deleting, before the delete
// rather than after it.
//
// A knowledge page is deliberately not counted: the platform refuses an
// mcp:resource: citation on a shared page, because a resource is
// visibility-scoped, so no page can point at one.
//
// It is counts and not names because each of those records carries an audience
// of its own and the person deleting the file is not necessarily in any of
// them. The portal's used-by panel resolves those audiences and names what its
// reader may open; this is the part that can be said to anybody who can see the
// file.
type Holds struct {
	Assets  int `json:"assets"`
	Prompts int `json:"prompts"`
	// Scripts is the managed scripts that load the file as text (#2113).
	Scripts int `json:"scripts,omitempty"`
	// Sites is the sites serving the file from a mounted folder (#2591).
	Sites int `json:"sites,omitempty"`
	// More says a count was cut at the bound rather than being the whole of
	// what points at the file. It is reported rather than left implicit
	// because a short count read as a complete one is the mistake this answer
	// exists to prevent.
	More bool `json:"more,omitempty"`
}

// Any reports whether anything at all points at the file.
func (h Holds) Any() bool {
	return h.Assets > 0 || h.Prompts > 0 || h.Scripts > 0 || h.Sites > 0
}

// Describe renders the counts as the phrases a refusal lists, one per kind that
// has anything, in the order a reader cares about them: what serves the file to
// people, then what a procedure depends on.
func (h Holds) Describe() []string {
	var out []string
	for _, part := range []struct {
		n           int
		one, plural string
	}{
		{h.Assets, "1 asset references this file", "%d assets reference this file"},
		{h.Prompts, "1 prompt attaches this file", "%d prompts attach this file"},
		{h.Scripts, "1 managed script loads this file", "%d managed scripts load this file"},
		{h.Sites, "1 site serves this file from a mounted media folder", "%d sites serve this file from a mounted media folder"},
	} {
		switch {
		case part.n == 1:
			out = append(out, part.one)
		case part.n > 1:
			out = append(out, fmt.Sprintf(part.plural, part.n))
		}
	}
	return out
}
