//go:build integration

package acceptance

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Acceptance for #3038: a message over max_message_bytes is read part by part,
// so its text and every attachment within the limits are kept.
//
// Wire forms: the admin API takes one JSON object per route, with
// config.imap.max_message_bytes, max_attachment_bytes and max_total_bytes as
// integers, sent and left out; trino_query is called with string connection,
// sql and purpose; an attachment is read back over
// GET /api/v1/resources/{id}/content.
//
// The criteria run against the dev stack's Dovecot server, as #2247's do. The
// two about what the platform asks of a server, and about a server that
// understates a size, reach it through #2459's proxy, which passes Dovecot's
// answers through and rewrites only the size.

const (
	message3038    = 20_000
	attachment3038 = 100_000
	total3038      = 1_000_000
	// secret3038 is in each attachment's name and in the text, and must reach
	// no log line.
	secret3038 = "zx3038marker"
)

// file3038 is an attachment.
type file3038 struct {
	name string
	data []byte
}

// bytes3038 is n bytes that repeat nowhere, the same for one seed.
func bytes3038(seed string, n int) []byte {
	out := make([]byte, 0, n+sha256.Size)
	for i := uint64(0); len(out) < n; i++ {
		sum := sha256.Sum256(binary.BigEndian.AppendUint64([]byte(seed), i))
		out = append(out, sum[:]...)
	}
	return out[:n]
}

// mail3038 is a message with a text body and files in base64. from is its
// sender, and passed whether the receiving server recorded a pass for it.
func mail3038(run, id, from string, passed bool, files ...file3038) string {
	lines := []string{}
	if passed {
		lines = append(lines, "Authentication-Results: "+issue2247AuthServ+"; dmarc=pass header.from="+from[strings.Index(from, "@")+1:])
	}
	lines = append(lines,
		"From: Reports <"+from+">", "To: platform@acme.example", "Subject: Monthly reports "+run,
		"Date: Wed, 21 Oct 2026 16:00:00 +0000", "Message-ID: <"+id+"-"+run+"@zoom.example>", "MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="b3038"`, "",
		"--b3038", "Content-Type: text/plain; charset=utf-8", "", "The reports are attached. "+secret3038)
	for _, f := range files {
		lines = append(lines, "--b3038", "Content-Type: application/octet-stream",
			`Content-Disposition: attachment; filename="`+f.name+`"`, "Content-Transfer-Encoding: base64", "")
		text := base64.StdEncoding.EncodeToString(f.data)
		for len(text) > 76 {
			lines, text = append(lines, text[:76]), text[76:]
		}
		lines = append(lines, text)
	}
	return issue2247CRLF(append(lines, "--b3038--", "")...)
}

// named3038 is an attachment of size bytes named for its part in a criterion.
func named3038(what string, size int) file3038 {
	return file3038{name: secret3038 + "-" + what + ".bin", data: bytes3038(what, size)}
}

// setup3038 files messages in a folder of their own and makes a source reading
// it with the given limits, changed by change when there is one.
func setup3038(t *testing.T, c *client, limits map[string]any, change func(imapConfig map[string]any), messages func(run string) []string) (name, folder string) {
	t.Helper()
	run := strconv.FormatInt(time.Now().UnixNano()%1_000_000_000_000, 36)
	folder = "Acc3038-" + run
	mb := issue2247Mailbox(t)
	if err := mb.Create(folder, nil).Wait(); err != nil {
		t.Fatalf("creating folder %s: %v", folder, err)
	}
	t.Cleanup(func() { _ = mb.Delete(folder).Wait() })
	for _, m := range messages(run) {
		issue2247Append(t, mb, folder, m)
	}
	name = "mail3038-" + run
	body := issue2247Source(t, name, folder, issue2247Password)
	cfg, _ := body["config"].(map[string]any)["imap"].(map[string]any)
	for k, v := range limits {
		cfg[k] = v
	}
	if change != nil {
		change(cfg)
	}
	issue1870Create(t, c, body)
	return name, folder
}

// limits3038 are limits a message of these criteria is over, with room for each
// attachment that is to be saved.
func limits3038() map[string]any {
	return map[string]any{"max_message_bytes": message3038, "max_attachment_bytes": attachment3038, "max_total_bytes": total3038}
}

