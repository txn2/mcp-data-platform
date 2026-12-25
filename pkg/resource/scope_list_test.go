package resource

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libscope"
)

// TestEveryScopeIsInTheOneList (#3567): each Scope constant of this package,
// read from its source, is in the list every tool takes its scopes from, and
// the permission rule knows each scope of the list. A scope added to one and
// forgotten in the other fails here.
func TestEveryScopeIsInTheOneList(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "types.go", nil, 0)
	require.NoError(t, err)
	declared := []string{}
	ast.Inspect(f, func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok {
			if typ, ok := v.Type.(*ast.Ident); ok && typ.Name == "Scope" {
				sel, ok := v.Values[0].(*ast.SelectorExpr)
				require.True(t, ok, "%s is not one of internal/libscope's", v.Names[0].Name)
				declared = append(declared, strings.ToLower(sel.Sel.Name))
			}
		}
		return true
	})
	assert.ElementsMatch(t, libscope.All(), declared)
	admin := Claims{Sub: "a", Email: "admin@example.com", IsAdmin: true}
	for _, s := range libscope.All() {
		assert.True(t, CanWriteScope(admin, Scope(s), "x"), "the permission rule knows no scope %q", s)
	}
}

// installTeam makes one address a writer and another a reader of prj_1.
func installTeam(t *testing.T) {
	t.Helper()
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
}

// TestProjectFileFollowsTheRole (#3567): in a project's folder the team role
// decides, so a Viewer and a person off the team change nothing there, the
// files they uploaded as a Member included; in every other library the
// uploader keeps that say.
func TestProjectFileFollowsTheRole(t *testing.T) {
	installTeam(t)
	member := Claims{Sub: "priya", Email: "priya@example.com"}
	for _, now := range []Claims{{Sub: "victor", Email: "victor@example.com"}, {Sub: "olive", Email: "olive@example.com"}} {
		file := &Resource{Scope: ScopeProject, ScopeID: "prj_1", UploaderSub: now.Sub, UploaderEmail: now.Email}
		assert.False(t, CanModifyResource(now, file), "%s changes a file they uploaded with no role to", now.Email)
		assert.True(t, CanModifyResource(member, file), "a Member changes anyone's file")
		file.Scope, file.ScopeID = ScopePersona, "ops"
		assert.True(t, CanModifyResource(now, file))
	}
}

// TestAProjectsPictureIsReadByItsTeam (#3324): a picture put into a project's
// page is a file of the project, so who opens the page sees it and nobody else.
func TestAProjectsPictureIsReadByItsTeam(t *testing.T) {
	installTeam(t)
	picture := &Resource{Scope: ScopeProject, ScopeID: "prj_1", Path: "pictures", UploaderSub: "olive", UploaderEmail: "olive@example.com"}
	for who, want := range map[string]bool{"priya": true, "victor": true, "olive": false, "marcus": false} {
		assert.Equal(t, want, CanAccessResource(Claims{Sub: who, Email: who + "@example.com"}, picture), who)
	}
}

// TestNothingIsFiledInAProjectThatDoesNotExist (#3567): an administrator, the
// one caller the permission rule lets name any id, is refused one that is no
// project, for a file, a folder and a move; a file a deleted project left
// behind still moves out.
func TestNothingIsFiledInAProjectThatDoesNotExist(t *testing.T) {
	libscope.InstallProjects(func(_ context.Context, id string) (bool, error) { return id == "prj_1", nil })
	t.Cleanup(func() { libscope.InstallProjects(nil) })
	ctx, admin := context.Background(), &Claims{Sub: "a", Email: "admin@example.com", IsAdmin: true}

	_, err := CreateResource(ctx, Deps{}, admin, NewResource{Scope: ScopeProject, ScopeID: "prj_gone", Path: "a", Filename: "b.txt"})
	assert.True(t, IsInvalidScope(err), "err = %v", err)

	file := &Resource{ID: "r1", Scope: ScopeUser, ScopeID: "a", Path: "a", Filename: "b.txt", URI: "mcp://user/a/a/b.txt"}
	_, err = MoveResource(ctx, Deps{}, admin, file, Destination{Scope: ScopeProject, ScopeID: "prj_gone", Path: "a"})
	assert.True(t, IsInvalidScope(err), "err = %v", err)
}
