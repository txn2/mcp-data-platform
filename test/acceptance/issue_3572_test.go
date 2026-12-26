//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3572: an administrator sets the upload and extract limits
// in Admin > Settings > Resources. The portal upload, an upload link and a
// form refuse a file past the limit in force, and the first two name the
// setting; a saved
// limit applies on both replicas without a restart; an archive over the
// extract limits is refused until they are raised; clearing a value returns
// to the configuration file's; a value out of range is refused with the
// range; only an administrator reads or saves; an upload link keeps the size
// it was issued with; a save is audited with the old and new values.
//
// Wire forms: GET and PUT /api/v1/admin/settings/resources answer and take a
// JSON object whose limits are JSON numbers, a limit left out of a PUT
// keeping what is saved and 0 clearing it; the portal's upload and a form's
// submission are multipart/form-data; manage_resource takes size_bytes as a
// JSON number and its other arguments as strings; the PUT to an upload link
// carries the file as its raw body.

const (
	settings3572 = "/api/v1/admin/settings/resources"
	where3572    = "Admin > Settings > Resources"
	// config3572 is the dev stack's max_upload_bytes (dev/platform.yaml).
	config3572 = 250 << 20
	mib3572    = 1 << 20
)

// limits3572 are the fields the Resources section saves.
var limits3572 = []string{"zip_max_bytes", "max_upload_bytes", "extract_max_members", "extract_max_member_bytes", "extract_max_total_bytes"}

// save3572 saves values and returns the section as answered.
func save3572(t *testing.T, admin *client, values map[string]any) map[string]any {
	t.Helper()
	status, out := admin.rest(http.MethodPut, settings3572, jsonBody(t, values))
	if status != http.StatusOK {
		t.Fatalf("saving %v: %d %v", values, status, out)
	}
	return out
}

// restore3572 puts every limit back as it was found when the test ends.
func restore3572(t *testing.T, admin *client) {
	t.Helper()
	status, before := admin.rest(http.MethodGet, settings3572, nil)
	if status != http.StatusOK {
		t.Fatalf("reading the Resources settings: %d %v", status, before)
	}
	found := map[string]any{}
	for _, f := range limits3572 {
		found[f] = before[f]
	}
	t.Cleanup(func() {
		if st, out := admin.rest(http.MethodPut, settings3572, jsonBody(t, found)); st != http.StatusOK {
			t.Errorf("putting the limits back: %d %v", st, out)
		}
	})
}

// limit3572 is one limit of the section: its value in force and its source.
func limit3572(out map[string]any, field string) (value int, source string) {
	limits, _ := out["limits"].(map[string]any)
	l, _ := limits[field].(map[string]any)
	return asInt(l["value"]), asString(l["source"])
}

// upload3572 sends size bytes to one replica's upload route as the portal does.
func upload3572(t *testing.T, base string, size int) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	name := "upload-" + unique1579() + ".txt"
	for k, v := range map[string]string{
		"scope": "global", "path": "acceptance-3572", "display_name": "acceptance-3572 " + name, "description": "Acceptance #3572: the upload limit in force.",
	} {
		if err := w.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte("a"), size)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	h := bearer(devAPIKey())
	h.Set("Content-Type", w.FormDataContentType())
	got := endpointRequest(t, base, http.MethodPost, "/api/v1/resources", h, buf.String())
	var out map[string]any
	_ = json.Unmarshal([]byte(got.body), &out)
	return got.status, out
}

// link3572 asks one replica for an upload link of size bytes.
func link3572(t *testing.T, c *client, size int) (out map[string]any, refusal string) {
	t.Helper()
	res, text, err := c.callRaw("manage_resource", map[string]any{
		"action": "upload_link", "scope": "global", "path": "acceptance-3572", "filename": "link-" + unique1579() + ".bin",
		"content_type": "application/octet-stream", "size_bytes": size, "display_name": "Acceptance 3572 link",
		"description": "Acceptance #3572: a file sent through an upload link.",
	})
	if err != nil {
		t.Fatalf("upload_link: %v", err)
	}
	if res.IsError {
		return nil, text
	}
	_ = json.Unmarshal([]byte(text), &out)
	return out, ""
}