// event3038 is the source's one event.
func event3038(t *testing.T, c *client, name string) map[string]any {
	t.Helper()
	rows := issue2247Await(t, c, name)
	if len(rows) != 1 {
		t.Fatalf("the table holds %d rows, want the one message: %v", len(rows), rows)
	}
	p := issue2247Payload(t, rows[0])
	if size, _ := p["size"].(float64); size <= message3038 {
		t.Fatalf("the message is %v bytes, which is not over the limit of %d", p["size"], message3038)
	}
	return p
}

// text3038 checks that an event holds the message's text, under external and
// with the notice that says who wrote it.
func text3038(t *testing.T, p map[string]any) {
	t.Helper()
	ext, _ := p["external"].(map[string]any)
	if body, _ := ext["body"].(string); !strings.Contains(body, "The reports are attached.") {
		t.Errorf("the event's body is %q", body)
	}
	if notice, _ := p["notice"].(string); notice == "" || p["body_skipped"] != nil {
		t.Errorf("notice %v, body_skipped %v", p["notice"], p["body_skipped"])
	}
}

// files3038 checks an event's attachments against want, in order: each file is
// saved whole in the source's own folder, or, where skipped names a setting,
// listed with a reason naming it and not saved. The source's folder holds
// nothing else.
func files3038(t *testing.T, c *client, name string, p map[string]any, want []file3038, skipped map[string]string) {
	t.Helper()
	atts, _ := p["attachments"].([]any)
	if len(atts) != len(want) {
		t.Fatalf("the event lists %d attachments, want %d: %v", len(atts), len(want), p["attachments"])
	}
	saved, library := 0, ""
	for i, f := range want {
		att, _ := atts[i].(map[string]any)
		if att["name"] != f.name {
			t.Errorf("attachment %d is %v, want %s", i, att["name"], f.name)
		}
		id, _ := att["resource_id"].(string)
		uri, _ := att["uri"].(string)
		reason, _ := att["skipped"].(string)
		if setting := skipped[f.name]; setting != "" {
			if !strings.Contains(reason, setting) || id != "" || uri != "" {
				t.Errorf("%s: skipped %q, resource %q at %q; want a reason naming %s and no resource", f.name, reason, id, uri, setting)
			}
			continue
		}
		if reason != "" || !strings.Contains(uri, "/webhooks/"+name+"/attachments/") {
			t.Fatalf("%s: skipped %q, at %q", f.name, reason, uri)
		}
		status, content := c.restText("/api/v1/resources/" + id + "/content")
		if status != http.StatusOK || content != string(f.data) {
			t.Errorf("%s answered %d with %d bytes, not the %d sent", f.name, status, len(content), len(f.data))
		}
		saved, library = saved+1, uri
	}
	if library == "" {
		t.Fatal("no attachment was saved")
	}
	scope, scopeID := issue2836Library(t, library)
	if files := issue2836Files(t, c, scope, scopeID, "webhooks/"+name+"/attachments"); len(files) != saved {
		t.Errorf("the source's folder holds %d files, want %d: %v", len(files), saved, files)
	}
}

// TestIssue3038_AMessageOverTheLimitKeepsItsTextAndAttachments is the first
// criterion, and the fourth: the folder renumbered, the same message is read
// again and no attachment gains a copy or a version. Nothing the sender wrote is
// in the platform's log.
func TestIssue3038_AMessageOverTheLimitKeepsItsTextAndAttachments(t *testing.T) {
	c := connect(t)
	files := []file3038{named3038("first", 40_000), named3038("second", 60_000), named3038("third", 90_000)}
	name, folder := setup3038(t, c, limits3038(), nil, func(run string) []string {
		return []string{mail3038(run, "reports", issue2247Sender, true, files...)}
	})
	p := event3038(t, c, name)
	text3038(t, p)
	files3038(t, c, name, p, files, nil)

	before := issue2836Validity(t, c, name)
	issue2836Renumber(t, folder, int64(before)+1000)
	waitFor(t, "the source's poll of the renumbered folder", func() (bool, string) {
		v := issue2836Validity(t, c, name)
		return v != before, fmt.Sprintf("uid_validity %v", v)
	})
	files3038(t, c, name, p, files, nil)
	for _, a := range p["attachments"].([]any) {
		att, _ := a.(map[string]any)
		id, _ := att["resource_id"].(string)
		if n := versionOf1576(t, c, id); n != 1 {
			t.Errorf("attachment %s has %d versions after the message was read twice, want 1", id, n)
		}
	}
	if n := issue2836Distinct(t, c, name); n != 1 {
		t.Errorf("the source holds %v messages, want 1", n)
	}
	quiet3038(t)
}

