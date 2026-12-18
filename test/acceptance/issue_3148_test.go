//go:build integration

package acceptance

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3148: copy_in reads a CSV file filed in Resources, plain or
// gzipped, streamed into COPY inside platform.transaction, within the
// connection's copy limits, and only a file the run may read.
//
// Wire forms: manage_resource upload_link takes action, filename, path and
// content_type as strings and size_bytes as an integer; manage_script
// run_draft takes command, name and source as strings and allow_writes as a
// boolean; the admin connection route takes one JSON object whose config holds
// port as a string, max_conns, copy_max_bytes and copy_max_rows as integers
// and statement_timeout as a duration string. In the script source copy_in's
// resource is a string, header and gzip booleans.

// sku3148 is every row's sku: wide enough that a 200 MB file is two million
// rows, under copy_max_rows.
var sku3148 = strings.Repeat("s", 80)

// rows3148 is a CSV of n rows of 92 bytes each, with a header line, written as
// it is read so the test holds none of it.
type rows3148 struct {
	n, next int
	header  bool
	buf     []byte
}

const header3148 = "id,sku,qty\n"

func newRows3148(n int) *rows3148 { return &rows3148{n: n} }

func (r *rows3148) size() int64 { return int64(len(header3148)) + int64(r.n)*92 }

func (r *rows3148) Read(p []byte) (int, error) {
	for len(r.buf) < len(p) && (!r.header || r.next < r.n) {
		if !r.header {
			r.buf, r.header = append(r.buf, header3148...), true
			continue
		}
		r.next++
		r.buf = fmt.Appendf(r.buf, "%08d,%s,1\n", r.next, sku3148)
	}
	if len(r.buf) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

// conn3148 saves an appdb connection on the target's orders database with
// copy_max_bytes set to maxBytes, and returns its name.
func conn3148(t *testing.T, admin *client, maxBytes int64) string {
	t.Helper()
	conn := "acc-3148-" + unique1579()
	path := "/api/v1/admin/connection-instances/appdb/" + conn
	cfg := map[string]any{
		"host": "localhost", "port": targetPort(), "database": "orders", "user": "orders_app", "password": "orders_secret",
		"sslmode": "disable", "max_conns": 2, "copy_max_bytes": maxBytes, "copy_max_rows": 5_000_000,
		"statement_timeout": "5m",
	}
	if status, body := admin.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": cfg, "description": "Acceptance #3148"})); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("saving the connection answered %d: %v", status, body)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, path, http.NoBody) })
	return conn
}

// items3148 builds a schema holding items on conn and returns it.
func items3148(t *testing.T, admin *client, conn string) string {
	t.Helper()
	schema := "acc3148_" + unique1579()
	holdSchema(t, admin, conn, schema)
	admin.call("manage_schema", map[string]any{
		"command": "add", "connection": conn, "schema": schema, "version": 1, "name": "items",
		"up": "CREATE TABLE items (id int PRIMARY KEY, sku text NOT NULL, qty int NOT NULL)",
	})
	admin.call("manage_schema", map[string]any{"command": "apply", "connection": conn, "schema": schema})
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
	return schema
}

// file3148 files body as c under a folder of its own and returns its
// reference.
func file3148(t *testing.T, c *client, filename, contentType string, body io.Reader, size int64) string {
	t.Helper()
	folder := "acceptance-3148/" + unique1579()
	link := link2639(t, c, folder, filename, contentType, size, nil)
	status, got := put2639(t, asString(link["upload_url"]), body, size)
	if status != http.StatusCreated {
		t.Fatalf("uploading %s answered %d: %v", filename, status, got["_raw"])
	}
	ref := asString(got["reference"])
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
	})
	return ref
}

// load3148 runs a draft as c that empties schema.items and copies ref in, in
// one transaction on conn, and returns the run's answer.
func load3148(c *client, conn, schema, ref, extra string) map[string]any {
	return draft2428(c, "acceptance-3148-"+unique1579(), `
def main():
    """Replaces the items with the file."""
    def fill(tx):
        """Empties the table, then copies the file in."""
        tx.execute("DELETE FROM `+schema+`.items")
        n = tx.copy_in("`+schema+`.items", ["id", "sku", "qty"], resource = "`+ref+`", header = True`+extra+`)
        print("copied", n)
    platform.transaction("`+conn+`", fill)
`, true)
}

func count3148(t *testing.T, schema string) string {
	t.Helper()
	return strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM "+schema+".items"))
}

