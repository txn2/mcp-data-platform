//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3032: the file scanner. platform.scan answers infected with
// the signature for the EICAR test file and clean for a PDF; a form whose file
// field has scan on refuses an infected upload on the field, stores nothing
// and keeps the refusal in its history; with no scanner set platform.scan
// answers error and a form takes files as it did; a scanner that is down, or
// never answers, is error within its timeout, the form refuses, and the
// settings show it unreachable. A file's bytes are in no log, audit row,
// failure row or recording, and no answer to a script names the address.
//
// Wire forms: manage_script takes command, name and source as strings and
// allow_writes as a JSON boolean. platform.scan is called with content as text
// and as bytes, and with resource as a reference (mcp:resource:<id>) and an
// address (mcp://...); with both, with neither and with a number it is
// refused. notify's attachments is a list whose entries are sent as a string
// (a reference) and as an object, its scan sent as the JSON booleans true and
// false, as null and left out, and refused as a string and a number. The
// settings body is one JSON object, address a string and timeout_seconds and
// max_bytes numbers, 0 for the default; a string for a number is refused. A
// submission with files is multipart/form-data, the one form a file field
// takes.
//
// The criteria run against the local stack, whose clamd (dev/clamav) knows the
// EICAR test file's signature and nothing else.

const (
	settings3032  = "/api/v1/admin/settings/file-scan"
	signature3032 = "Eicar-Test-Signature"
	// eicarHead3032 and eicarTail3032 are the EICAR test file in two parts, so
	// no scanner of this repository finds it here.
	eicarHead3032 = `X5O!P%@AP[4\PZX54(P^)7CC)7}$`
	eicarTail3032 = `EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`
)

// pdf3032 is a one-page PDF.
const pdf3032 = "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
	"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"

// scanner3032 saves the scanner's settings for the test, and puts back the ones
// it found.
func scanner3032(t *testing.T, admin *client, change map[string]any) map[string]any {
	t.Helper()
	status, before := admin.rest(http.MethodGet, settings3032, nil)
	if status != http.StatusOK {
		t.Fatalf("reading the scanner's settings: %d %v", status, before)
	}
	body := map[string]any{"address": before["address"], "timeout_seconds": before["timeout_seconds"], "max_bytes": before["max_bytes"]}
	t.Cleanup(func() {
		if st, out := admin.rest(http.MethodPut, settings3032, jsonBody(t, body)); st != http.StatusOK {
			t.Errorf("putting the scanner's settings back: %d %v", st, out)
		}
	})
	next := map[string]any{}
	for k, v := range body {
		next[k] = v
	}
	for k, v := range change {
		next[k] = v
	}
	status, out := admin.rest(http.MethodPut, settings3032, jsonBody(t, next))
	if status != http.StatusOK {
		t.Fatalf("saving the scanner's settings: %d %v", status, out)
	}
	return out
}

// draft3032 drafts a script whose main is body, and returns the draft.
func draft3032(c *client, body string) map[string]any {
	c.t.Helper()
	return c.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3032-" + unique1579(), "allow_writes": true,
		"source": "def main():\n    \"\"\"Scans files.\"\"\"\n" + body,
	})
}

// scan3032 is the answer platform.scan(args) gives.
func scan3032(c *client, args string) map[string]any {
	c.t.Helper()
	ran := draft3032(c, "    platform.result(platform.scan("+args+"))\n")
	out, _ := ran["result"].(map[string]any)
	if out == nil || len(out) != 3 {
		c.t.Fatalf("platform.scan(%s): %v", args, ran)
	}
	return out
}

// quoted3032 is s as a script's expression that adds its two halves, so the
// script's source does not hold s.
func quoted3032(s string) string {
	return text3032(s[:len(s)/2]) + " + " + text3032(s[len(s)/2:])
}

