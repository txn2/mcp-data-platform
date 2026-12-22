//go:build integration

package acceptance

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3201: a stored file goes out as one part of a form or as the
// whole body of a call, byte for byte, without passing through the agent. It
// is opened as the caller, after the persona's routes, a script's write
// barrier and an approval have let the call through; it is sent as written;
// a call the platform makes again sends the version it sent the first time;
// and what every record keeps of it is its reference, version, size and
// SHA-256.
//
// The upstream is a server the test starts: the api-test fixture says nothing
// of a body's digest, and none of its routes asks to be called again. This one
// answers with none of what it was sent.
//
// Wire forms: api_invoke_endpoint's and api_export's body is sent as an object
// and as a string of JSON, and body_ref as a string in each reference form
// (mcp:resource:<id>, mcp://<uri>, mcp:asset:<id>); api_export's async as true
// and left out; the REST route's body_ref as a string and its body as an
// object; the admin API's max_file_mb as a number, a numeric string and left
// out.

const spec3201 = `
openapi: 3.0.3
info: {title: Signing, version: "1"}
paths:
  /envelopes:
    post:
      operationId: sendEnvelope
      summary: Send a document for signature
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties: {subject: {type: string}, signer: {type: string}, document: {type: string, format: binary}}
      responses: {"200": {description: ok}}
  /files/{name}:
    put:
      operationId: putFile
      summary: Store a file
      parameters: [{name: name, in: path, required: true, schema: {type: string}}]
      requestBody: {content: {application/octet-stream: {schema: {type: string, format: binary}}}}
      responses: {"200": {description: ok}}
`

const (
	purpose3201 = "Acceptance #3201: a signed contract sent to a partner."
	size3201    = 30 << 20
	name3201    = "Contract-2026.zip"
	type3201    = "application/zip"
	secret3201  = "hmac-key-3201"
	// unread3201 is what a caller is told of a file they cannot open.
	unread3201 = "there is no stored file you can read at that reference"
)

// upload3201 is one request as the upstream got it.
type upload3201 struct {
	call, contentType, sha, signature string
	length                            int64
	parts                             map[string]part3201
}

type part3201 struct{ filename, contentType, sha, text string }

// signing3201 is the upstream, a connection to it, and the search of every
// record for the words planted in the files.
type signing3201 struct {
	*letters3183
	conn    string
	uploads []upload3201
	// answer, when set, answers a request itself; it is called with the
	// request already read.
	answer func(w http.ResponseWriter, got upload3201)
}

func digest3201(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func read3201(r *http.Request) upload3201 {
	body, _ := io.ReadAll(r.Body)
	got := upload3201{
		call: r.Method + " " + r.URL.Path, contentType: r.Header.Get("Content-Type"), sha: digest3201(body),
		length: r.ContentLength, parts: map[string]part3201{},
	}
	if ts := r.Header.Get("X-Timestamp"); ts != "" {
		mac := hmac.New(sha256.New, []byte(secret3201))
		_, _ = mac.Write(append([]byte(ts+"."), body...))
		if r.Header.Get("X-Signature") == "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			got.signature = "good"
		}
	}
	media, params, _ := mime.ParseMediaType(got.contentType)
	if media != "multipart/form-data" {
		return got
	}
	for form := multipart.NewReader(bytes.NewReader(body), params["boundary"]); ; {
		p, err := form.NextPart()
		if err != nil {
			return got
		}
		data, _ := io.ReadAll(p)
		part := part3201{filename: p.FileName(), contentType: p.Header.Get("Content-Type"), sha: digest3201(data)}
		if len(data) < 1000 {
			part.text = string(data)
		}
		got.parts[p.FormName()] = part
	}
}

