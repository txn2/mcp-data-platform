package site

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/libscope"
)

// TestFoldersOf_AnEnvironmentsOwnFolderKeepsItsContent is #3162: an
// environment serves its own folder with its own pages-or-files setting, and
// the site's folder with the site's.
func TestFoldersOf_AnEnvironmentsOwnFolderKeepsItsContent(t *testing.T) {
	st := &Site{
		Media: []Mount{
			{Prefix: "/content/", Scope: libscope.Global, Folder: "news/live", Content: true},
			{Prefix: "/media/", Scope: libscope.Global, Folder: "images"},
		},
		Environments: []Environment{
			{Name: "dev", Media: []Mount{{Prefix: "/content/", Scope: libscope.Persona, ScopeID: "press", Folder: "news/raw"}}},
			{Name: "prod"},
		},
	}
	shared := EnvironmentFolder{Prefix: "/media/", Scope: libscope.Global, Folder: "images"}
	assert.Equal(t, []EnvironmentFolder{
		{Prefix: "/content/", Scope: libscope.Persona, ScopeID: "press", Folder: "news/raw", Own: true}, shared,
	}, st.FoldersOf("dev"))
	assert.Equal(t, []EnvironmentFolder{
		{Prefix: "/content/", Scope: libscope.Global, Folder: "news/live", Content: true}, shared,
	}, st.FoldersOf("prod"))
	assert.False(t, st.HasContent("dev"), "dev serves its records as files")
	assert.True(t, st.HasContent("prod"))
	assert.Equal(t, st.FoldersOf("prod"), st.FoldersOf("qa"), "an environment the site does not have serves the site's")
	assert.Equal(t, []EnvironmentFolder{}, (&Site{}).FoldersOf("dev"), "a list, never null")
}

func TestFolderChange_MountIsPagesOnlyWhenSaid(t *testing.T) {
	yes, no := true, false
	for content, want := range map[*bool]bool{nil: false, &no: false, &yes: true} {
		got := FolderChange{Prefix: "/content/", Scope: libscope.Global, Folder: "news", Content: content}.Mount()
		assert.Equal(t, Mount{Prefix: "/content/", Scope: libscope.Global, Folder: "news", Content: want}, got)
	}
}

func TestMount_Same(t *testing.T) {
	m := Mount{Prefix: "/content/", Scope: libscope.Global, Folder: "news", Content: true}
	stamped := m
	stamped.CreatedBy = "jane@example.com"
	assert.True(t, m.Same(stamped), "who made it does not change what is served")
	for name, change := range map[string]func(*Mount){
		"prefix": func(o *Mount) { o.Prefix = "/other/" }, "folder": func(o *Mount) { o.Folder = "old" },
		"library": func(o *Mount) { o.Scope, o.ScopeID = libscope.Persona, "press" }, "content": func(o *Mount) { o.Content = false },
	} {
		o := m
		change(&o)
		assert.False(t, m.Same(o), name)
	}
	assert.Equal(t, "pages", m.ServedAs())
	assert.Equal(t, "files", Mount{}.ServedAs())
}

// TestRulesOf is #3172: a publish says how many rules it has and which changed.
func TestRulesOf(t *testing.T) {
	kept, gone, added := Redirect{From: "/a", To: "/b", Status: 301}, Redirect{From: "/old", To: "/", Status: 301}, Redirect{From: "/new", To: "/n", Status: 302}
	before := HeaderRule{Path: "/*", Headers: []Header{{Name: "X-A", Value: "1"}}}
	after := HeaderRule{Path: "/*", Headers: []Header{{Name: "X-A", Value: "2"}}}

	got := RulesOf([]Redirect{kept, added}, []HeaderRule{after}, &Release{Redirects: []Redirect{kept, gone}, Headers: []HeaderRule{before}})
	assert.Equal(t, RuleChanges{
		Redirects: 2, RedirectsAdded: []Redirect{added}, RedirectsRemoved: []Redirect{gone},
		Headers: 1, HeadersAdded: []HeaderRule{after}, HeadersRemoved: []HeaderRule{before},
	}, got)

	first := RulesOf([]Redirect{kept}, nil, nil)
	assert.Equal(t, RuleChanges{
		Redirects: 1, RedirectsAdded: []Redirect{kept}, RedirectsRemoved: []Redirect{}, HeadersAdded: []HeaderRule{}, HeadersRemoved: []HeaderRule{},
	}, first, "a first release adds every rule, and an empty list is never null")
}
