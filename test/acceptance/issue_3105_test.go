//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3105: saving an application part answers that the new
// version does not run until a release holds it, naming the version each
// environment runs, on manage_script and in the portal editor; a script
// outside an application is answered as before.
//
// Wire forms: manage_script takes command, name and source as strings,
// change_summary as a string and user_agreed as a boolean; manage_application
// takes command, application, environment and note as strings; the portal
// editor's PUT /api/v1/portal/scripts/{id}/source takes one JSON object whose
// source is a string.

// version3105 is the script's newest saved version.
func version3105(t *testing.T, c *client, name string) int {
	t.Helper()
	got := c.call("manage_script", map[string]any{"command": "get", "name": name})
	v, ok := got["version"].(float64)
	if !ok {
		t.Fatalf("get %s carried no version: %v", name, got)
	}
	return int(v)
}

// edit3105 is the part's source with a note that changes no behavior.
func edit3105(note string) string {
	return sqlEndpoint2709("SELECT count(*) AS n FROM invoices") + "# " + note + "\n" + draftMain(sample2696)
}

func TestIssue3105_APartSaveNamesWhatEachEnvironmentRuns(t *testing.T) {
	s := newSchemaApp2709(t)
	s.admin.application(map[string]any{"command": "add_environment", "application": s.name, "environment": "dev"})
	name := s.endpoint(t, "3105", "SELECT count(*) AS n FROM invoices")
	held := version3105(t, s.admin, name)
	s.admin.application(map[string]any{"command": "release", "application": s.name, "note": "the part"})
	s.admin.application(map[string]any{"command": "promote", "application": s.name, "environment": "dev"})

	saved := s.admin.saveEdit(map[string]any{"command": "update", "name": name, "source": edit3105("first edit")}, nil)
	message, _ := saved["message"].(string)
	want := fmt.Sprintf("dev runs version %d and prod runs version %d", held, held)
	if !strings.Contains(message, fmt.Sprintf("Saved as version %d, which is not running", held+1)) || !strings.Contains(message, want) {
		t.Errorf("an edit of a released part answered %q; want it not running and %q", message, want)
	}
	if strings.Contains(message, "what runs now") {
		t.Errorf("the part's save says the new version runs now: %q", message)
	}

	// A release holding the edit moves dev; the next save names it there.
	s.admin.application(map[string]any{"command": "release", "application": s.name, "note": "the edit"})
	saved = s.admin.saveEdit(map[string]any{"command": "update", "name": name, "source": edit3105("second edit")}, nil)
	message, _ = saved["message"].(string)
	want = fmt.Sprintf("dev runs version %d and prod runs version %d", held+1, held)
	if !strings.Contains(message, want) {
		t.Errorf("after a release holding version %d the save answered %q; want %q", held+1, message, want)
	}

	// The portal editor's save answers the same account.
	id := fmt.Sprint(s.admin.call("manage_script", map[string]any{"command": "get", "name": name})["id"])
	edit := s.admin.tested(map[string]any{"command": "update", "name": name, "source": edit3105("portal edit")}, nil)
	status, body := s.admin.rest(http.MethodPut, "/api/v1/portal/scripts/"+id+"/source", jsonBody(t, map[string]any{"source": edit["source"]}))
	if status != http.StatusOK {
		t.Fatalf("PUT portal script source: status %d: %v", status, body)
	}
	portal, _ := body["message"].(string)
	if !strings.Contains(portal, fmt.Sprintf("Saved as version %d, which is not running", held+3)) || !strings.Contains(portal, want) {
		t.Errorf("the portal editor answered %q; want version %d not running and %q", portal, held+3, want)
	}
}

func TestIssue3105_AScriptOutsideAnApplicationIsAnsweredAsBefore(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	name := "acceptance-3105-alone-" + unique1593()
	createScript1593(t, owner, name)
	out := owner.saveEdit(map[string]any{"command": "update", "name": name, "source": scriptSource1593 + "\n# edited by acceptance #3105\n"}, nil)
	if message, _ := out["message"].(string); !strings.Contains(message, "this version is what runs now") {
		t.Errorf("a script in no application answered %q", message)
	}
}
