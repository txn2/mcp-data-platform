//go:build integration

package acceptance

import (
	"encoding/binary"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// Acceptance for #3197: platform.scan(resource=...) streams a stored file of any
// size up to the File scanner setting to the scanner, so a file larger than a
// script can read is scanned, at no cost in memory. A file over the setting is
// refused by name, size and setting. A file that changed, or a scanner that
// stopped, is error and never clean, and a resource the run may not read is
// error in the words of one that does not exist, with the scanner never asked.
//
// Wire forms: platform.scan takes resource as a string, sent as
// mcp:resource:<id> and as mcp://...; the settings body is one JSON object,
// address a string and timeout_seconds and max_bytes numbers, max_bytes sent as
// 2147483648 and, refused, as one more and as a string; manage_script and
// run_script take name, source and command as strings and args as an object.
//
// The verdicts come from the dev stack's clamd (dev/clamav), which knows the
// EICAR test file and nothing else. The criteria about a scan under way answer
// as clamd from the test, where a scan can be held.

const (
	mib3197   = 1 << 20
	limit3197 = 50 * mib3197
)

// stored3197 uploads size bytes ending in tail, streamed, and answers the file.
func stored3197(t *testing.T, c *client, filename string, size int64, tail string) file3191 {
	t.Helper()
	pr, pw := io.Pipe()
	w := multipart.NewWriter(pw)
	go func() { _ = pw.CloseWithError(write3197(w, filename, size, tail)) }()
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, baseURL()+"/api/v1/resources", pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := (&http.Client{Timeout: issue1628UploadTimeout}).Do(req)
	if err != nil {
		t.Fatalf("uploading %s: %v", filename, err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	out := c.parse(string(raw))
	f := file3191{id: asString(out["id"]), uri: asString(out["uri"])}
	if !succeeded(res.StatusCode) || f.id == "" || f.uri == "" {
		t.Fatalf("uploading %s: %d %s", filename, res.StatusCode, raw)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+f.id, http.NoBody) })
	return f
}

// write3197 writes the upload's form, its file last.
func write3197(w *multipart.Writer, filename string, size int64, tail string) error {
	for field, value := range map[string]string{
		"scope": "global", "path": "acceptance-3197-" + unique1579(), "display_name": "Acceptance 3197 " + filename, "description": "Acceptance #3197.",
	} {
		if err := w.WriteField(field, value); err != nil {
			return err
		}
	}
	part, err := createPart1628(w, filename, "application/octet-stream")
	if err != nil {
		return err
	}
	if err := writeFiller1628(part, size-int64(len(tail))); err != nil {
		return err
	}
	if _, err := io.WriteString(part, tail); err != nil {
		return err
	}
	return w.Close()
}

// scanner3197 saves a script that scans the file it is given, and answers how
// to run it: what platform.scan gave, and the run.
func scanner3197(t *testing.T, c *client, first file3191) func(ref string) (verdict, run map[string]any) {
	t.Helper()
	name := "acc-3197-scan-" + unique1579()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3197: scans a file.",
		"source": "def main():\n    \"\"\"Scans the file it is given.\"\"\"\n    platform.result(platform.scan(resource=run.params[\"ref\"]))\n",
		"params": []any{map[string]any{"name": "ref", "type": "string", "required": true, "description": "The file to scan."}},
	}, map[string]any{"ref": first.uri})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return func(ref string) (map[string]any, map[string]any) {
		t.Helper()
		run := c.call("run_script", map[string]any{"name": name, "args": map[string]any{"ref": ref}, "wait_seconds": 240})
		out := asMap(run["result"])
		if run["status"] != "succeeded" || out["verdict"] == nil {
			t.Fatalf("scanning %s: %v", ref, run)
		}
		return out, run
	}
}

// clamd3197 answers as clamd: PONG to a PING, and OK to a stream once hold
// returns.
type clamd3197 struct {
	addr string
	// hold runs after a stream's first chunk, before the rest is read.
	hold func()
	// cut closes a stream after its first chunk.
	cut bool

	mu          sync.Mutex
	streams     []int64
	under, most int
}

