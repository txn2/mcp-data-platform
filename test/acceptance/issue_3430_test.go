//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Issue #3430: the list of scratch tables, and making one from a file.
//
// Wire forms: query strings, JSON objects of strings, and follow as false. No
// parameter admits a second form.

const tablesAPI = "/api/v1/tables"

// tableMade makes a table from a file of its own that stays at the version it
// was made from, and answers the file's reference and the id of the table.
func tableMade(t *testing.T, c *client, label string) (reference, id string) {
	t.Helper()
	stamp := unique1579()
	reference = file2131(t, c, stamp, label)
	id = asString(c.call("manage_table", map[string]any{
		"action": "register", "reference": reference, "connection": scratchResourceConnection,
		"table_name": "acc" + label + "_" + stamp, "follow": false,
	})["registration_id"])
	if id == "" {
		t.Fatal("manage_table register returned no registration_id")
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, tablesAPI+"/"+id, http.NoBody) })
	return reference, id
}

// TestIssue3430_ATableWhoseFileMovedOnNeedsAttention: it is found by the name
// of its file, and by its state after the file has a newer version.
func TestIssue3430_ATableWhoseFileMovedOnNeedsAttention(t *testing.T) {
	c := connect(t)
	reference, id := tableMade(t, c, "3430")
	stamp := asString(under(c.got(tablesAPI+"/"+id+"/detail"), "source", "name"))
	query := tablesAPI + "/list?q=" + url.QueryEscape(stamp)
	list := rows(t, c.got(query), "items")
	if len(list) != 1 || list[0]["id"] != id || list[0]["state"] != "pinned" || list[0]["may_change"] != true || list[0]["columns"] != float64(2) {
		t.Fatalf("the list by the name of the file: %v", list)
	}
	replace1577(t, c, reference, map[string]any{"content": "store_id,units\n1,10\n2,20\n3,30\n"})
	older := rows(t, c.got(query+"&f.state=older"), "items")
	if len(older) != 1 || older[0]["version"] != float64(1) || older[0]["newest_version"] != float64(2) {
		t.Errorf("after a new version of the file: %v", older)
	}
}

// TestIssue3430_ATableIsMadeFromAChosenFile: the file, the connection and the
// name are chosen before it is made.
func TestIssue3430_ATableIsMadeFromAChosenFile(t *testing.T) {
	c := connect(t)
	stamp := unique1579()
	fileID := strings.TrimPrefix(file2131(t, c, stamp, "3430m"), "mcp:resource:")
	files := rows(t, c.got(tablesAPI+"/files?q="+stamp), "items")
	if len(files) != 1 || files[0]["id"] != fileID || files[0]["reason"] != nil {
		t.Fatalf("the files to choose from: %v", files)
	}
	preview := c.got(tablesAPI + "/files/resource/" + fileID + "/preview")
	if records, _ := preview["records"].([]any); len(records) != 3 {
		t.Errorf("the first lines of the file: %v", preview)
	}
	place := named(rows(t, c.got(tablesAPI+"/connections"), "connections"), "name", scratchResourceConnection)
	if place == nil || place["reason"] != nil {
		t.Fatalf("the connection cannot be chosen: %v", place)
	}
	name := "acc3430m_" + stamp
	free := c.got(tablesAPI + "/name-available?connection=" + scratchResourceConnection + "&name=" + name)
	if free["available"] != true || !strings.Contains(asString(free["full_name"]), name) {
		t.Fatalf("the name: %v", free)
	}
	status, made := c.based(http.MethodPost, "/api/v1/resources/"+fileID+"/tables", "", map[string]any{"connection": scratchResourceConnection, "table_name": name})
	if !succeeded(status) {
		t.Fatalf("making the table: %d %v", status, made)
	}
	list := rows(t, c.got(tablesAPI+"/list?q="+name), "items")
	if len(list) != 1 {
		t.Fatalf("the new table in the list: %v", list)
	}
	id := asString(list[0]["id"])
	t.Cleanup(func() { c.rest(http.MethodDelete, tablesAPI+"/"+id, http.NoBody) })
	waitFor(t, "the table to be ready", func() (bool, string) {
		state := asString(c.got(tablesAPI + "/" + id + "/detail")["state"])
		return state == "ok" || state == "pinned", state
	})
}
