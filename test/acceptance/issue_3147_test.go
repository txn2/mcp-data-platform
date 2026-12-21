//go:build integration

package acceptance

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Issue #3147: a CSV over table_registration_max_bytes, or any .csv.gz, is
// converted to Parquet as it registers: streamed, written beside the resource,
// and converted again for each new version the table follows. Memory stays
// bounded while it runs.
//
// The ticket names a 500 MB file. The dev stack's upload ceiling is 250 MB
// (dev/platform.yaml max_upload_bytes), which is also the bound decision 6
// puts on the CSV a conversion reads, so the file here is about 120 MB: past
// the 100 MB a registration reads whole, which is the gap the conversion
// closes, and inside what the deployment accepts.
//
// The conversion runs apart from the register (board T2): register answers
// at once with the registration in state "converting", and each criterion
// polls manage_table action=list, to a bound, until the table is there.
//
// Wire forms: manage_table register with `reference`, `connection` and
// `table_name` as JSON strings (the only form each admits) and no header or
// columns; the file is uploaded and replaced through the portal's multipart
// routes, POST /api/v1/resources and POST /api/v1/resources/{id}/content.

const issue3147Lines = 4_300_000

// issue3147CSV is a header and n data lines, about 30 bytes each.
func issue3147CSV(n int) []byte {
	var b bytes.Buffer
	b.Grow(n * 32)
	b.WriteString("order_id,region,amount\n")
	for i := range n {
		b.WriteString(strconv.Itoa(1_000_000 + i))
		b.WriteString(",region-")
		b.WriteString(strconv.Itoa(i % 97))
		b.WriteString(",")
		b.WriteString(strconv.Itoa(i % 10_000))
		b.WriteString(".25\n")
	}
	return b.Bytes()
}

func issue3147Gzip(t *testing.T, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// issue3147Collected is what a replica's /metrics says of its last collection:
// how many there have been, and the bytes the last one kept.
type issue3147Collected struct{ count, live float64 }

// issue3147Live reads one replica's last collection. The kept bytes are worked
// out from the heap size the collector set for its next run, which is what it
// kept and GOGC percent more. Heap in use is not what is asked: it counts
// garbage no collection has reached yet, and swings by most of the file's size
// on when the last one ran.
func issue3147Live(t *testing.T, url string) issue3147Collected {
	t.Helper()
	res, err := http.Get(url) //nolint:noctx,gosec // the dev stack's own metrics endpoint
	if err != nil {
		t.Fatalf("reading %s: %v", url, err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	read := map[string]float64{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		name, value, _ := strings.Cut(line, " ")
		switch name {
		case "go_memstats_next_gc_bytes", "go_gc_gogc_percent", "go_gc_duration_seconds_count":
			if read[name], err = strconv.ParseFloat(strings.TrimSpace(value), 64); err != nil {
				t.Fatalf("%s reports %s as %q", url, name, value)
			}
		}
	}
	if len(read) != 3 || read["go_gc_gogc_percent"] <= 0 {
		t.Fatalf("%s does not report its collector: %v", url, read)
	}
	return issue3147Collected{
		count: read["go_gc_duration_seconds_count"],
		live:  read["go_memstats_next_gc_bytes"] / (1 + read["go_gc_gogc_percent"]/100),
	}
}

// issue3147Settled is what each replica holds at rest: its live heap once two
// collections have run, which is how many a pooled buffer of the request before
// outlives. Reading /metrics makes the garbage that brings them on, and Go runs
// one every two minutes whatever is allocated.
func issue3147Settled(t *testing.T, urls []string) []float64 {
	t.Helper()
	out := make([]float64, len(urls))
	for i, u := range urls {
		first, deadline := issue3147Live(t, u), time.Now().Add(5*time.Minute)
		now := first
		for now.count < first.count+2 {
			if time.Now().After(deadline) {
				t.Fatalf("%s ran no two collections in five minutes", u)
			}
			now = issue3147Live(t, u)
		}
		out[i] = now.live
	}
	return out
}

// issue3147Watch samples what each replica holds until stop is called, which
// answers the most any one's live heap grew by from rest.
func issue3147Watch(t *testing.T) (stop func() float64) {
	t.Helper()
	urls := metricsURLs()
	rest := issue3147Settled(t, urls)
	done := make(chan struct{})
	var grew float64
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			for i, u := range urls {
				grew = max(grew, issue3147Live(t, u).live-rest[i])
			}
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	})
	return func() float64 {
		close(done)
		wg.Wait()
		return grew
	}
}

// issue3147Bound is how long a conversion of the fixture may take on a
// loaded CI runner before a criterion gives up on it.
const issue3147Bound = 10 * time.Minute

// issue3147Register registers a resource over the scratch connection, checks
// the answer says the conversion is running, and drops the registration
// afterwards.
func issue3147Register(t *testing.T, c *client, reference, table string) map[string]any {
	t.Helper()
	out := c.call("manage_table", map[string]any{
		"action": "register", "reference": reference, "connection": scratchResourceConnection, "table_name": table,
	})
	rid, _ := out["registration_id"].(string)
	if rid == "" {
		t.Fatalf("register returned no registration: %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_table", map[string]any{"action": "unregister", "registration_id": rid})
	})
	if out["state"] != "converting" {
		t.Errorf("the register did not answer while the conversion runs: %v", out)
	}
	if msg, _ := out["message"].(string); !strings.Contains(msg, "Converting the file") {
		t.Errorf("the register's message does not say the file is converting: %q", msg)
	}
	return out
}