// startClamd3197 listens until the test ends.
func startClamd3197(t *testing.T, hold func(), cut bool) *clamd3197 {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &clamd3197{addr: l.Addr().String(), hold: hold, cut: cut}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			wg.Go(func() { s.serve(conn) })
		}
	})
	t.Cleanup(func() {
		_ = l.Close()
		wg.Wait()
	})
	return s
}

// serve answers one connection, which ends when the caller's does.
func (s *clamd3197) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	var command strings.Builder
	for b := make([]byte, 1); ; {
		if _, err := io.ReadFull(conn, b); err != nil {
			return
		}
		if b[0] == 0 || b[0] == '\n' {
			break
		}
		command.WriteByte(b[0])
	}
	if !strings.HasSuffix(command.String(), "INSTREAM") {
		_, _ = conn.Write([]byte("PONG\x00"))
		return
	}
	s.mu.Lock()
	s.under++
	s.most = max(s.most, s.under)
	s.mu.Unlock()
	size, whole := s.read(conn)
	s.mu.Lock()
	s.under--
	s.streams = append(s.streams, size)
	s.mu.Unlock()
	if whole {
		_, _ = conn.Write([]byte("stream: OK\x00"))
	}
}

// read takes a stream to its end, and says whether it got there.
func (s *clamd3197) read(conn net.Conn) (size int64, whole bool) {
	for first := true; ; first = false {
		var length uint32
		if err := binary.Read(conn, binary.BigEndian, &length); err != nil {
			return size, false
		}
		if length == 0 {
			return size, true
		}
		n, err := io.CopyN(io.Discard, conn, int64(length))
		size += n
		if err != nil || (first && s.cut) {
			return size, false
		}
		if first && s.hold != nil {
			s.hold()
		}
	}
}

// seen is the sizes of the streams that ended, and the most at once.
func (s *clamd3197) seen() (streams []int64, most int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64{}, s.streams...), s.most
}

// TestIssue3197_AFileLargerThanAReadIsScanned: with the setting at 50 MiB, a
// saved script scans a clean 40 MB file as clean and one whose last kilobyte
// holds the test signature as infected, by reference and by address. A file
// over the setting names itself, its size and the setting. The recording holds
// the reference and the verdict and none of the file.
func TestIssue3197_AFileLargerThanAReadIsScanned(t *testing.T) {
	c := connectFor(t, 15*time.Minute)
	scanner3032(t, c, map[string]any{"max_bytes": limit3197, "timeout_seconds": 60})
	const size = 40 * 1000 * 1000
	canary := "acc3197-canary-" + unique1579()
	clean := stored3197(t, c, "clean.bin", size, canary)
	infected := stored3197(t, c, "infected.bin", size, canary+eicarHead3032+eicarTail3032+strings.Repeat("y", 200))
	large := stored3197(t, c, "cad-export.zip", 60*mib3197, "")
	scan := scanner3197(t, c, clean)

	for _, ref := range []string{"mcp:resource:" + clean.id, clean.uri} {
		if got, _ := scan(ref); got["verdict"] != "clean" || got["message"] != "" {
			t.Errorf("a clean file named %s: %v", ref, got)
		}
	}
	got, run := scan("mcp:resource:" + infected.id)
	if got["verdict"] != "infected" || !strings.HasPrefix(asString(got["signature"]), signature3032) {
		t.Errorf("a file with the signature in its last kilobyte: %v", got)
	}
	_, recording, err := c.callRaw("manage_script", map[string]any{"command": "recording", "run_id": run["run_id"]})
	if err != nil || !strings.Contains(recording, "mcp:resource:"+infected.id) || !strings.Contains(recording, signature3032) {
		t.Errorf("the recording does not hold the reference and the verdict: %v %s", err, firstRunes(recording, 600))
	}
	for where, sink := range map[string]string{"the recording": recording, "the run": asJSON(run), "the logs and spans": devSinkText(t)} {
		noCanary(t, where, []byte(sink), map[string]string{"scanned file": canary})
	}
	want := "cad-export.zip is 60 MiB and this deployment scans files up to 50 MiB (Admin, Settings, File scanner)"
	if got, _ := scan(large.uri); got["verdict"] != "error" || got["message"] != want {
		t.Errorf("a file over the setting: %v, want %q", got, want)
	}
}