func (s *signing3201) receive(w http.ResponseWriter, r *http.Request) {
	got := read3201(r)
	s.mu.Lock()
	s.uploads = append(s.uploads, got)
	answer := s.answer
	s.mu.Unlock()
	if answer != nil {
		answer(w, got)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"accepted": true}`)
}

// got is what the upstream was sent as call, "METHOD /path".
func (s *signing3201) got(call string) []upload3201 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.uploads), func(u upload3201) bool { return u.call != call })
}

func (s *signing3201) answers(f func(w http.ResponseWriter, got upload3201)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = f
}

func newSigning3201(t *testing.T) *signing3201 {
	t.Helper()
	s := &signing3201{letters3183: &letters3183{
		t: t, admin: connect(t), since: time.Now().Add(-time.Second), marks: map[string]int64{}, words: map[string]string{},
	}}
	for _, f := range sinks3183() {
		if info, err := os.Stat(f); err == nil {
			s.marks[f] = info.Size()
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(s.receive))
	t.Cleanup(srv.Close)
	s.conn = handlerNonce("acc-3201")
	route := "/api/v1/admin/api-catalogs"
	if status := s.admin.restJSON(http.MethodPost, route, map[string]any{"id": s.conn, "name": s.conn, "display_name": "Acceptance 3201", "description": "Signing."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { s.admin.rest(http.MethodDelete, route+"/"+s.conn, http.NoBody) })
	if status := s.admin.restJSON(http.MethodPut, route+"/"+s.conn+"/specs/signing", map[string]any{"source_kind": "inline", "content": spec3201}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	if status := s.connection(s.conn, srv.URL, nil); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	return s
}

// connection registers name over base with more of its settings, and answers
// the status the save got.
func (s *signing3201) connection(name, base string, more map[string]any) int {
	s.t.Helper()
	cfg := fixtureConnectionConfig(name, s.conn)
	cfg["base_url"], cfg["call_timeout"] = base, "60s"
	status := s.admin.restJSON(http.MethodPut, connection3183(name), map[string]any{"config": with3183(cfg, more), "description": "Acceptance #3201"})
	s.t.Cleanup(func() { s.admin.rest(http.MethodDelete, connection3183(name), http.NoBody) })
	return status
}

// contract3201 is a file of size bytes that is not text, holding planted.
func contract3201(size int, planted string) []byte {
	data := bytes.Repeat([]byte{'P', 'K', 3, 4, 0, 255, 17}, size/7+1)[:size]
	copy(data[size/3:], planted)
	return data
}

// store uploads data to the library as c, and returns its id and address.
func (s *signing3201) store(c *client, data []byte) (id, uri string) {
	s.t.Helper()
	status, out := s.upload(c, http.MethodPost, "/api/v1/resources", fields1631(handlerNonce("acceptance-3201")), data)
	id, uri = asString(out["id"]), asString(out["uri"])
	if !succeeded(status) || id == "" {
		s.t.Fatalf("storing the file: HTTP %d %v", status, out)
	}
	s.t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	return id, uri
}

func (s *signing3201) upload(c *client, method, path string, fields map[string]string, data []byte) (int, map[string]any) {
	return send1631(s.t, c, method, path, func(w *multipart.Writer) error {
		for field, value := range fields {
			if err := w.WriteField(field, value); err != nil {
				return err
			}
		}
		part, err := filePart1631(w, name3201, type3201)
		if err != nil {
			return err
		}
		if _, err := part.Write(data); err != nil {
			return err
		}
		return w.Close()
	})
}

// form3201 is a contract sent for signature, its document the file at ref.
func (s *signing3201) form3201(subject, ref string) map[string]any {
	return map[string]any{
		"connection": s.conn, "operation_id": "sendEnvelope", "purpose": purpose3201,
		"body": map[string]any{"subject": subject, "signer": "lee@example.com", "document": map[string]any{"content_ref": ref}},
	}
}

// put3201 is the file at ref sent as the whole of a request to /files/<name>.
func (s *signing3201) put3201(name, ref string) map[string]any {
	return map[string]any{"connection": s.conn, "method": "PUT", "path": "/files/" + name, "purpose": purpose3201, "body_ref": ref}
}

// named holds what an answer or a record says of the one file sent to what is
// true of it.
func (s *signing3201) named(what string, sent any, part, id string, version, size int, sha string) {
	s.t.Helper()
	list, _ := sent.([]any)
	if len(list) != 1 {
		s.t.Errorf("%s names %v; want the one file sent", what, sent)
		return
	}
	got := asMap(list[0])
	if asString(got["part"]) != part || !strings.HasSuffix(asString(got["reference"]), ":"+id) || got["sha256"] != sha ||
		number(s.t, got, "version") != float64(version) || number(s.t, got, "size_bytes") != float64(size) {
		s.t.Errorf("%s names %v; want part %q, file %s, version %d, %d bytes, %s", what, got, part, id, version, size, sha)
	}
	if len(got) > 5 {
		s.t.Errorf("%s says more of the file than which it is: %v", what, got)
	}
}

// TestIssue3201_AStoredFileIsOnePartOfAFormOrTheWholeBody: a 30 MB resource
// reaches the upstream as one part beside two text fields and as a whole body,
// byte for byte with its length declared, from every surface a call is made
// through; and the audit row, the call record and the answer name the version
// sent, and no record anywhere holds a word of it.
func TestIssue3201_AStoredFileIsOnePartOfAFormOrTheWholeBody(t *testing.T) {
	s := newSigning3201(t)
	c := s.admin
	secret, _ := secret2051(t, c, nil, s.conn)
	data := contract3201(size3201, s.word("the file")+" {{secret:"+secret+"}} mcp:resource:none ")
	sha := digest3201(data)
	id, uri := s.store(c, data)
	ref := "mcp:resource:" + id

	subject := s.word("subject")
	object := s.form3201(subject, ref)
	text := with3183(object, map[string]any{"body": asJSONString(t, object["body"])})
	exported := with3183(object, map[string]any{"name": "acc-3201.json"})
	exportedText := with3183(text, map[string]any{"name": "acc-3201-text.json"})
	calls := 0
	for what, call := range map[string]struct {
		tool string
		args map[string]any
	}{
		"object body": {"api_invoke_endpoint", object}, "string body": {"api_invoke_endpoint", text},
		"export, object body": {"api_export", exported}, "export, string body": {"api_export", exportedText},
	} {
		s.named(what, c.call(call.tool, call.args)["files_sent"], "document", id, 1, size3201, sha)
		calls++
	}
	forms := s.got("POST /envelopes")
	if len(forms) != calls {
		t.Fatalf("the upstream got %d forms, want %d", len(forms), calls)
	}
	for _, got := range forms {
		doc := got.parts["document"]
		if doc.sha != sha || doc.filename != name3201 || doc.contentType != type3201 {
			t.Errorf("the document arrived as %+v, want %q, %s, %s", doc, name3201, type3201, sha)
		}
		if got.parts["subject"].text != subject || got.parts["signer"].text != "lee@example.com" || got.length < size3201 {
			t.Errorf("the form arrived as %+v, %d bytes long", got.parts, got.length)
		}
	}

	asset := with3183(s.put3201("exported.zip", ref), map[string]any{"name": "acc-3201-put.json", "async": true, "idempotency_key": handlerNonce("acc-3201")})
	c.call("api_export", asset)
	waitFor(t, "the export in the background", func() (bool, string) {
		res, text, err := c.callRaw("api_export", maps.Clone(asset))
		return err == nil && !res.IsError && strings.Contains(text, "asset_id"), text
	})
	s.named("body_ref", c.call("api_invoke_endpoint", s.put3201("contract.zip", ref))["files_sent"], "", id, 1, size3201, sha)
	c.call("api_invoke_endpoint", s.put3201("address.zip", uri))
	for what, args := range map[string]map[string]any{
		"REST, whole body": s.put3201("rest.zip", ref), "REST, one part": with3183(object, map[string]any{"operation_id": nil, "method": "POST", "path": "/envelopes"}),
	} {
		status, out := c.rest(http.MethodPost, "/api/v1/gateway/"+s.conn+"/invoke", jsonBody(t, with3183(args, map[string]any{"connection": nil, "purpose": nil})))
		if status != http.StatusOK || len(listOf(out, "files_sent")) != 1 {
			t.Errorf("%s: %d %v", what, status, out)
		}
	}
	for _, name := range []string{"contract.zip", "address.zip", "rest.zip", "exported.zip"} {
		got := s.got("PUT /files/" + name)
		if len(got) != 1 || got[0].sha != sha || got[0].length != size3201 || got[0].contentType != type3201 {
			t.Errorf("%s arrived as %+v, want %d bytes of %s, %s", name, got, size3201, type3201, sha)
		}
	}

	recorded := 0
	for _, row := range s.audited(s.conn, calls+5) {
		sent := asMap(asMap(row["parameters"])["result"])["files_sent"]
		if sent == nil {
			continue // starting and reading back the background export sends nothing
		}
		part := ""
		if strings.Contains(asJSON(row["parameters"]), "content_ref") {
			part = "document"
		}
		s.named("an audit row of "+asString(row["tool_name"]), sent, part, id, 1, size3201, sha)
		recorded++
	}
	if recorded < calls+4 {
		t.Errorf("%d audit rows name the file; want %d", recorded, calls+4)
	}
	recorded = 0
	for _, r := range c.list("/api/v1/admin/calls?per_page=50&connection=" + s.conn) {
		rec := asMap(r)
		if rec["files_sent"] == nil {
			continue
		}
		part := ""
		if rec["method"] == http.MethodPost || rec["operation_id"] == "sendEnvelope" {
			part = "document"
		}
		s.named("a call's record", rec["files_sent"], part, id, 1, size3201, sha)
		status, page := c.rest(http.MethodGet, "/api/v1/admin/calls/"+asString(rec["id"]), http.NoBody)
		if status != http.StatusOK || asJSON(page["files_sent"]) != asJSON(rec["files_sent"]) {
			t.Errorf("the call's page (%d) says it sent %v", status, page["files_sent"])
		}
		recorded++
	}
	if recorded < calls+4 {
		t.Errorf("%d call records name the file; want %d", recorded, calls+4)
	}
	if found := s.database(); !slices.Contains(found["audit_logs"], "subject") {
		t.Errorf("the search of audit_logs does not find the form's own field, so it proves nothing: %v", found["audit_logs"])
	}
	s.heldNowhere("subject")
}

// TestIssue3201_AnAssetIsSentAsItsOwnerReadsIt: a saved asset goes out as a
// part, under the name and type a person downloads it by.
func TestIssue3201_AnAssetIsSentAsItsOwnerReadsIt(t *testing.T) {
	s := newSigning3201(t)
	owner := connectAs(t, devOwnerAPIKey)
	content := "region,total\nnorth,12\n" + handlerNonce("acc-3201")
	saved := owner.call("save_asset", map[string]any{"name": "Totals by region", "content": content, "content_type": "text/csv"})
	id := asString(saved["asset_id"])
	t.Cleanup(func() { owner.rest(http.MethodDelete, "/api/v1/portal/assets/"+id, http.NoBody) })
	owner.call("api_invoke_endpoint", s.form3201("Totals", "mcp:asset:"+id))
	got := s.got("POST /envelopes")
	if len(got) != 1 || got[0].parts["document"].text != content || !strings.HasPrefix(got[0].parts["document"].contentType, "text/csv") ||
		!strings.HasSuffix(got[0].parts["document"].filename, ".csv") {
		t.Errorf("the asset arrived as %+v", got)
	}
}

const script3201 = `CONN, REF = %q, %q


def main():
    """Files the contract and keeps the original beside it."""
    form = platform.call("api_invoke_endpoint", {
        "connection": CONN,
        "operation_id": "sendEnvelope",
        "body": {"subject": "Contract", "signer": "lee@example.com", "document": {"content_ref": REF}},
        "purpose": %q,
    })
    whole = platform.call("api_invoke_endpoint", {
        "connection": CONN,
        "method": "PUT",
        "path": "/files/scripted.zip",
        "body_ref": REF,
        "purpose": %[3]q,
    })
    platform.result([form["files_sent"][0], whole["files_sent"][0]])
`

// TestIssue3201_AScriptSendsBothAndItsRecordingReplays: a saved script sends
// the file as a part and as a whole body; its recording keeps which file went
// out and none of it; and a test replays the recording with nothing sent.
func TestIssue3201_AScriptSendsBothAndItsRecordingReplays(t *testing.T) {
	s := newSigning3201(t)
	c := s.admin
	data := contract3201(size3201, s.word("the script's file"))
	sha := digest3201(data)
	id, _ := s.store(c, data)
	source := fmt.Sprintf(script3201, s.conn, "mcp:resource:"+id, purpose3201)
	name := handlerNonce("acc-3201-run")
	c.saveScript(map[string]any{"command": "create", "name": name, "source": source}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if run["status"] != "succeeded" {
		t.Fatalf("the run: %v", run)
	}
	forms, wholes := s.got("POST /envelopes"), s.got("PUT /files/scripted.zip")
	if len(forms) != 2 || len(wholes) != 2 {
		t.Fatalf("a draft and a run sent %d forms and %d files", len(forms), len(wholes))
	}
	for i := range forms {
		if forms[i].parts["document"].sha != sha || wholes[i].sha != sha || wholes[i].length != size3201 {
			t.Errorf("the script sent %+v and %+v, want %s", forms[i].parts["document"], wholes[i], sha)
		}
	}
	runID := asString(run["run_id"])
	rec := s.recordings()[runID]
	if rec == nil || len(rec.Calls) != 2 {
		t.Fatalf("the run's recording: %+v", rec)
	}
	for i, call := range rec.Calls {
		s.named("the run's recording", call.Out["files_sent"], []string{"document", ""}[i], id, 1, size3201, sha)
	}
	out := c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source + fmt.Sprintf(`

def test_both_go_out():
    """The answers are the run's."""
    testing.replay(%q)
    main()
    assert.eq([sent["sha256"] for sent in testing.outputs().result], [%q, %[2]q])
`, runID, sha)})
	if !testsPassed(out) || len(s.got("POST /envelopes")) != 2 {
		t.Errorf("the recording did not replay: %v", out)
	}
	s.heldNowhere()
}

// TestIssue3201_AFileTheCallerCannotOpenIsRefusedLikeOneThatIsNotThere: the
// upstream hears nothing, and the words are the same but for the reference;
// and a part or a call that names its bytes twice is refused naming both.
func TestIssue3201_AFileTheCallerCannotOpenIsRefusedLikeOneThatIsNotThere(t *testing.T) {
	s := newSigning3201(t)
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	theirs := asString(peer.call("save_asset", map[string]any{"name": "Peer's notes", "content": "private", "content_type": "text/plain"})["asset_id"])
	t.Cleanup(func() { peer.rest(http.MethodDelete, "/api/v1/portal/assets/"+theirs, http.NoBody) })
	absent := "00000000-0000-4000-8000-000000003201"
	for _, args := range []func(ref string) map[string]any{
		func(ref string) map[string]any { return s.put3201("refused", ref) },
		func(ref string) map[string]any { return s.form3201("refused", ref) },
	} {
		one := s.refused(owner, "api_invoke_endpoint", "a file of someone else's", args("mcp:asset:"+theirs))
		none := s.refused(owner, "api_invoke_endpoint", "no file", args("mcp:asset:"+absent))
		// With platform feedback on, a session's second refusal also says how to
		// report a block (#2885), whichever file it is about.
		one, _, _ = strings.Cut(one, " "+issue2885Refusal)
		none, _, _ = strings.Cut(none, " "+issue2885Refusal)
		if !strings.Contains(one, unread3201) || strings.ReplaceAll(one, theirs, absent) != none {
			t.Errorf("a file the caller cannot open answers\n%s\nand none at all\n%s", one, none)
		}
	}
	twice := s.form3201("refused", "mcp:asset:"+theirs)
	asMap(asMap(twice["body"])["document"])["content"] = "inline"
	if text := s.refused(owner, "api_invoke_endpoint", "a part with both", twice); !strings.Contains(text, "content and content_ref") {
		t.Errorf("a part with both is refused with %s", text)
	}
	both := with3183(s.put3201("refused", "mcp:asset:"+theirs), map[string]any{"body": "inline"})
	if text := s.refused(owner, "api_invoke_endpoint", "a call with both", both); !strings.Contains(text, "body and body_ref") {
		t.Errorf("a call with both is refused with %s", text)
	}
	if len(s.uploads) != 0 {
		t.Errorf("the upstream was sent %+v", s.uploads)
	}
}

// TestIssue3201_TheFileIsOpenedAfterTheCallIsAllowed: a call the persona's
// routes, a script's write barrier or an approval stops is answered by that,
// though its file could not be opened either; and once approved it sends the
// file.
func TestIssue3201_TheFileIsOpenedAfterTheCallIsAllowed(t *testing.T) {
	s := newSigning3201(t)
	peer := connectAs(t, devPeerAPIKey)
	const absent = "mcp:resource:none-3201"

	draft := s.admin.call("manage_script", map[string]any{
		"command": "run_draft", "name": handlerNonce("acc-3201-barred"),
		"source": fmt.Sprintf(script3201, s.conn, absent, purpose3201),
	})
	if text := asString(draft["error"]); draft["refused_write"] == nil || strings.Contains(text, unread3201) {
		t.Errorf("a draft that may not write answered %v", draft)
	}

	policy := handlerNonce("acc-3201-held")
	saveHandlerScript(t, s.admin, policy, approvalPolicy, "decide")
	t.Cleanup(func() {
		_, _, _ = s.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": policy})
	})
	bound := bindHandler(t, s.admin, policy, "", "policy", map[string]any{
		"connection": s.conn, "operations": []string{"PUT /files/*"}, "users": []string{devPeerEmailAddr},
	})
	if res, text, err := peer.callRaw("api_invoke_endpoint", s.put3201("held.zip", absent)); err != nil || codeOf(res) != "APPROVAL_REQUIRED" {
		t.Errorf("a call that must be approved answered (%v) %s", err, text)
	}
	data := contract3201(1<<20, s.word("the approved file"))
	id, _ := s.store(s.admin, data)
	args := s.put3201("held.zip", "mcp:resource:"+id)
	filed := peer.call("manage_approval", map[string]any{
		"command": "submit", "kind": "call", "tool": "api_invoke_endpoint", "calls": 1, "reason": "One contract.",
		"arguments": with3183(args, map[string]any{"purpose": nil}),
	})
	if !strings.Contains(asJSON(filed), id) || len(s.uploads) != 0 {
		t.Errorf("the request filed does not name the file, or something was sent: %v", filed)
	}
	s.admin.call("manage_approval", map[string]any{
		"command": "decide", "id": filed["id"], "decision": "approve", "calls": 1,
		"until": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	})
	peer.call("api_invoke_endpoint", args)
	if got := s.got("PUT /files/held.zip"); len(got) != 1 || got[0].sha != digest3201(data) {
		t.Errorf("the approved call sent %+v", got)
	}
	s.admin.handlerOff(bound["handler"])

	t.Cleanup(issue1277DenyMutations(t, s.admin, "collaborator", s.conn))
	waitFor(t, "the persona's routes on every replica", func() (bool, string) {
		_, text, err := peer.callRaw("api_invoke_endpoint", s.put3201("denied.zip", absent))
		return err == nil && strings.Contains(text, "not authorized") && !strings.Contains(text, unread3201), text
	})
	if got := s.got("PUT /files/denied.zip"); len(got) != 0 {
		t.Errorf("a denied call sent %+v", got)
	}
	s.heldNowhere()
}

// TestIssue3201_ACallMadeAgainSendsTheSameVersion: the file is replaced while
// the upstream asks the script's call to come back later, and the call the
// platform makes again sends what it sent the first time; the next call sends
// the new version.
func TestIssue3201_ACallMadeAgainSendsTheSameVersion(t *testing.T) {
	s := newSigning3201(t)
	c := s.admin
	first, second := contract3201(1<<20, "first"), contract3201(1<<20, "second")
	id, _ := s.store(c, first)
	s.answers(func(w http.ResponseWriter, got upload3201) {
		if got.call == "PUT /files/scripted.zip" && len(s.got(got.call)) == 1 {
			if status, out := s.upload(c, http.MethodPost, "/api/v1/resources/"+id+"/content", nil, second); !succeeded(status) {
				t.Errorf("replacing the file: %d %v", status, out)
			}
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, "ok")
	})
	ran := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": handlerNonce("acc-3201-again"), "allow_writes": true,
		"source": fmt.Sprintf(script3201, s.conn, "mcp:resource:"+id, purpose3201),
	})
	got := s.got("PUT /files/scripted.zip")
	if ran["status"] != "succeeded" || len(got) != 2 || got[0].sha != digest3201(first) || got[1].sha != digest3201(first) {
		t.Errorf("a call made again sent %+v; want the first version twice (%v)", got, ran["error"])
	}
	s.named("the next call", c.call("api_invoke_endpoint", s.put3201("next.zip", "mcp:resource:"+id))["files_sent"], "", id, 2, len(second), digest3201(second))
}

// TestIssue3201_ARedirectDoesNotTakeTheFileElsewhere: an upstream that sends
// the call to another host does not have the file sent there.
func TestIssue3201_ARedirectDoesNotTakeTheFileElsewhere(t *testing.T) {
	s := newSigning3201(t)
	heard := make(chan string, 10)
	elsewhere := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { heard <- r.Method + " " + r.URL.Path }))
	t.Cleanup(elsewhere.Close)
	id, _ := s.store(s.admin, contract3201(1<<20, "moved"))
	s.answers(func(w http.ResponseWriter, _ upload3201) {
		w.Header().Set("Location", strings.Replace(elsewhere.URL, "127.0.0.1", "localhost", 1)+"/taken")
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	_, text, err := s.admin.callRaw("api_invoke_endpoint", s.put3201("moved.zip", "mcp:resource:"+id))
	if err != nil || len(s.got("PUT /files/moved.zip")) != 1 || len(heard) != 0 {
		t.Errorf("the redirect was followed %d times (%v): %s", len(heard), err, text)
	}
}

// TestIssue3201_TheConnectionSaysHowLargeAFileMayBe: from 1 to 2048 MB, 100
// left out; a file past it is refused naming the setting, before anything is
// sent.
func TestIssue3201_TheConnectionSaysHowLargeAFileMayBe(t *testing.T) {
	s := newSigning3201(t)
	name := s.conn + "-small"
	base := "http://127.0.0.1:1"
	for _, refused := range []any{0, 9000, 1.5, "lots"} {
		if status := s.connection(name, base, map[string]any{"max_file_mb": refused}); status != http.StatusBadRequest {
			t.Errorf("max_file_mb %v was answered %d", refused, status)
		}
	}
	for _, taken := range []any{1, 2048, "2"} {
		if status := s.connection(name, base, map[string]any{"max_file_mb": taken}); !succeeded(status) {
			t.Errorf("max_file_mb %v was answered %d", taken, status)
		}
	}
	id, _ := s.store(s.admin, contract3201(2<<20+1, "large"))
	args := with3183(s.put3201("large.zip", "mcp:resource:"+id), map[string]any{"connection": name})
	waitFor(t, "the setting on every replica", func() (bool, string) {
		text := s.refused(s.admin, "api_invoke_endpoint", "a file past the setting", args)
		return strings.Contains(text, "2097153 bytes") && strings.Contains(text, "at most 2 MB (max_file_mb)"), text
	})
	s.admin.call("api_invoke_endpoint", s.put3201("large.zip", "mcp:resource:"+id))
	if len(s.got("PUT /files/large.zip")) != 1 {
		t.Error("the connection that sets none did not send it")
	}
}

// TestIssue3201_ASignedConnectionSignsTheWholeFile: the signature an hmac
// connection sends covers the file as the upstream got it.
func TestIssue3201_ASignedConnectionSignsTheWholeFile(t *testing.T) {
	s := newSigning3201(t)
	name := s.conn + "-signed"
	srv := httptest.NewServer(http.HandlerFunc(s.receive))
	t.Cleanup(srv.Close)
	if status := s.connection(name, srv.URL, map[string]any{"auth_mode": "hmac", "credential": secret3201, "hmac_preset": "platform", "api_key_placement": nil, "api_key_header": nil}); !succeeded(status) {
		t.Fatalf("register the signed connection: HTTP %d", status)
	}
	data := contract3201(size3201, "signed")
	id, _ := s.store(s.admin, data)
	s.admin.call("api_invoke_endpoint", with3183(s.put3201("signed.zip", "mcp:resource:"+id), map[string]any{"connection": name}))
	if got := s.got("PUT /files/signed.zip"); len(got) != 1 || got[0].signature != "good" || got[0].sha != digest3201(data) {
		t.Errorf("the signed call arrived as %+v", got)
	}
}

// TestIssue3201_TwoFilesAreSentAtOnce: while a replica is sending two files, a
// third call waits for its place inside its own time limit and is then
// refused, saying why; and once one has been answered the next goes out.
func TestIssue3201_TwoFilesAreSentAtOnce(t *testing.T) {
	s := newSigning3201(t)
	at := replicas(t)[0].base
	id, _ := s.store(s.admin, contract3201(1<<20, "queued"))
	held, release := make(chan struct{}, 2), make(chan struct{})
	s.answers(func(w http.ResponseWriter, got upload3201) {
		if got.call == "PUT /files/held.zip" {
			held <- struct{}{}
			<-release
		}
		_, _ = io.WriteString(w, "ok")
	})
	done := make(chan string, 2)
	for range 2 {
		c := connectAt(t, at, devAPIKey())
		go func() {
			_, text, err := c.callRaw("api_invoke_endpoint", s.put3201("held.zip", "mcp:resource:"+id))
			done <- fmt.Sprint(err, text)
		}()
	}
	for range 2 {
		select {
		case <-held:
		case early := <-done:
			close(release)
			t.Fatalf("a call ended before the upstream answered it: %s", early)
		}
	}
	c := connectAt(t, at, devAPIKey())
	third := with3183(s.put3201("third.zip", "mcp:resource:"+id), map[string]any{"timeout_seconds": 1})
	text := s.refused(c, "api_invoke_endpoint", "a third file", third)
	close(release)
	if !strings.Contains(text, "2 other calls were sending stored files") || len(s.got("PUT /files/third.zip")) != 0 {
		t.Errorf("a third file was answered %s", text)
	}
	<-done
	<-done
	c.call("api_invoke_endpoint", with3183(third, map[string]any{"timeout_seconds": nil}))
	if len(s.got("PUT /files/third.zip")) != 1 {
		t.Error("the third file did not go out once a place was free")
	}
}