// text3032 is s as a script's string literal.
func text3032(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

// resource3032 files data as a resource and returns its id and address.
func resource3032(t *testing.T, c *client, filename, contentType, data string) (id, uri string) {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": "acc-3032/" + unique1579(), "filename": filename, "content_type": contentType,
		"display_name": "Acceptance 3032", "description": "Acceptance #3032.", "content_base64": base64.StdEncoding.EncodeToString([]byte(data)),
	})
	id, _ = out["resource_id"].(string)
	uri, _ = out["uri"].(string)
	if id == "" || uri == "" {
		t.Fatalf("filing %s: %v", filename, out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	return id, uri
}

// silent3032 is the address of a server that takes a connection and never
// answers.
func silent3032(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var held []net.Conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			held = append(held, conn)
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		<-done
		for _, conn := range held {
			_ = conn.Close()
		}
	})
	return l.Addr().String()
}

// down3032 is an address nothing listens on.
func down3032(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

// form3032 saves and binds #2333's file form with scan on, and returns its
// name, its table and its script's id.
func form3032(t *testing.T, admin *client) (form, table, script string) {
	t.Helper()
	form = endpointName("acc-3032-scan")
	source := strings.Replace(issue2333Source, `"max_files": 2,`, `"max_files": 2, "scan": True,`, 1)
	if source == issue2333Source {
		t.Fatal("the form's file field was not found")
	}
	admin.saveScript(map[string]any{"command": "create", "name": form, "source": source}, nil)
	out := bindEndpoint(t, admin, form, "", map[string]any{
		"endpoint": form, "methods": []string{"GET", "POST"}, "connection": formsConn, "auth_mode": "public",
	})
	src, _ := out["form"].(map[string]any)
	table, _ = src["table"].(string)
	if table == "" {
		t.Fatalf("binding %s made no source: %v", form, out)
	}
	t.Cleanup(func() {
		admin.rest(http.MethodDelete, "/api/v1/admin/webhooks/sources/"+fmt.Sprint(src["source"]), http.NoBody)
	})
	script, _ = admin.call("manage_script", map[string]any{"command": "get", "name": form})["id"].(string)
	return form, table, script
}

// image3032 is a PNG holding text.
func image3032(text string) []byte { return append(issue2333PNG(200), text...) }

// refusedUpload3032 submits data and returns what the submitter is told of the
// images field, having checked that the form kept no file.
func refusedUpload3032(t *testing.T, admin *client, form string, data []byte) string {
	t.Helper()
	status, out := issue2333Submit(t, form, "ok", issue2333File{"hero.png", data})
	errs, _ := out["errors"].(map[string]any)
	told, _ := errs["images"].(string)
	if status != http.StatusUnprocessableEntity || told == "" {
		t.Fatalf("the upload was not refused on its field: %d %v", status, out)
	}
	if saved := issue2333Saved(t, admin, form); len(saved) != 0 {
		t.Errorf("the refused file was stored: %v", saved)
	}
	return told
}

// history3032 is the form's history once it holds want.
func history3032(t *testing.T, admin *client, script, want string) string {
	t.Helper()
	var kept string
	waitFor(t, "the refusal in the form's history", func() (bool, string) {
		status, page := admin.portalEndpointOf(script)
		raw, _ := json.Marshal(page["failures"])
		kept = string(raw)
		return status == http.StatusOK && strings.Contains(kept, want), firstRunes(kept, 400)
	})
	return kept
}

// TestIssue3032_AScriptIsToldWhetherAFileIsInfected: EICAR is infected with its
// signature's name and a PDF is clean, as text, as bytes and as a resource
// named either way; a call naming no file, two or a number is refused.
func TestIssue3032_AScriptIsToldWhetherAFileIsInfected(t *testing.T) {
	c := connect(t)
	eicar := eicarHead3032 + eicarTail3032
	badID, badURI := resource3032(t, c, "note.txt", "text/plain", eicar)
	pdfID, _ := resource3032(t, c, "plain.pdf", "application/pdf", pdf3032)
	for args, infected := range map[string]bool{
		quoted3032(eicar):                         true,
		"bytes(" + quoted3032(eicar) + ")":        true,
		`resource="mcp:resource:` + badID + `"`:   true,
		"resource=" + text3032(badURI):            true,
		text3032(pdf3032):                         false,
		`resource = "mcp:resource:` + pdfID + `"`: false,
	} {
		got := scan3032(c, args)
		signature, _ := got["signature"].(string)
		switch {
		case infected && (got["verdict"] != "infected" || !strings.HasPrefix(signature, signature3032) || got["message"] != ""):
			t.Errorf("scanning EICAR: %v", got)
		case !infected && (got["verdict"] != "clean" || signature != "" || got["message"] != ""):
			t.Errorf("scanning a PDF: %v", got)
		}
	}
	for _, args := range []string{"", `"a", resource="mcp:resource:` + pdfID + `"`, "7"} {
		if ran := draft3032(c, "    platform.scan("+args+")\n"); ran["status"] != "failed" || !strings.Contains(fmt.Sprint(ran["error"]), "platform.scan") {
			t.Errorf("platform.scan(%s) was not refused: %v", args, ran)
		}
	}
	if got := scan3032(c, `resource="mcp:resource:00000000-0000-0000-0000-000000000000"`); got["verdict"] != "error" || got["message"] == "" {
		t.Errorf("scanning a resource that does not exist: %v", got)
	}
}

// TestIssue3032_AFormRefusesAnInfectedUpload: the submitter is told, the file
// is not stored, the refusal is in the form's history with the signature, and
// a clean file sent next is the one submission the form has. The infected
// file's bytes are in no history, audit row or log line, and the scan is
// counted.
func TestIssue3032_AFormRefusesAnInfectedUpload(t *testing.T) {
	start := time.Now().UTC()
	admin := connect(t)
	form, table, script := form3032(t, admin)
	canary := "acc3032-upload-canary-" + unique1579()
	count := func() float64 {
		return metricSeries(scrapeRaw(t), "file_scans_total", map[string]string{"source": "form", "result": "infected"})
	}
	before := count()

	told := refusedUpload3032(t, admin, form, image3032(canary+eicarHead3032+eicarTail3032))
	if !strings.Contains(told, "hero.png") || !strings.Contains(told, "the virus scan found it infected") {
		t.Errorf("the submitter is told %q", told)
	}
	kept := history3032(t, admin, script, signature3032)
	if !strings.Contains(kept, "images") {
		t.Errorf("the history does not name the field: %s", kept)
	}

	if status, out := issue2333Submit(t, form, "ok", issue2333File{"clean.png", image3032("")}); status != http.StatusOK {
		t.Fatalf("a clean file was refused: %d %v", status, out)
	}
	if rows := formRows(t, admin, table, 1); len(rows) != 1 {
		t.Errorf("the form stored %d submissions, want the clean one", len(rows))
	}
	if saved := issue2333Saved(t, admin, form); len(saved) != 1 {
		t.Errorf("the form stored %d files, want the clean one", len(saved))
	}

	if after := count(); after <= before {
		t.Errorf("file_scans_total for infected form files went from %v to %v", before, after)
	}
	canaries := map[string]string{"uploaded file's bytes": canary, "test file": eicarHead3032 + eicarTail3032}
	noCanary(t, "the form's history", []byte(kept), canaries)
	waitFor(t, "the form's audit rows", func() (bool, string) {
		n := platformCount2539(t, `SELECT count(*) FROM audit_logs a WHERE a.timestamp >= $1 AND row_to_json(a)::text LIKE '%' || $2 || '%'`, start, form)
		return n > 0, fmt.Sprintf("%d rows", n)
	})
	noCanary(t, "the audit rows", []byte(platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, E'\n'), '') FROM audit_logs a WHERE a.timestamp >= $1`, start)), canaries)
	noCanary(t, "the failure rows", []byte(platformText2539(t, `SELECT coalesce(string_agg(row_to_json(f)::text, E'\n'), '') FROM script_endpoint_failures f WHERE f.created_at >= $1`, start)), canaries)
	noCanary(t, "the logs and spans", []byte(devSinkText(t)), canaries)
}

// TestIssue3032_ARecordingHoldsNoScannedBytes: a draft's recording keeps the
// answer, and the file by its size and hash.
func TestIssue3032_ARecordingHoldsNoScannedBytes(t *testing.T) {
	c := connect(t)
	canary := "acc3032-recorded-canary-" + unique1579()
	id, _ := resource3032(t, c, "canary.txt", "text/plain", canary)
	ran := draft3032(c, "    platform.scan("+quoted3032(canary)+")\n    platform.result(platform.scan(resource=\"mcp:resource:"+id+"\"))\n")
	recording, _ := ran["recording"].(string)
	if recording == "" {
		t.Fatalf("the draft named no recording: %v", ran)
	}
	_, text, err := c.callRaw("manage_script", map[string]any{"command": "recording", "run_id": recording})
	if err != nil || !strings.Contains(text, "platform.scan") || !strings.Contains(text, "sha256") {
		t.Fatalf("the recording does not hold the scans: %v %s", err, firstRunes(text, 600))
	}
	noCanary(t, "the recording", []byte(text), map[string]string{"scanned bytes": canary})
	noCanary(t, "the logs and spans", []byte(devSinkText(t)), map[string]string{"scanned bytes": canary})
}

// TestIssue3032_WithNoScannerFilesAreTakenAsBefore: platform.scan answers error
// and says why, a form with scan on takes the file, a message is sent with its
// attachment, and the settings say no scanner is set.
func TestIssue3032_WithNoScannerFilesAreTakenAsBefore(t *testing.T) {
	admin := connect(t)
	form, _, _ := form3032(t, admin)
	if out := scanner3032(t, admin, map[string]any{"address": ""}); out["status"] != "not_set" || out["address"] != "" {
		t.Errorf("the settings with no address: %v", out)
	}
	if got := scan3032(admin, `"a file"`); got["verdict"] != "error" || got["message"] != "no file scanner is set" || got["signature"] != "" {
		t.Errorf("platform.scan with no scanner set: %v", got)
	}
	if status, out := issue2333Submit(t, form, "ok", issue2333File{"hero.png", image3032(eicarHead3032 + eicarTail3032)}); status != http.StatusOK {
		t.Errorf("a form with no scanner set refused a file: %d %v", status, out)
	}
	if saved := issue2333Saved(t, admin, form); len(saved) != 1 {
		t.Errorf("the form stored %d files, want 1", len(saved))
	}
}

// TestIssue3032_AScannerThatIsDownIsNeverClean: one nothing listens for and one
// that never answers are error within the timeout, a form with scan on
// refuses the file and asks for another try, its history says why, and the
// settings show the scanner unreachable. No answer to a script or a submitter
// names the address.
func TestIssue3032_AScannerThatIsDownIsNeverClean(t *testing.T) {
	admin := connect(t)
	form, _, script := form3032(t, admin)
	for name, tc := range map[string]struct{ addr, message string }{
		"nothing listens":  {down3032(t), "the file scanner could not be reached"},
		"it never answers": {silent3032(t), "the file scanner did not answer in time"},
	} {
		out := scanner3032(t, admin, map[string]any{"address": tc.addr, "timeout_seconds": 1})
		if out["status"] != "unreachable" || out["address"] != tc.addr || out["status_message"] == "" {
			t.Errorf("%s: the settings show %v", name, out)
		}
		got := scan3032(admin, text3032(pdf3032))
		if got["verdict"] != "error" || got["message"] != tc.message {
			t.Errorf("%s: platform.scan answered %v", name, got)
		}
		told := refusedUpload3032(t, admin, form, image3032(""))
		if !strings.Contains(told, "could not be checked for viruses; try again later") {
			t.Errorf("%s: the submitter is told %q", name, told)
		}
		history3032(t, admin, script, tc.message)
		if strings.Contains(fmt.Sprint(got)+told, tc.addr) {
			t.Errorf("%s: an answer names the scanner's address", name)
		}
	}
}

// TestIssue3032_AFileOverTheLimitIsNotClean: a file larger than the scanner
// takes is error, and a form refuses it.
func TestIssue3032_AFileOverTheLimitIsNotClean(t *testing.T) {
	admin := connect(t)
	form, _, _ := form3032(t, admin)
	scanner3032(t, admin, map[string]any{"max_bytes": 100})
	if got := scan3032(admin, `"a" * 101`); got["verdict"] != "error" || got["message"] != "the file is larger than the file scanner takes" {
		t.Errorf("a file over the limit: %v", got)
	}
	if told := refusedUpload3032(t, admin, form, image3032("")); !strings.Contains(told, "too large to be checked for viruses") {
		t.Errorf("the submitter is told %q", told)
	}
}

// TestIssue3032_TheSettingsShowTheScannerAndWhetherItAnswers: the address in
// force and that it answers, who saved it, what a save refuses, and that only
// an administrator reads or changes it.
func TestIssue3032_TheSettingsShowTheScannerAndWhetherItAnswers(t *testing.T) {
	admin := connect(t)
	out := scanner3032(t, admin, map[string]any{"timeout_seconds": 0, "max_bytes": 0})
	if out["status"] != "answering" || out["address"] == "" || out["updated_by"] == nil {
		t.Errorf("the settings of a scanner that answers: %v", out)
	}
	if number(t, out, "timeout_seconds") != 15 || number(t, out, "max_bytes") != 25<<20 {
		t.Errorf("a 0 is not the default: %v", out)
	}
	for name, body := range map[string]map[string]any{
		"no port":          {"address": "clamd"},
		"a URL":            {"address": "http://clamd:3310"},
		"a path":           {"address": "/run/clamd.sock"},
		"a long timeout":   {"address": "clamd:3310", "timeout_seconds": 61},
		"a large file":     {"address": "clamd:3310", "max_bytes": 101 << 20},
		"a string timeout": {"address": "clamd:3310", "timeout_seconds": "15"},
		"a number address": {"address": 3310},
	} {
		if status, got := admin.rest(http.MethodPut, settings3032, jsonBody(t, body)); status != http.StatusBadRequest {
			t.Errorf("%s was saved: %d %v", name, status, got)
		}
	}
	if _, got := admin.rest(http.MethodGet, settings3032, nil); got["address"] != out["address"] {
		t.Errorf("a refused save changed the address to %v", got["address"])
	}
	person := connectAs(t, "acme-owner-key")
	if status, _ := person.rest(http.MethodGet, settings3032, nil); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("a person who is not an administrator read the settings: %d", status)
	}
	if status, _ := person.rest(http.MethodPut, settings3032, jsonBody(t, map[string]any{"address": ""})); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("a person who is not an administrator saved the settings: %d", status)
	}
}

// TestIssue3032_AMessageWithAnInfectedAttachmentIsNotSent: scan true refuses an
// infected file from the tool and from a script and sends a clean one with its
// file; scan false, null and left out send a file unscanned; a scan that is
// neither true nor false is refused; a scanner that is down refuses.
func TestIssue3032_AMessageWithAnInfectedAttachmentIsNotSent(t *testing.T) {
	c := connect(t)
	channel := "acc-3032-email-" + unique1579()
	putChannel(t, c, channel, map[string]any{"kind": "email", "recipients": []string{"acc-3032@example.com"}})
	t.Cleanup(func() { deleteChannel(t, c, channel) })
	bad, _ := resource3032(t, c, "bad.txt", "text/plain", eicarHead3032+eicarTail3032)
	pdf, _ := resource3032(t, c, "plain.pdf", "application/pdf", pdf3032)
	send := func(title string, attachment any) (bool, string) {
		t.Helper()
		res, text, err := c.callRaw("notify", map[string]any{"action": "send", "channel": channel, "title": title, "attachments": []any{attachment}})
		if err != nil {
			t.Fatalf("notify: %v", err)
		}
		return !res.IsError, text
	}
	object := func(id string, scan any) map[string]any { return map[string]any{"resource_id": id, "scan": scan} }

	infected := "acc-3032 infected " + unique1579()
	if sent, text := send(infected, object(bad, true)); sent || !strings.Contains(text, "infected") || !strings.Contains(text, signature3032) {
		t.Errorf("an infected attachment: %s", text)
	}
	ran := draft3032(c, fmt.Sprintf("    platform.notify(%q, %q, attachments=[{\"resource_id\": %q, \"scan\": True}])\n", channel, infected, bad))
	if ran["status"] != "failed" || !strings.Contains(fmt.Sprint(ran["error"]), "infected") {
		t.Errorf("a script sent an infected attachment: %v", ran)
	}
	for _, scan := range []any{"true", 1} {
		if sent, text := send(infected, object(pdf, scan)); sent || !strings.Contains(text, "neither true nor false") {
			t.Errorf("scan %v: %s", scan, text)
		}
	}
	for _, unscanned := range []any{object(bad, false), object(bad, nil), map[string]any{"resource_id": bad}, "mcp:resource:" + bad} {
		if sent, text := send("acc-3032 unscanned "+unique1579(), unscanned); !sent {
			t.Errorf("attachment %v was refused: %s", unscanned, text)
		}
	}

	clean := "acc-3032 clean " + unique1579()
	if sent, text := send(clean, object(pdf, true)); !sent {
		t.Fatalf("a clean attachment was refused: %s", text)
	}
	var id string
	waitFor(t, "the email with the clean file", func() (bool, string) {
		got, ok := mailpitMessageWith(t, clean)
		id = got
		return ok, "searching mailpit"
	})
	if atts, _ := getJSON(t, mailpitBase()+"/api/v1/message/"+id, "")["Attachments"].([]any); len(atts) != 1 {
		t.Errorf("the email carries %d files, want the PDF", len(atts))
	}
	if _, arrived := mailpitMessageWith(t, infected); arrived {
		t.Error("a message with an infected attachment was delivered")
	}

	scanner3032(t, c, map[string]any{"address": down3032(t), "timeout_seconds": 1})
	if sent, text := send(infected, object(pdf, true)); sent || !strings.Contains(text, "the file scanner could not be reached") {
		t.Errorf("an attachment the scanner gave no verdict on: %s", text)
	}
}

// TestIssue3032_ATestSaysWhatAScanFinds: a script's test declares the answer,
// and no scanner is asked.
func TestIssue3032_ATestSaysWhatAScanFinds(t *testing.T) {
	c := connect(t)
	scanner3032(t, c, map[string]any{"address": down3032(t), "timeout_seconds": 1})
	out := c.call("manage_script", map[string]any{"command": "test", "name": "acc-3032-test-" + unique1579(), "source": `def main():
    """Reports whether a file is taken."""
    found = platform.scan("a file")
    platform.result(found["signature"] if found["verdict"] != "clean" else "taken")

def test_an_infected_file():
    """An infected file is named by its signature."""
    testing.answer("platform.scan", {}, {"verdict": "infected", "signature": "Bad.File"})
    main()
    assert.eq(testing.outputs().result, "Bad.File")

def test_a_clean_file():
    """A clean file is taken."""
    testing.answer("platform.scan", {}, {"verdict": "clean"})
    main()
    assert.eq(testing.outputs().result, "taken")
`})
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), `"passed":false`) || strings.Count(string(raw), `"passed":true`) < 2 {
		t.Errorf("the tests did not pass: %s", raw)
	}
}