// A 200 MB CSV filed in Resources loads every row inside a transaction that
// first empties the table, while the replica's resident memory does not rise
// by the file's size.
func TestIssue3148_A200MBFileLoadsInsideATransaction(t *testing.T) {
	admin := connect(t)
	conn := conn3148(t, admin, 512<<20)
	schema := items3148(t, admin, conn)
	targetPSQL(t, "INSERT INTO "+schema+".items VALUES (99999999, 'stale', 1)")
	rows := newRows3148(2_400_000)
	if rows.size() < 200<<20 {
		t.Fatalf("the file is %d bytes, under 200 MB", rows.size())
	}
	ref := file3148(t, admin, "nightly.csv", "text/csv", rows, rows.size())

	rss := issue2395ReplicaRSS(t)
	if rss() <= 0 {
		t.Fatalf("%s carries no process_resident_memory_bytes; memory cannot be measured", metricsURLs()[0])
	}
	var ran map[string]any
	growth := issue2395PeakGrowth(rss, func() { ran = load3148(admin, conn, schema, ref, "") })
	if ran["status"] != "succeeded" {
		t.Fatalf("the load failed: %v", ran)
	}
	if log := asString(ran["log"]); !strings.Contains(log, "copied 2400000") {
		t.Errorf("copy_in did not report 2400000 rows: %q", log)
	}
	if got := count3148(t, schema); got != "2400000" {
		t.Fatalf("items holds %s rows, want 2400000: the stale row deleted and every file row copied", got)
	}
	if got := strings.TrimSpace(targetPSQL(t, "SELECT sku FROM "+schema+".items WHERE id = 2400000")); got != sku3148 {
		t.Errorf("the last row's sku = %q", got)
	}
	if growth > 150<<20 {
		t.Errorf("the replica's resident memory rose by %d MB copying a 200 MB file", growth>>20)
	}
}

// A gzipped CSV loads the same rows, told by its name or by gzip.
func TestIssue3148_AGzippedFileLoadsTheSameRows(t *testing.T) {
	admin := connect(t)
	conn := conn3148(t, admin, 512<<20)
	schema := items3148(t, admin, conn)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := io.Copy(zw, newRows3148(100_000)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	ref := file3148(t, admin, "nightly.csv.gz", "application/gzip", bytes.NewReader(gz.Bytes()), int64(gz.Len()))
	for _, extra := range []string{"", ", gzip = True"} {
		ran := load3148(admin, conn, schema, ref, extra)
		if ran["status"] != "succeeded" {
			t.Fatalf("the gzipped load (%q) failed: %v", extra, ran)
		}
		if got := count3148(t, schema); got != "100000" {
			t.Fatalf("items holds %s rows after the gzipped load (%q), want 100000", got, extra)
		}
	}
}

// A file past copy_max_bytes is refused naming the limit, plain by its size
// before it is read and gzipped as it streams, and the transaction keeps
// nothing: the rows it deleted are still there.
func TestIssue3148_AFilePastCopyMaxBytesIsRefusedAndNothingIsKept(t *testing.T) {
	admin := connect(t)
	conn := conn3148(t, admin, 1<<20)
	schema := items3148(t, admin, conn)
	targetPSQL(t, "INSERT INTO "+schema+".items VALUES (1, 'kept', 1), (2, 'kept', 1)")
	plain := newRows3148(30_000)
	plainRef := file3148(t, admin, "big.csv", "text/csv", plain, plain.size())
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := io.Copy(zw, newRows3148(30_000)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	gzRef := file3148(t, admin, "big.csv.gz", "application/gzip", bytes.NewReader(gz.Bytes()), int64(gz.Len()))
	for _, ref := range []string{plainRef, gzRef} {
		ran := load3148(admin, conn, schema, ref, "")
		if ran["status"] == "succeeded" {
			t.Fatalf("a file past copy_max_bytes loaded: %v", ran)
		}
		if text := asJSON(ran); !strings.Contains(text, "more than copy_max_bytes (1048576) on connection") {
			t.Errorf("the refusal does not name the limit: %s", text)
		}
		if got := count3148(t, schema); got != "2" {
			t.Fatalf("items holds %s rows after the refused load, want the 2 it held", got)
		}
	}
}

// A file the run cannot read, another person's, is refused in the words of
// nothing filed there, while the person's own file passes that check; an
// address in place of a reference is refused.
func TestIssue3148_OnlyAFileTheRunMayReadIsCopied(t *testing.T) {
	admin := connect(t)
	conn := conn3148(t, admin, 1<<20)
	schema := items3148(t, admin, conn)
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	body := "id,sku,qty\n1,a,1\n"
	peersRef := file3148(t, peer, "peer.csv", "text/csv", strings.NewReader(body), int64(len(body)))
	ownRef := file3148(t, owner, "own.csv", "text/csv", strings.NewReader(body), int64(len(body)))

	refused := asJSON(load3148(owner, conn, schema, peersRef, ""))
	if !strings.Contains(refused, "nothing the run can read is filed under "+peersRef) {
		t.Errorf("another person's file was not refused as unreadable: %s", refused)
	}
	if got := count3148(t, schema); got != "0" {
		t.Errorf("items holds %s rows after the peer's file was named, want 0", got)
	}
	if own := asJSON(load3148(owner, conn, schema, ownRef, "")); strings.Contains(own, "nothing the run can read") {
		t.Errorf("the owner's own file was refused as unreadable: %s", own)
	}
	if got := count3148(t, schema); got != "1" {
		t.Errorf("items holds %s rows after the owner's file was copied, want its 1", got)
	}
	got := admin.call("manage_resource", map[string]any{"action": "get", "reference": ownRef})
	address := asString(got["uri"])
	if text := asJSON(load3148(admin, conn, schema, address, "")); !strings.Contains(text, "copy_in names a resource by its reference") {
		t.Errorf("an address in place of a reference was not refused: %s", text)
	}
}