// issue3147Listed is the registration rid as manage_table action=list reports it.
func issue3147Listed(t *testing.T, c *client, uri, rid string) map[string]any {
	t.Helper()
	list := c.call("manage_table", map[string]any{"action": "list", "reference": uri})
	regs, _ := list["table_registrations"].([]any)
	for _, r := range regs {
		if reg, _ := r.(map[string]any); reg["registration_id"] == rid {
			return reg
		}
	}
	t.Fatalf("registration %s is not listed: %v", rid, list)
	return nil
}

// issue3147Await polls the list until rid's conversion is done, failing on a
// conversion that failed or one still running at the bound.
func issue3147Await(t *testing.T, c *client, uri, rid string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(issue3147Bound)
	for {
		reg := issue3147Listed(t, c, uri, rid)
		switch reg["state"] {
		case nil, "":
			return reg
		case "failed":
			t.Fatalf("the conversion failed: %v", reg["conversion"])
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conversion was still running after %s: %v", issue3147Bound, reg["conversion"])
		}
		time.Sleep(2 * time.Second)
	}
}

// issue3147Replace writes new content over a resource through the portal's
// replace route, which every table following the file follows.
func issue3147Replace(t *testing.T, c *client, id, filename string, content []byte) {
	t.Helper()
	body := new(bytes.Buffer)
	w := multipart.NewWriter(body)
	head := make(textproto.MIMEHeader)
	head.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
	head.Set("Content-Type", "text/csv")
	part, _ := w.CreatePart(head)
	_, _ = part.Write(content)
	_ = w.Close()
	req, _ := http.NewRequestWithContext(c.ctx, http.MethodPost, baseURL()+"/api/v1/resources/"+id+"/content", body)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		t.Fatalf("replacing %s: %v", id, err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("replacing %s: %d %s", id, res.StatusCode, raw)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
}

func issue3147Rows(t *testing.T, c *client, table string) int {
	t.Helper()
	return issue1833Count(t, c, scratchResourceConnection, "SELECT count(*) AS n FROM "+table)
}

// TestIssue3147_ALargeCSVRegistersByConversion: a CSV past the bound a
// registration reads whole registers, its row count is its data lines, and
// the server's heap does not grow by anything like the file while it runs.
func TestIssue3147_ALargeCSVRegistersByConversion(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	body := issue3147CSV(issue3147Lines)
	if len(body) <= 100<<20 {
		t.Fatalf("the fixture is %d bytes, not past the 100 MB a registration reads whole", len(body))
	}
	id, _ := issue2395Upload(t, c, "acc-3147-"+stamp+".csv", "text/csv", body)
	uri := "mcp:resource:" + id // manage_table names a file by its reference

	stop := issue3147Watch(t)
	answer := issue3147Register(t, c, "mcp:resource:"+id, "acc_3147_big_"+stamp)
	if total, _ := answer["total_bytes"].(float64); int(total) != len(body) {
		t.Errorf("the answer reads %v bytes of the file's %d", answer["total_bytes"], len(body))
	}
	rid, _ := answer["registration_id"].(string)
	out := issue3147Await(t, c, uri, rid)
	grew := stop()

	if out["converted"] != true || out["format"] != "parquet" {
		t.Fatalf("the table does not read a Parquet copy: %v", out)
	}
	if rows, _ := out["rows"].(float64); int(rows) != issue3147Lines {
		t.Errorf("the register wrote %v rows, want %d", out["rows"], issue3147Lines)
	}
	table, _ := out["query_table"].(string)
	if n := issue3147Rows(t, c, table); n != issue3147Lines {
		t.Errorf("the table holds %d rows, want the file's %d data lines", n, issue3147Lines)
	}
	// Holding the file whole would grow what the server holds by its size; a
	// block and a row group at a time stays well under it.
	if grew >= float64(len(body)) {
		t.Errorf("the live heap grew by %.0f MB converting a %d MB file", grew/(1<<20), len(body)>>20)
	}
	t.Logf("the live heap grew by at most %.0f MB", grew/(1<<20))
}

// TestIssue3147_AGzippedCSVGivesTheSameTable: the .csv.gz of the same data
// registers to a table with the same rows.
func TestIssue3147_AGzippedCSVGivesTheSameTable(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	packed := issue3147Gzip(t, issue3147CSV(issue3147Lines))
	id, _ := issue2395Upload(t, c, "acc-3147-"+stamp+".csv.gz", "application/gzip", packed)
	uri := "mcp:resource:" + id // manage_table names a file by its reference

	answer := issue3147Register(t, c, "mcp:resource:"+id, "acc_3147_gz_"+stamp)
	rid, _ := answer["registration_id"].(string)
	out := issue3147Await(t, c, uri, rid)
	if out["converted"] != true {
		t.Fatalf("the gzipped file was not converted: %v", out)
	}
	table, _ := out["query_table"].(string)
	if n := issue3147Rows(t, c, table); n != issue3147Lines {
		t.Errorf("the gzipped file's table holds %d rows, want %d", n, issue3147Lines)
	}
}

// TestIssue3147_AReplacementUpdatesTheRows: replacing the resource converts
// the new version and the table reads it, with no second register.
func TestIssue3147_AReplacementUpdatesTheRows(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	id, _ := issue2395Upload(t, c, "acc-3147-follow-"+stamp+".csv", "text/csv", issue3147CSV(issue3147Lines))
	uri := "mcp:resource:" + id // manage_table names a file by its reference
	answer := issue3147Register(t, c, "mcp:resource:"+id, "acc_3147_follow_"+stamp)
	rid, _ := answer["registration_id"].(string)
	out := issue3147Await(t, c, uri, rid)
	table, _ := out["query_table"].(string)

	const more = issue3147Lines + 1000
	issue3147Replace(t, c, id, "acc-3147-follow-"+stamp+".csv", issue3147CSV(more))
	// While the new version converts, the table answers from the one before.
	if during := issue3147Listed(t, c, uri, rid); during["state"] == "converting" {
		if n := issue3147Rows(t, c, table); n != issue3147Lines {
			t.Errorf("while the new version converts the table holds %d rows, want the version before's %d", n, issue3147Lines)
		}
	} else {
		t.Logf("the new version's conversion finished before it could be listed: %v", during["state"])
	}
	reg := issue3147Await(t, c, uri, rid)
	if n := issue3147Rows(t, c, table); n != more {
		t.Errorf("after the replacement the table holds %d rows, want %d", n, more)
	}
	list := c.call("manage_table", map[string]any{"action": "list", "reference": uri})
	if regs, _ := list["table_registrations"].([]any); len(regs) != 1 {
		t.Fatalf("the replacement left %d registrations: %v", len(regs), list)
	}
	if reg["converted"] != true || reg["stale"] != false {
		t.Errorf("the followed table is not current on a Parquet copy: %v", reg)
	}
}
