//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3636: the top level of a library lists the files that are
// there, and not those of its folders. In the portal that is a file listed once,
// in its folder, and never a second time beside it.
//
// Wire forms: GET /api/v1/portal/resources/list, /{id}/place and GET
// /api/v1/resources take library, path, direct, q, scope and scope_id in the
// query; direct is true or left out. manage_resource takes its arguments as
// strings.

// library3636 is a library in the words of the portal and of the API.
type library3636 struct {
	name, query, api string
	args             map[string]any
}

func TestIssue3636_TheTopLevelOfALibraryListsNoFileOfItsFolders(t *testing.T) {
	c := connect(t)
	project := project2892(t, c, "Top level 3636 "+unique1579(), "")
	word := "top3636x" + unique1579()
	for _, lib := range []library3636{
		{"My Resources", "mine", "scope=user", map[string]any{}},
		{"Global", "global", "scope=global", map[string]any{"scope": "global"}},
		{"a persona", "persona:" + personaLibrary3191, "scope=persona&scope_id=" + personaLibrary3191, map[string]any{"scope": "persona", "scope_id": personaLibrary3191}},
		{"a project", "project:" + project, "scope=project&scope_id=" + project, map[string]any{"scope": "project", "scope_id": project}},
	} {
		t.Run(lib.name, func(t *testing.T) {
			ids := map[string]string{}
			for _, folder := range []string{"acc3636a", "acc3636a/b", "acc3636c"} {
				args := map[string]any{
					"action": "create", "path": folder, "filename": strings.ReplaceAll(folder, "/", "-") + "-" + word + ".txt",
					"display_name": word + " " + folder, "description": "For the top level of a library.", "content": folder, "content_type": "text/plain",
				}
				for k, v := range lib.args {
					args[k] = v
				}
				id := asString(c.call("manage_resource", args)["resource_id"])
				if id == "" {
					t.Fatalf("no file was made in %s", folder)
				}
				ids[folder] = id
				t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
			}
			list := files3349 + "/list?per_page=200&library=" + url.QueryEscape(lib.query)

			for _, top := range []string{list + "&direct=true", "/api/v1/resources?limit=200&direct=true&" + lib.api} {
				said := asJSON(c.got(top))
				for folder, id := range ids {
					if strings.Contains(said, id) {
						t.Errorf("%s lists the file of the folder %s", top, folder)
					}
				}
			}
			folders := asJSON(c.got(files3349 + "/folders?library=" + url.QueryEscape(lib.query))["items"])
			if !strings.Contains(folders, `"acc3636a"`) || !strings.Contains(folders, `"acc3636c"`) || strings.Contains(folders, `"acc3636a/b"`) {
				t.Errorf("the folders at the top level are %s", folders)
			}
			// The numbers are those of the files that are listed.
			top := c.got(list + "&direct=true")
			if n := number2588(top["total"]); n != len(asList(top["items"])) {
				t.Errorf("%d files are listed and the total is %d", len(asList(top["items"])), n)
			}

			// In its folder a file is there once, with that folder's files before and after it.
			if got := ids3349(t, c.got(list+"&direct=true&path=acc3636a")); got != ids["acc3636a"] {
				t.Errorf("the folder lists %q", got)
			}
			place := files3349 + "/" + ids["acc3636a"] + "/place?direct=true&library=" + url.QueryEscape(lib.query)
			if at := c.got(place + "&path=acc3636a"); number2588(at["position"]) != 1 || number2588(at["total"]) != 1 {
				t.Errorf("the file is at %s in its folder", asJSON(at))
			}
			if at := c.got(place); number2588(at["position"]) != 0 {
				t.Errorf("the file has the place %s at the top level", asJSON(at))
			}

			// A search from the top level finds files at every depth.
			if n := number2588(c.got(list + "&q=" + word)["total"]); n != 3 {
				t.Errorf("a search from the top level finds %d files instead of 3", n)
			}
			if every := asJSON(c.got("/api/v1/resources?limit=200&" + lib.api + "&q=" + word)); !strings.Contains(every, ids["acc3636a/b"]) {
				t.Errorf("without direct a file at any depth is listed: %s", every)
			}
		})
	}
}
