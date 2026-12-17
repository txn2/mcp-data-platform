//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3119: a mailbox attachment whose name makes an address
// url.Parse refuses ("Top 10% on FB.png") panicked the MCP SDK in the
// goroutine that filed it and exited the replica. Each attachment is now filed
// at an address made from its name made safe, as an upload's is, with the
// name it arrived with kept, and no replica restarts. A person sees the files
// in Resources under the source's attachments folder, named as sent.
//
// The third sentence (RegisterManagedResource with an address url.Parse
// refuses returns and logs one sanitized line) has no surface left that can
// file such an address once names are made safe; it is
// TestRegisterSkipsURIThatWouldPanicTheSDK (internal/platform/resourcelayer)
// and TestRegisterManagedResource (pkg/platform).
//
// Wire forms: the admin API takes the source as one JSON object (config.imap's
// folders and allow_senders arrays of strings, the only form their schema
// admits); trino_query is called with string connection, sql and purpose;
// manage_resource with string action and reference; resources/read with the
// string uri the event names; process_start_time_seconds is read from each
// replica's /metrics.
//
// The criteria run against the dev stack's Dovecot server, as #2247's do.

// attachment3119 is one file of the run's message: the name a sender wrote,
// how the Content-Disposition carries it, the name it is filed under and its
// content.
type attachment3119 struct {
	sent, disposition, filed, content string
}

func attachments3119(run string) []attachment3119 {
	return []attachment3119{
		{"Top 10% on FB.png", `attachment; filename="Top 10% on FB.png"`, "top-10-on-fb.png", "acc-3119 percent " + run},
		{"a%zz.png", `attachment; filename="a%zz.png"`, "azz.png", "acc-3119 escape " + run},
		{"x y#z?.pdf", `attachment; filename="x y#z?.pdf"`, "x-yz.pdf", "acc-3119 fragment " + run},
		{"отчёт.pdf", `attachment; filename*=UTF-8''%D0%BE%D1%82%D1%87%D1%91%D1%82.pdf`, "отчёт.pdf", "acc-3119 cyrillic " + run},
	}
}

// message3119 is a message from the allowed sender, with a pass the receiving
// server recorded, carrying every attachment of the run.
func message3119(run string) string {
	lines := []string{
		"Authentication-Results: " + issue2247AuthServ + "; dkim=pass header.d=zoom.example; spf=pass smtp.mailfrom=zoom.example; dmarc=pass header.from=zoom.example",
		"From: Zoom <" + issue2247Sender + ">",
		"To: platform@acme.example",
		"Subject: Names " + run,
		"Date: Wed, 16 Dec 2026 16:00:00 +0000",
		"Message-ID: <names-" + run + "@zoom.example>",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="b1"`,
		"",
		"--b1",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Files attached.",
	}
	for _, a := range attachments3119(run) {
		lines = append(lines, "--b1", "Content-Type: application/octet-stream", "Content-Disposition: "+a.disposition, "", a.content)
	}
	return issue2247CRLF(append(lines, "--b1--", "")...)
}

// starts3119 is each replica's process start time, from its /metrics.
func starts3119(t *testing.T) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, u := range metricsURLs() {
		v := issue2203Scrape(t, u, "process_start_time_seconds")
		if v == 0 {
			t.Fatalf("%s reports no process_start_time_seconds", u)
		}
		out[u] = v
	}
	return out
}

// TestIssue3119_HostileAttachmentNamesAreFiledAndNoReplicaRestarts covers
// the first two sentences: one resource per attachment, at an address made
// from its name made safe, each readable through manage_resource and
// resources/read, the event naming each file's address and the name it
// arrived with, and no replica's process restarted while the source filed it.
func TestIssue3119_HostileAttachmentNamesAreFiledAndNoReplicaRestarts(t *testing.T) {
	c := connect(t)
	before := starts3119(t)

	run := strconv.FormatInt(time.Now().UnixNano()%1_000_000_000_000, 36)
	folder := "Names-" + run
	mb := issue2247Mailbox(t)
	if err := mb.Create(folder, nil).Wait(); err != nil {
		t.Fatalf("creating folder %s: %v", folder, err)
	}
	t.Cleanup(func() { _ = mb.Delete(folder).Wait() })
	issue2247Append(t, mb, folder, message3119(run))
	name := "names-" + run
	issue1870Create(t, c, issue2247Source(t, name, folder, issue2247Password))

	rows := issue2247Await(t, c, name)
	if len(rows) != 1 || rows[0]["event_id"] != "names-"+run+"@zoom.example" {
		t.Fatalf("the table holds %v, want the one message", rows)
	}
	atts, _ := issue2247Payload(t, rows[0])["attachments"].([]any)
	want := attachments3119(run)
	if len(atts) != len(want) {
		t.Fatalf("the event lists %d attachments, want %d: %v", len(atts), len(want), atts)
	}
	for i, a := range want {
		att, _ := atts[i].(map[string]any)
		check3119(t, c, name, a, att)
	}

	after := starts3119(t)
	for u, v := range before {
		if after[u] != v {
			t.Errorf("the replica at %s restarted while the source filed the message: started %v, now %v", u, v, after[u])
		}
	}
}

// check3119 reads one attachment back: the event's entry names the address
// and the name as sent, the address parses and ends in the name made safe,
// manage_resource get finds the file with the name it arrived with, and
// resources/read returns its content.
func check3119(t *testing.T, c *client, source string, a attachment3119, att map[string]any) {
	t.Helper()
	uri, _ := att["uri"].(string)
	id, _ := att["resource_id"].(string)
	if att["name"] != a.sent || id == "" || att["skipped"] != nil {
		t.Fatalf("the event's entry for %q is %v", a.sent, att)
	}
	if _, err := url.Parse(uri); err != nil {
		t.Fatalf("%q was filed at an address url.Parse refuses: %s: %v", a.sent, uri, err)
	}
	if !strings.Contains(uri, "webhooks/"+source+"/attachments/") || !strings.HasSuffix(uri, "/"+a.filed) {
		t.Fatalf("%q was filed at %s, want a file named %s under the source's attachments", a.sent, uri, a.filed)
	}
	got := c.call("manage_resource", map[string]any{"action": "get", "reference": "mcp:resource:" + id})
	rec, _ := got["resource"].(map[string]any)
	if got["found"] != true || rec["uri"] != uri || rec["filename"] != a.filed || rec["display_name"] != a.sent {
		t.Fatalf("manage_resource get for %q answered %v", a.sent, got)
	}
	res, err := c.session.ReadResource(c.ctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		t.Fatalf("resources/read of %s: %v", uri, err)
	}
	if len(res.Contents) == 0 || !strings.Contains(res.Contents[0].Text+string(res.Contents[0].Blob), a.content) {
		t.Fatalf("resources/read of %s returned %v, want %q", uri, res.Contents, a.content)
	}
	if status, body := c.restText("/api/v1/resources/" + id + "/content"); status != http.StatusOK || !strings.Contains(body, a.content) {
		t.Fatalf("%s's content answered %d: %q", fmt.Sprint(a.sent), status, body)
	}
}
