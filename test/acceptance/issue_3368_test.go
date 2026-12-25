//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3368: an import reports what it does while it runs, turns every
// schedule it adds off, and an export of an application with a site is a file.
//
// Wire forms: POST /api/v1/portal/applications/import takes bundle and map as JSON
// objects, with the header "Prefer: respond-async"; manage_application export takes
// application as a string.

// background3368 sends a long request as the pages do and waits for its end.
func background3368(t *testing.T, c *client, path string, body any) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.base+path, jsonBody(t, body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Prefer", "respond-async")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = res.Body.Close() }()
	var job map[string]any
	if err := json.NewDecoder(res.Body).Decode(&job); err != nil || res.StatusCode != http.StatusAccepted {
		t.Fatalf("POST %s: %d %v %v", path, res.StatusCode, job, err)
	}
	id := asString(job["id"])
	pollUntil(t, "the end of the job", 3*time.Minute, func() (bool, string) {
		job = c.got("/api/v1/portal/application-jobs/" + id)
		return job["status"] != "running", asJSON(job)
	})
	return job
}

func TestIssue3368_AnImportReportsItsEndAndIsItsStartersToRead(t *testing.T) {
	src := newSource2412(t)
	_, raw := src.export(t)
	second := startSecond2412(t)
	var bundle map[string]any
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	job := background3368(t, second.admin, "/api/v1/portal/applications/import", map[string]any{
		"bundle": bundle, "map": map[string]string{src.conn: second.conn, src.secret: src.secret},
	})
	answer := asMap(job["answer"])
	if job["status"] != "done" || number2588(answer["status"]) != http.StatusOK || asMap(answer["body"])["schedules_off"] == nil {
		t.Fatalf("the import's end: %s", asJSON(job))
	}
	analyst := connectAt(t, second.base, devAnalystKey)
	if status, out := analyst.rest(http.MethodGet, "/api/v1/portal/application-jobs/"+asString(job["id"]), http.NoBody); status != http.StatusNotFound {
		t.Errorf("another person reads the import: %d %v", status, out)
	}
}

func TestIssue3368_AnApplicationWithASiteIsExported(t *testing.T) {
	a := newEnvApp2709(t)
	a.admin.application(map[string]any{"command": "release", "application": a.name})
	// A release goes to the first environment (#2709); the last one, which an
	// export without a number takes, runs it once it is promoted.
	if ok, text := a.admin.callRaw2539("manage_application", map[string]any{"command": "export", "application": a.name}); ok || !strings.Contains(text, "promote one to it") {
		t.Errorf("exporting before prod runs a release: %v %s", ok, text)
	}
	a.admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	out := a.admin.application(map[string]any{"command": "export", "application": a.name})
	if asString(asMap(out["bundle"])["resource_id"]) == "" {
		t.Errorf("the export landed no file: %v", out)
	}
}

// TestIssue3368_AFormOfAnImportWaitsForAnApproval (#3584): an import approves
// nothing. A form in it for people who are not signed in answers them once an
// administrator read and approved the version that the import names.
func TestIssue3368_AFormOfAnImportWaitsForAnApproval(t *testing.T) {
	admin := connect(t)
	name := endpointName("acc-3368-form")
	// The save gate of the importing portal runs the tests of the code (#2476).
	source := formSource(formFields) + `
def test_main():
    """The draft's submission is accepted."""
    main()
    assert.eq(testing.outputs().result["accepted"], None)
    assert.eq(form_spec({"query": {}})["confirmation"], "Thanks, we have it.")
`
	bundle := map[string]any{
		"format": "mcp-data-platform.application", "format_version": 2, "application": map[string]any{"name": name}, "release": 1,
		"scripts": []map[string]any{{
			"name": name, "source": source, "version": 7,
			"handlers": map[string]any{"endpoints": []map[string]any{{
				"name": name, "methods": []string{"GET", "POST"}, "auth_mode": "public", "enabled": true, "form_connection": formsConn,
			}}},
		}},
		"names": map[string]any{"connections": []string{formsConn}},
	}
	out := admin.does(http.StatusOK, http.MethodPost, "/api/v1/portal/applications/import", "", map[string]any{"bundle": bundle, "map": map[string]string{formsConn: formsConn}})
	t.Cleanup(func() {
		_, _ = admin.rest(http.MethodDelete, "/api/v1/admin/webhooks/sources/form-"+name, http.NoBody)
		_, _ = admin.rest(http.MethodDelete, "/api/v1/portal/applications/"+name, http.NoBody)
	})
	waiting := rows(t, out, "forms_waiting")
	if len(waiting) != 1 || waiting[0]["script"] != name || waiting[0]["endpoint"] != name || waiting[0]["version"] != float64(1) || waiting[0]["approved_version"] != nil {
		t.Fatalf("the import names no form that waits: %v", out)
	}
	if got := endpointRequest(t, admin.base, http.MethodGet, "/endpoints/"+name, nil, ""); got.status != http.StatusNotFound || !strings.Contains(got.body, "approval") {
		t.Errorf("a form that nobody approved answers %d %s", got.status, got.body)
	}
	id := asString(waiting[0]["script_id"])
	if status, saved := admin.portalEndpointSet(id, map[string]any{"auth_mode": "public"}); !succeeded(status) || saved["approved_version"] != float64(1) {
		t.Fatalf("approving the imported version: %d %v", status, saved)
	}
	awaited(t, "the approved form answers people who are not signed in", func() bool {
		return endpointRequest(t, admin.base, http.MethodGet, "/endpoints/"+name, nil, "").status == http.StatusOK
	})
}
