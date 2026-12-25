//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3376: a variable is one row with a value for each environment, saved
// together, and says who reads it.
//
// Wire forms: GET .../variables/list takes no parameter; PUT .../variables/{name}/values
// takes values as an object of strings and new as a boolean, with If-Match; DELETE takes
// no body.

func TestIssue3376_AVariableIsOneRowOfValues(t *testing.T) {
	a := newEnvApp2709(t)
	base := "/api/v1/portal/applications/" + a.name + "/variables"
	named := func(out map[string]any, name string) map[string]any {
		for _, v := range rows(t, out, "variables") {
			if v["name"] == name {
				return v
			}
		}
		return nil
	}
	greeting := named(a.admin.got(base+"/list"), "GREETING")
	if len(rows(t, greeting, "values")) != 2 || len(rows(t, greeting, "read_by")) != 1 {
		t.Fatalf("the variable and who reads it: %v", greeting)
	}
	opened := asString(greeting["version"])
	status, out := a.admin.based(http.MethodPut, base+"/GREETING/values", opened, map[string]any{"values": map[string]string{"dev": "hi dev", "prod": "hi prod"}})
	if status != http.StatusOK || named(out, "GREETING")["version"] == opened {
		t.Fatalf("saving both values: %d %v", status, out)
	}
	if status, out := a.admin.based(http.MethodPut, base+"/GREETING/values", opened, map[string]any{"values": map[string]string{"dev": "late"}}); status != http.StatusConflict {
		t.Errorf("a save over it: %d %v", status, out)
	}
	if status, out := a.admin.rest(http.MethodPut, base+"/GREETING/values", jsonBody(t, map[string]any{"values": map[string]string{"dev": "x"}, "new": true})); status/100 != 4 {
		t.Errorf("a new variable with a name in use: %d %v", status, out)
	}
	status, out = a.admin.rest(http.MethodDelete, base+"/GREETING/values", http.NoBody)
	if status != http.StatusOK || named(out, "GREETING") != nil {
		t.Errorf("deleting it: %d %v", status, out)
	}
}