// TestIssue3197_AFileTheRunMayNotReadIsNeverSent: the answer is error in the
// words of a file that does not exist, and the scanner is sent nothing.
func TestIssue3197_AFileTheRunMayNotReadIsNeverSent(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	hidden := create3191(t, owner, body3191("scan"), nil)
	own := create3191(t, peer, body3191("scan-own"), nil)
	clamd := startClamd3197(t, nil, false)
	scanner3032(t, admin, map[string]any{"address": clamd.addr, "timeout_seconds": 60})
	scan := scanner3197(t, peer, own)
	before, _ := clamd.seen()
	for _, pair := range [][2]string{
		{hidden.uri, hidden.uri + "x"},
		{"mcp:resource:" + hidden.id, "mcp:resource:0" + unique1579()},
	} {
		said := make([]string, 0, len(pair))
		for _, ref := range pair {
			got, _ := scan(ref)
			if got["verdict"] != "error" || got["message"] == "" {
				t.Errorf("scanning %s: %v", ref, got)
			}
			said = append(said, strings.ReplaceAll(asString(got["message"]), ref, "<name>"))
		}
		if said[0] != said[1] {
			t.Errorf("a hidden file answers %q, and an absent one %q", said[0], said[1])
		}
	}
	if after, _ := clamd.seen(); len(after) != len(before) {
		t.Errorf("the scanner was sent %d streams for files the run may not read", len(after)-len(before))
	}
	if got, _ := scan(own.uri); got["verdict"] != "clean" {
		t.Errorf("the author's own file, which the scanner calls clean: %v", got)
	}
}

// TestIssue3197_AFileThatChangesIsNotClean: a file replaced while the scanner
// reads it is error, though the scanner answers that it found nothing, and so
// is one whose scanner closes the connection part way.
func TestIssue3197_AFileThatChangesIsNotClean(t *testing.T) {
	c := connectFor(t, 10*time.Minute)
	f := stored3197(t, c, "changing.bin", 9*mib3197, "")
	var once sync.Once
	var armed sync.Mutex
	replace := func() {}
	clamd := startClamd3197(t, func() {
		armed.Lock()
		defer armed.Unlock()
		replace()
	}, false)
	scanner3032(t, c, map[string]any{"address": clamd.addr, "timeout_seconds": 60})
	scan := scanner3197(t, c, f)

	armed.Lock()
	replace = func() {
		once.Do(func() {
			if _, text, err := c.callRaw("manage_resource", map[string]any{"action": "replace_content", "reference": f.uri, "content": "another body"}); err != nil || !strings.Contains(text, f.id) {
				t.Errorf("replacing the file during its scan: %v %s", err, text)
			}
		})
	}
	armed.Unlock()
	if got, _ := scan(f.uri); got["verdict"] != "error" || asString(got["message"]) == "" {
		t.Errorf("a file replaced during its scan: %v", got)
	}
	if got, _ := scan(f.uri); got["verdict"] != "clean" {
		t.Errorf("the new content, scanned whole: %v", got)
	}

	cut := startClamd3197(t, nil, true)
	scanner3032(t, c, map[string]any{"address": cut.addr, "timeout_seconds": 60})
	if got, _ := scan(f.uri); got["verdict"] != "error" {
		t.Errorf("a scanner that closed the connection: %v", got)
	}
}

