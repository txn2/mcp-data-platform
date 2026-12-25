package resource

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestProjectFolders (#2892): a project's folder is read by its team and
// written by Leads and Members, through the installed rule; with no rule
// installed only an administrator reaches it.
func TestProjectFolders(t *testing.T) {
	member := Claims{Email: "priya@example.com", Personas: []string{"strategist"}}
	viewer := Claims{Email: "victor@example.com", Personas: []string{"analyst"}}
	stranger := Claims{Email: "olive@example.com"}
	admin := Claims{Email: "admin@example.com", IsAdmin: true}

	InstallProjectFolderRule(nil)
	assert.False(t, CanWriteScope(member, ScopeProject, "prj_1"))
	assert.True(t, CanWriteScope(admin, ScopeProject, "prj_1"))

	InstallProjectFolderRule(func(address string, _ []string) (read, write []string) {
		switch address {
		case "priya@example.com":
			return []string{"prj_1"}, []string{"prj_1"}
		case "victor@example.com":
			return []string{"prj_1"}, nil
		}
		return nil, nil
	})
	t.Cleanup(func() { InstallProjectFolderRule(nil) })

	lib := ScopeFilter{Scope: ScopeProject, ScopeID: "prj_1"}
	assert.True(t, CanSeeLibrary(member, lib))
	assert.True(t, CanWriteScope(member, ScopeProject, "prj_1"))
	assert.True(t, CanSeeLibrary(viewer, lib), "a Viewer reads the folder")
	assert.False(t, CanWriteScope(viewer, ScopeProject, "prj_1"), "and writes nothing")
	assert.False(t, CanSeeLibrary(stranger, lib))
	assert.False(t, CanWriteScope(member, ScopeProject, ""))
	outside := member
	outside.NoGlobal = true
	assert.False(t, CanSeeLibrary(outside, lib), "a person of an external persona is on no team")
	assert.False(t, CanWriteScope(outside, ScopeProject, "prj_1"))
	assert.Contains(t, VisibleScopes(member), ScopeFilter{Scope: ScopeProject, ScopeID: "prj_1"})
	assert.True(t, CanReadResource(viewer, &Resource{Scope: ScopeProject, ScopeID: "prj_1"}))
	assert.False(t, CanReadResource(stranger, &Resource{Scope: ScopeProject, ScopeID: "prj_1"}))

	assert.NoError(t, ValidateScope(ScopeProject, "prj_1"))
	assert.Error(t, ValidateScope(ScopeProject, ""))
}

func TestProjectURI(t *testing.T) {
	uri := URIInLibrary("mcp", ScopeProject, "prj_1", "notes/a.md")
	assert.Equal(t, "mcp://project/prj_1/notes/a.md", uri)
	p, err := ParseURI("mcp", uri)
	assert.NoError(t, err)
	assert.Equal(t, ParsedURI{Scope: ScopeProject, ScopeID: "prj_1", Path: "notes/a.md"}, p)
	_, err = ParseURI("mcp", "mcp://project/prj_1")
	assert.Error(t, err)
}