// quiet3038 fails when a replica's log holds an attachment's name or a
// message's text.
func quiet3038(t *testing.T) {
	t.Helper()
	read := false
	for _, path := range []string{os.Getenv("DEV_AIR_LOG"), "/tmp/mcp-dev-air.log", "/tmp/mcp-dev-air-b.log"} {
		if path == "" {
			continue
		}
		b, err := os.ReadFile(path) // #nosec G304 -- the dev stack's own log
		if err != nil {
			continue
		}
		read = read || len(b) > 0
		if strings.Contains(string(b), secret3038) {
			t.Errorf("%s holds what a sender wrote", path)
		}
	}
	if !read {
		t.Fatal("no platform log was read; `make dev` writes it to /tmp/mcp-dev-air.log")
	}
}

// TestIssue3038_AnAttachmentOverItsLimitIsNamedAndTheOthersSaved is the second
// criterion.
func TestIssue3038_AnAttachmentOverItsLimitIsNamedAndTheOthersSaved(t *testing.T) {
	c := connect(t)
	big := named3038("big", 2*attachment3038)
	files := []file3038{named3038("before", 40_000), big, named3038("after", 50_000)}
	name, _ := setup3038(t, c, limits3038(), nil, func(run string) []string {
		return []string{mail3038(run, "reports", issue2247Sender, true, files...)}
	})
	p := event3038(t, c, name)
	text3038(t, p)
	files3038(t, c, name, p, files, map[string]string{big.name: "max_attachment_bytes"})
	quiet3038(t)
}

// TestIssue3038_WhatDoesNotFitTheTotalIsNamed is the third criterion: of two
// attachments the total has room for one of, the first is saved and the second
// is listed, and a small one after it is still saved.
func TestIssue3038_WhatDoesNotFitTheTotalIsNamed(t *testing.T) {
	c := connect(t)
	over := named3038("over", 80_000)
	files := []file3038{named3038("fits", 80_000), over, named3038("small", 1_000)}
	limits := limits3038()
	limits["max_total_bytes"] = 150_000
	name, _ := setup3038(t, c, limits, nil, func(run string) []string {
		return []string{mail3038(run, "reports", issue2247Sender, true, files...)}
	})
	p := event3038(t, c, name)
	text3038(t, p)
	files3038(t, c, name, p, files, map[string]string{over.name: "max_total_bytes"})
}

// TestIssue3038_TheSourcesPageShowsTheLimits is the fifth criterion: the route
// the source's page reads answers the three limits, the ones set and the
// defaults of a source that sets none, and refuses one below zero. What the page
// says of each is in ui/src/pages/webhooks/webhooks.test.tsx.
func TestIssue3038_TheSourcesPageShowsTheLimits(t *testing.T) {
	c := connect(t)
	none := func(string) []string { return nil }
	for _, tc := range []struct{ sent, want map[string]any }{
		{limits3038(), limits3038()},
		{nil, map[string]any{"max_message_bytes": 10 << 20, "max_attachment_bytes": 25 << 20, "max_total_bytes": 100 << 20}},
	} {
		name, _ := setup3038(t, c, tc.sent, nil, none)
		status, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("reading the source: %d %v", status, out)
		}
		src, _ := out["source"].(map[string]any)
		cfg, _ := src["config"].(map[string]any)
		got, _ := cfg["imap"].(map[string]any)
		for k, want := range tc.want {
			if fmt.Sprint(got[k]) != fmt.Sprint(float64(want.(int))) {
				t.Errorf("%s reads %v, want %v", k, got[k], want)
			}
		}
	}
	for k := range limits3038() {
		body := issue2247Source(t, issue1870Name("mail3038-no"), "INBOX", issue2247Password)
		cfg, _ := body["config"].(map[string]any)["imap"].(map[string]any)
		cfg[k] = -1
		if status, out := c.rest(http.MethodPost, "/api/v1/admin/webhooks/sources", jsonBody(t, body)); status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out), k) {
			t.Errorf("%s of -1 answered %d %v, want a refusal naming it", k, status, out)
		}
	}
}