// form3572Source is a form taking one file of at most 15 MiB.
const form3572Source = `def form_spec(req):
    """A form that takes one recording."""
    return {
        "fields": [{"name": "recording", "type": "file", "label": "Recording", "max_bytes": 15728640}],
        "confirmation": "Thanks, we have it.",
    }

def form_submit(req, values):
    """Accepts every submission."""
    return None

def main():
    """Drafts the spec and an acceptance."""
    spec = form_spec({"query": {}, "caller": None})
    accepted = form_submit({"caller": None}, {"recording": []})
    platform.result({"fields": len(spec["fields"]), "accepted": accepted})
`

// form3572 saves and binds the form.
func form3572(t *testing.T, admin *client) string {
	t.Helper()
	form := endpointName("acc-3572-form")
	admin.saveScript(map[string]any{"command": "create", "name": form, "source": form3572Source}, nil)
	out := bindEndpoint(t, admin, form, "", map[string]any{
		"endpoint": form, "methods": []string{"GET", "POST"}, "connection": formsConn, "auth_mode": "public", "max_body_bytes": 20 * mib3572,
	})
	src, _ := out["form"].(map[string]any)
	t.Cleanup(func() {
		admin.rest(http.MethodDelete, "/api/v1/admin/webhooks/sources/"+fmt.Sprint(src["source"]), http.NoBody)
	})
	return form
}

