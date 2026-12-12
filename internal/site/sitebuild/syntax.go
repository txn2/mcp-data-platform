package sitebuild

import (
	"path"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

// Parseable reports whether a file of a release that holds a control file is
// one a publish parses when no entry reaches it (#3008): the TypeScript and
// JSX it never serves, and a .js or .mjs file in a folder an entry is
// compiled from. A .js file anywhere else (public/, or beside a root entry) is
// served as it is written, and is not parsed.
func (c *Config) Parseable(name string) bool {
	if c.Excluded(name) || IsProjectFile(name) || name == ControlFile {
		return false
	}
	ext := strings.ToLower(path.Ext(name))
	if slices.Contains(sourceExts, ext) {
		return true
	}
	if ext != extJS && ext != extMJS {
		return false
	}
	for _, dir := range c.sourceDirs() {
		if strings.HasPrefix(name, dir+"/") {
			return true
		}
	}
	return false
}

// sourceDirs are the folders entries are compiled from, the root aside.
func (c *Config) sourceDirs() []string {
	out := []string{}
	for _, e := range c.Entries {
		if dir := path.Dir(e); dir != "." && dir != "" {
			out = append(out, dir)
		}
	}
	return out
}

// CheckSyntax parses one file of the tree as its compile would read it,
// without bundling, type checking or writing anything, and says where it does
// not parse; nil for a file that does.
func CheckSyntax(name string, body []byte) []Message {
	loader, ok := loaders[strings.ToLower(path.Ext(name))]
	if !ok || loader == api.LoaderCSS || loader == api.LoaderJSON {
		return nil
	}
	res := api.Transform(string(body), api.TransformOptions{
		Loader: loader, Sourcefile: name, Target: api.ESNext, LogLevel: api.LogLevelSilent,
	})
	if len(res.Errors) == 0 {
		return nil
	}
	out := messages(res.Errors)
	for i := range out {
		if out[i].File == "" {
			out[i].File = name
		}
	}
	return out
}
