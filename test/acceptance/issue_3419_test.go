//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3419: the About part.
//
// Wire forms: a JSON object with strings and an array of strings. No
// parameter admits a second form.

// TestIssue3419_ATagIsMeasuredInCharacters, whatever it is written in, and what
// others use is counted.
func TestIssue3419_ATagIsMeasuredInCharacters(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, _ := c.automation("acc3419", regionReport, nil, nil)
	path := automationsAPI + "/" + id + "/metadata"
	tag := strings.Repeat("\u4fa1", 100)
	c.does(http.StatusOK, http.MethodPut, path, "", map[string]any{"tags": []string{tag, "sales"}})
	if status, _ := c.based(http.MethodPut, path, "", map[string]any{"tags": []string{tag + "\u4fa1"}}); status < 400 {
		t.Error("a tag of 101 characters was saved")
	}
	tags, _ := under(c.got(automationsAPI+"/list?q="), "filters", "tag").([]any)
	for _, one := range tags {
		if v := asMap(one); v["value"] == "sales" && v["count"] != float64(0) {
			return
		}
	}
	t.Errorf("the tags in use do not count \"sales\": %.300v", tags)
}