// submit3572 sends a file of size bytes to the form on one replica.
func submit3572(t *testing.T, base, form string, size int) (int, string) {
	t.Helper()
	shown := showForm(t, base, form, "", nil)
	shown.waitToFill()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("form_token", shown.token); err != nil {
		t.Fatal(err)
	}
	part, err := w.CreateFormFile("recording", "session.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte{1}, size)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got := endpointRequest(t, base, http.MethodPost, "/endpoints/"+form, http.Header{"Content-Type": {w.FormDataContentType()}}, buf.String())
	return got.status, got.body
}

// named3572 fails unless a refusal gives the limit and the setting.
func named3572(t *testing.T, what, refusal, limit string) {
	t.Helper()
	// A JSON body may carry > as an escape.
	refusal = strings.ReplaceAll(refusal, `\u003e`, ">")
	if !strings.Contains(refusal, limit) || !strings.Contains(refusal, where3572) {
		t.Errorf("%s was refused with %q; it does not name both %s and %s", what, refusal, limit, where3572)
	}
}

// Criteria 1 and 2: at 10 MB a 12 MB file is refused in the portal, by upload
// link and by a form, each naming the setting; at 20 MB, saved on one
// replica, all three succeed on both without a restart.
func TestIssue3572_ASavedUploadLimitAppliesEverywhereAtOnce(t *testing.T) {
	a, b := connectReplicaPair(t)
	restore3572(t, a)
	form := form3572(t, a)
	const size = 12 * mib3572

	save3572(t, a, map[string]any{"max_upload_bytes": 10 * mib3572})
	for _, c := range []*client{a, b} {
		status, out := upload3572(t, c.base, size)
		if status != http.StatusBadRequest {
			t.Errorf("%s: a 12 MB upload under a 10 MB limit answered %d %v", c.base, status, out)
		}
		named3572(t, "the portal's upload", asString(out["error"]), "10 MB")
		_, refusal := link3572(t, c, size)
		named3572(t, "the upload link", refusal, "10 MB")
		status, body := submit3572(t, c.base, form, size)
		if status != http.StatusUnprocessableEntity {
			t.Errorf("%s: a form's 12 MB file under a 10 MB limit answered %d %s", c.base, status, body)
		}
		// Whoever fills in a form is told the limit, not where an
		// administrator changes it (#3534).
		if !strings.Contains(body, "10 MB") || strings.Contains(body, where3572) {
			t.Errorf("%s: the form's refusal is %s", c.base, body)
		}
		if _, me := c.rest(http.MethodGet, "/api/v1/portal/me", nil); asInt(me["max_upload_bytes"]) != 10*mib3572 {
			t.Errorf("%s: the upload dialog is told %v", c.base, me["max_upload_bytes"])
		}
	}

	save3572(t, a, map[string]any{"max_upload_bytes": 20 * mib3572})
	for _, c := range []*client{a, b} {
		status, out := upload3572(t, c.base, size)
		if status != http.StatusCreated {
			t.Errorf("%s: a 12 MB upload under a 20 MB limit answered %d %v", c.base, status, out)
		}
		delete3572(t, a, asString(out["id"]))
		link, refusal := link3572(t, c, size)
		if link == nil {
			t.Fatalf("%s: a 12 MB link under a 20 MB limit was refused: %s", c.base, refusal)
		}
		status, put := put2639(t, asString(link["upload_url"]), bytes.NewReader(make([]byte, size)), size)
		if status != http.StatusCreated {
			t.Errorf("%s: 12 MB sent to its link answered %d %v", c.base, status, put["_raw"])
		}
		dropReference3572(t, a, asString(put["reference"]))
		if status, body := submit3572(t, c.base, form, size); status != http.StatusOK {
			t.Errorf("%s: a form's 12 MB file under a 20 MB limit answered %d %s", c.base, status, body)
		}
	}
}

// delete3572 removes an uploaded file when the test ends.
func delete3572(t *testing.T, c *client, id string) {
	t.Helper()
	if id != "" {
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	}
}

// dropReference3572 removes a file named by reference when the test ends.
func dropReference3572(t *testing.T, c *client, ref string) {
	t.Helper()
	if ref != "" {
		t.Cleanup(func() {
			_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
		})
	}
}

// Criterion 3: an archive over each extract limit is refused naming the
// setting, and is extracted once the limit is raised.
func TestIssue3572_AnArchiveOverTheExtractLimitsWaitsForARaise(t *testing.T) {
	admin := connect(t)
	restore3572(t, admin)
	// 1.5 MB of numbered lines, which compresses well under the ratio guard.
	var lines strings.Builder
	for i := 0; lines.Len() < 3*mib3572/2; i++ {
		fmt.Fprintf(&lines, "row %d of the recording index\n", i*7919)
	}
	big := lines.String()
	archive := issue1879Store(t, admin, "limits-"+unique1579()+".zip", issue1879Zip(t,
		issue1879Entry{name: "a.txt", body: big}, issue1879Entry{name: "b.txt", body: big}, issue1879Entry{name: "c.txt", body: "c"}))
	folder := "acceptance-3572/extract-" + unique1579()
	cleanup3141(t, admin, folder)
	args := map[string]any{"action": "extract", "reference": archive, "path": folder}
	for field, v := range map[string]int{"extract_max_members": 2, "extract_max_member_bytes": mib3572, "extract_max_total_bytes": 2 * mib3572} {
		save3572(t, admin, map[string]any{field: v})
		res, text, err := admin.callRaw("manage_resource", args)
		if err != nil || res == nil || !res.IsError || !strings.Contains(text, where3572) {
			t.Errorf("an archive over %s answered %v %.400s", field, err, text)
		}
		save3572(t, admin, map[string]any{field: 0})
	}
	if out := extract3141(t, admin, args); len(asList2955(out["members"])) != 3 || strings.Count(asJSON(out), `"created":true`) != 3 {
		t.Errorf("the archive after the limits were raised: %v", out)
	}
}

// Criteria 4 and 5: a cleared value is the configuration file's, and the
// section says so; a value out of range is refused with the range; a value
// the PUT leaves out is kept.
func TestIssue3572_ClearingReturnsToTheConfigurationFile(t *testing.T) {
	admin := connect(t)
	restore3572(t, admin)
	out := save3572(t, admin, map[string]any{"max_upload_bytes": 20 * mib3572, "extract_max_members": 7})
	if v, src := limit3572(out, "max_upload_bytes"); v != 20*mib3572 || src != "settings" {
		t.Errorf("a saved limit is reported as %d from %s", v, src)
	}
	out = save3572(t, admin, map[string]any{"max_upload_bytes": 0})
	if v, src := limit3572(out, "max_upload_bytes"); v != config3572 || src != "config" {
		t.Errorf("a cleared limit is reported as %d from %s, want the file's %d", v, src, config3572)
	}
	if v, src := limit3572(out, "extract_max_members"); v != 7 || src != "settings" {
		t.Errorf("a limit the save left out became %d from %s", v, src)
	}
	out = save3572(t, admin, map[string]any{"extract_max_members": 0})
	if v, src := limit3572(out, "extract_max_members"); v != 100000 || src != "default" {
		t.Errorf("a limit set nowhere is reported as %d from %s", v, src)
	}
	for field, want := range map[string]string{
		"max_upload_bytes": "from 1 MB to 50 GB", "extract_max_member_bytes": "from 1 MB to 50 GB",
		"extract_max_total_bytes": "from 1 MB to 1 TB", "extract_max_members": "from 1 to 500,000",
	} {
		for _, v := range []any{-1, int64(1) << 50} {
			status, out := admin.rest(http.MethodPut, settings3572, jsonBody(t, map[string]any{field: v}))
			if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), want) {
				t.Errorf("%s %v answered %d %v, want the range %s", field, v, status, out, want)
			}
		}
	}
	if status, out := admin.rest(http.MethodPut, settings3572, strings.NewReader(`{"extract_max_ratio":100000}`)); status != http.StatusBadRequest {
		t.Errorf("the compression ratio is not settable, and a PUT of one answered %d %v", status, out)
	}
}