// TestIssue3197_TenScansAtOnceHoldNoFile: ten scans of a 40 MB file asked for at
// once are each clean and whole, at most two at a time on a replica, and the
// platform's memory does not grow by the size of the files.
func TestIssue3197_TenScansAtOnceHoldNoFile(t *testing.T) {
	const scans, size = 10, 40 * 1000 * 1000
	c := connectFor(t, 15*time.Minute)
	f := stored3197(t, c, "held.bin", size, "")
	clamd := startClamd3197(t, nil, false)
	scanner3032(t, c, map[string]any{"address": clamd.addr, "timeout_seconds": 60, "max_bytes": limit3197})
	source := "def main():\n    \"\"\"Scans a file.\"\"\"\n    platform.result(platform.scan(resource=" + text3032(f.uri) + "))\n"

	before := issue3147Heap(t)
	watch := issue3147Watch(t)
	var wg sync.WaitGroup
	answers := make([]string, scans)
	for i := range scans {
		wg.Go(func() {
			_, text, err := c.callRaw("manage_script", map[string]any{
				"command": "run_draft", "name": fmt.Sprintf("acc-3197-ten-%d-%s", i, unique1579()), "source": source,
			})
			answers[i] = fmt.Sprint(text, err)
		})
	}
	wg.Wait()
	peak := watch()
	for i, a := range answers {
		if !strings.Contains(strings.ReplaceAll(a, " ", ""), `"verdict":"clean"`) {
			t.Errorf("scan %d: %s", i, firstRunes(a, 600))
		}
	}
	streams, most := clamd.seen()
	if len(streams) != scans {
		t.Errorf("the scanner was sent %d streams, want %d", len(streams), scans)
	}
	for _, n := range streams {
		if n != size {
			t.Errorf("a stream held %d bytes of %d", n, size)
		}
	}
	if allowed := 2 * len(metricsURLs()); most > allowed {
		t.Errorf("%d scans were under way at once, want at most %d", most, allowed)
	}
	if grew := peak - before; grew > scans*size/2 {
		t.Errorf("the heap grew by %.0f MB over %d scans of %d MB", grew/1e6, scans, size/1_000_000)
	}
	t.Logf("heap before %.0f MB, at most %.0f MB; %d scans at once", before/1e6, peak/1e6, most)
}

// TestIssue3197_TheSettingTakesUpTo2GiB: the File scanner settings hold 2 GiB,
// refuse one byte more and a size that is no number, and 0 is still 25 MiB.
func TestIssue3197_TheSettingTakesUpTo2GiB(t *testing.T) {
	admin := connect(t)
	if out := scanner3032(t, admin, map[string]any{"max_bytes": 2 << 30}); number(t, out, "max_bytes") != 2<<30 {
		t.Errorf("2 GiB was saved as %v", out["max_bytes"])
	}
	for _, size := range []any{2<<30 + 1, "2147483648"} {
		if status, out := admin.rest(http.MethodPut, settings3032, jsonBody(t, map[string]any{"address": "clamd:3310", "max_bytes": size})); status != http.StatusBadRequest {
			t.Errorf("a largest file of %v was saved: %d %v", size, status, out)
		}
	}
	if out := scanner3032(t, admin, map[string]any{"max_bytes": 0}); number(t, out, "max_bytes") != 25*mib3197 {
		t.Errorf("0 is %v", out["max_bytes"])
	}
}

// TestIssue3197_ATestSaysWhatAScanOfAFileFinds: a declared answer is given for a
// resource with no scanner asked and no resource read.
func TestIssue3197_ATestSaysWhatAScanOfAFileFinds(t *testing.T) {
	c := connect(t)
	scanner3032(t, c, map[string]any{"address": down3032(t), "timeout_seconds": 1})
	out := c.call("manage_script", map[string]any{"command": "test", "name": "acc-3197-test-" + unique1579(), "source": `def main():
    """Reports whether a stored file is taken."""
    found = platform.scan(resource="mcp:resource:not-there")
    platform.result(found["signature"] if found["verdict"] != "clean" else "taken")

def test_an_infected_file():
    """An infected file is named by its signature."""
    testing.answer("platform.scan", {"resource": "mcp:resource:not-there"}, {"verdict": "infected", "signature": "Bad.File"})
    main()
    assert.eq(testing.outputs().result, "Bad.File")

def test_a_clean_file():
    """A clean file is taken."""
    testing.answer("platform.scan", {}, {"verdict": "clean"})
    main()
    assert.eq(testing.outputs().result, "taken")
`})
	if !testsPassed(out) || out["passed"] != float64(2) {
		t.Errorf("the tests did not pass: %v", out)
	}
}