// through3038 has a source reach Dovecot through a proxy that passes each line
// of the server's to rewrite.
func through3038(t *testing.T, rewrite func([]byte) []byte) func(map[string]any) {
	t.Helper()
	p := startProxy2459(t, rewrite)
	host, portText, err := net.SplitHostPort(p.addr)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return func(cfg map[string]any) {
		cfg["host"], cfg["port"], cfg["tls_ca_bundle_pem"] = host, port, p.ca
	}
}

// section3038 reads the message and the section a server's line answers.
var section3038 = regexp.MustCompile(`^\* (\d+) FETCH .*BODY\[([^\]]*)\]`)

// TestIssue3038_AWithheldMessagesPartsAreNeverRead: of a message whose sender is
// not allowed, or not authenticated, the server is asked for the headers alone;
// its size and its parts come after that check, whatever they are.
func TestIssue3038_AWithheldMessagesPartsAreNeverRead(t *testing.T) {
	c := connect(t)
	var mu sync.Mutex
	answered := map[string][]string{}
	proxy := through3038(t, func(line []byte) []byte {
		if m := section3038.FindSubmatch(line); m != nil {
			mu.Lock()
			defer mu.Unlock()
			answered[string(m[1])] = append(answered[string(m[1])], string(m[2]))
		}
		return line
	})
	file := named3038("report", 60_000)
	name, _ := setup3038(t, c, limits3038(), proxy, func(run string) []string {
		return []string{
			mail3038(run, "stranger", "attacker@evil.example", true, file),
			mail3038(run, "unsigned", issue2247Sender, false, file),
			mail3038(run, "reports", issue2247Sender, true, file),
		}
	})
	files3038(t, c, name, event3038(t, c, name), []file3038{file}, nil)

	mu.Lock()
	defer mu.Unlock()
	for _, n := range []string{"1", "2"} {
		for _, section := range answered[n] {
			if section != "HEADER" {
				t.Errorf("section %q of withheld message %s was read", section, n)
			}
		}
	}
	parts := 0
	for _, section := range answered["3"] {
		if section != "HEADER" {
			parts++
		}
	}
	if parts == 0 {
		t.Fatalf("no part of the allowed message was seen to be read, so the check means nothing: %v", answered)
	}
}

// size3038 is the size a structure gives a base64 part of six digits or more.
var size3038 = regexp.MustCompile(`(?i)("base64" )\d{6,}`)

// TestIssue3038_AServerThatUnderstatesASizeDoesNotPassTheLimit: an attachment
// the server says is 900 bytes, and which is twice max_attachment_bytes, is
// listed as over the limit and not saved, cut short or whole; the one after it
// is saved.
func TestIssue3038_AServerThatUnderstatesASizeDoesNotPassTheLimit(t *testing.T) {
	c := connect(t)
	var understated atomic.Int64
	proxy := through3038(t, func(line []byte) []byte {
		if !strings.Contains(string(line), "BODYSTRUCTURE") || !size3038.Match(line) {
			return line
		}
		understated.Add(1)
		return size3038.ReplaceAll(line, []byte("${1}900"))
	})
	big := named3038("understated", 2*attachment3038)
	files := []file3038{big, named3038("honest", 30_000)}
	name, _ := setup3038(t, c, limits3038(), proxy, func(run string) []string {
		return []string{mail3038(run, "reports", issue2247Sender, true, files...)}
	})
	p := event3038(t, c, name)
	if understated.Load() == 0 {
		t.Fatal("the proxy rewrote no size, so the check means nothing")
	}
	text3038(t, p)
	files3038(t, c, name, p, files, map[string]string{big.name: "max_attachment_bytes"})
}