// Criterion 6: a person who is not an administrator neither reads nor saves.
func TestIssue3572_OnlyAnAdministratorReadsOrSaves(t *testing.T) {
	admin := connect(t)
	_, before := admin.rest(http.MethodGet, settings3572, nil)
	owner := connectAs(t, devOwnerAPIKey)
	for method, body := range map[string]io.Reader{http.MethodGet: nil, http.MethodPut: strings.NewReader(`{"max_upload_bytes":2097152}`)} {
		status, out := owner.rest(method, settings3572, body)
		if status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("a person who is not an administrator: %s answered %d %v", method, status, out)
		}
		if out["limits"] != nil {
			t.Errorf("%s told a person who is not an administrator the limits: %v", method, out)
		}
	}
	if _, after := admin.rest(http.MethodGet, settings3572, nil); asInt(after["max_upload_bytes"]) != asInt(before["max_upload_bytes"]) {
		t.Errorf("a refused save changed the limit to %v", after["max_upload_bytes"])
	}
}

// Criterion 7: a link issued under a higher limit keeps the size it was
// issued with.
func TestIssue3572_AnUploadLinkKeepsItsSize(t *testing.T) {
	admin := connect(t)
	restore3572(t, admin)
	save3572(t, admin, map[string]any{"max_upload_bytes": 5 * mib3572})
	link, refusal := link3572(t, admin, 4*mib3572)
	if link == nil {
		t.Fatalf("a 4 MB link under a 5 MB limit was refused: %s", refusal)
	}
	small, _ := link3572(t, admin, 2*mib3572)
	save3572(t, admin, map[string]any{"max_upload_bytes": 2 * mib3572})
	status, out := put2639(t, asString(link["upload_url"]), bytes.NewReader(make([]byte, 4*mib3572)), 4*mib3572)
	if status != http.StatusCreated {
		t.Errorf("4 MB sent to a 4 MB link after the limit fell to 2 MB answered %d %v", status, out["_raw"])
	}
	dropReference3572(t, admin, asString(out["reference"]))
	save3572(t, admin, map[string]any{"max_upload_bytes": 20 * mib3572})
	if status, out := put2639(t, asString(small["upload_url"]), bytes.NewReader(make([]byte, 3*mib3572)), 3*mib3572); status != http.StatusRequestEntityTooLarge {
		t.Errorf("3 MB sent to a 2 MB link after the limit rose answered %d %v", status, out["_raw"])
	}
}

// The threat model: a save is audited with the old and new values.
func TestIssue3572_ASaveIsAuditedWithOldAndNewValues(t *testing.T) {
	admin := connect(t)
	restore3572(t, admin)
	db := devDB(t)
	save3572(t, admin, map[string]any{"max_upload_bytes": 11 * mib3572})
	start := time.Now().UTC().Add(-time.Second)
	save3572(t, admin, map[string]any{"max_upload_bytes": 13 * mib3572})
	waitFor(t, "an audit row of the save", func() (bool, string) {
		var from, to string
		err := db.QueryRowContext(t.Context(), `SELECT parameters->'max_upload_bytes'->>'from', parameters->'max_upload_bytes'->>'to'
			FROM audit_logs WHERE tool_name = 'resource_settings_set' AND timestamp >= $1 ORDER BY timestamp DESC LIMIT 1`, start).Scan(&from, &to)
		if err != nil {
			return false, err.Error()
		}
		return from == fmt.Sprint(11*mib3572) && to == fmt.Sprint(13*mib3572), from + " to " + to
	})
}
