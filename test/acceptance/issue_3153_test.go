//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3153: download_link with folder covers every file beneath
// it at any count, as one streamed zip bounded by resources.zip_max_bytes
// (10 GiB unless an administrator sets it under Admin > Settings >
// Resources); a folder past it is refused with its size and the limit;
// references and filenames keep the 1,000 limit; expiry and single download
// are unchanged; the portal's Download of one folder gets the same zip. The
// threat model: only an administrator reads or sets the limit; the zip holds
// only files the minter could read when it was made (a folder in another
// person's library is never in it); the zip is streamed, so a large one does
// not hold its bytes in the replica's memory.
//
// Wire forms: manage_resource download_link takes folder and expires as
// strings and references as a JSON array of strings; the portal route POST
// /api/v1/resources/zip-links takes a JSON object {scope, path, folders};
// GET and PUT /api/v1/admin/settings/resources take and answer
// {zip_max_bytes} with zip_max_bytes a JSON number; the zip link is fetched
// with a plain GET carrying no credential.

const settings3153 = "/api/v1/admin/settings/resources"

// zipLimit3153 sets the zip limit for the test and puts back the one it found.
func zipLimit3153(t *testing.T, admin *client, limit int64) {
	t.Helper()
	status, before := admin.rest(http.MethodGet, settings3153, nil)
	if status != http.StatusOK {
		t.Fatalf("reading the Resources settings: %d %v", status, before)
	}
	t.Cleanup(func() {
		if st, out := admin.rest(http.MethodPut, settings3153, jsonBody(t, map[string]any{"zip_max_bytes": before["zip_max_bytes"]})); st != http.StatusOK {
			t.Errorf("putting the zip limit back: %d %v", st, out)
		}
	})
	if st, out := admin.rest(http.MethodPut, settings3153, jsonBody(t, map[string]any{"zip_max_bytes": limit})); st != http.StatusOK {
		t.Fatalf("setting the zip limit: %d %v", st, out)
	}
}

// Criterion 1: a folder of 2,500 files, in folders beneath it, answers one
// link whose zip holds all 2,500 at their paths with their contents; the
// answer counts them and names the first 50; the portal's zip of the folder
// holds the same.
func TestIssue3153_AFolderOfTwoAndAHalfThousandFilesIsOneZip(t *testing.T) {
	c := connect(t)
	folder := "acceptance-3153/many-" + unique1579()
	cleanup3141(t, c, folder)
	archive := issue1879Store(t, c, "many-"+unique1579()+".zip", zip3141(t, 2500))
	if out := extract3141(t, c, map[string]any{"action": "extract", "reference": archive, "path": folder}); asInt(out["written"]) != 2500 {
		t.Fatalf("filing 2,500 files answered %v", out)
	}

	link := c.call("manage_resource", map[string]any{"action": "download_link", "folder": folder, "expires": "6h"})
	if asInt(link["file_count"]) != 2500 || len(asList(link["files"])) != 50 || asInt(link["total_bytes"]) == 0 {
		t.Fatalf("download_link of the folder answered file_count %v, %d files, total_bytes %v",
			link["file_count"], len(asList(link["files"])), link["total_bytes"])
	}
	if msg := asString(link["message"]); !strings.Contains(msg, "files names the first 50") {
		t.Errorf("the answer does not say how many it names: %s", msg)
	}
	got := fetchZip3089(t, asString(link["url"]))
	if len(got) != 2500 {
		t.Fatalf("the zip holds %d entries, want 2500", len(got))
	}
	// An entry is named as the file is offered for download, its given
	// name or its address, which differ in case alone.
	lower := make(map[string]string, len(got))
	for name, body := range got {
		lower[strings.ToLower(name)] = body
	}
	for _, i := range []int{0, 1, 1234, 2499} {
		name := fmt.Sprintf("set-%d/row_%04d.csv", i%4, i)
		if body, ok := lower[name]; !ok || body != fmt.Sprintf("n\n%d\n", i) {
			t.Errorf("the zip's %s is %q (present %v)", name, body, ok)
		}
	}

	status, byPortal := c.rest(http.MethodPost, "/api/v1/resources/zip-links", jsonBody(t, map[string]any{
		"scope": "user", "path": folder, "folders": []string{folder},
	}))
	if status != http.StatusOK || asInt(byPortal["files"]) != 2500 {
		t.Fatalf("the portal's zip of the folder answered %d %.300v", status, byPortal)
	}
	if got := fetchZip3089(t, asString(byPortal["url"])); len(got) != 2500 {
		t.Errorf("the portal's zip holds %d entries", len(got))
	}
	if status, _, _ := fetch2847(t, asString(byPortal["url"])); status == http.StatusOK {
		t.Error("a single-download zip was served twice")
	}
}

// Criterion 2: past the limit a folder is refused with its size and the
// limit, by the tool and by the portal, and no link is made; files named one
// by one keep the 1,000 limit.
func TestIssue3153_AFolderPastTheLimitIsRefusedWithItsSize(t *testing.T) {
	admin := connect(t)
	zipLimit3153(t, admin, 1<<20)
	c := connectAs(t, devOwnerAPIKey)
	folder := folder3089("large")
	big := strings.Repeat("0123456789abcdef", 48<<10) // 768 KiB
	create3089(t, c, folder, "a.csv", big)
	create3089(t, c, folder, "b.csv", big)

	res, text, err := c.callRaw("manage_resource", map[string]any{"action": "download_link", "folder": folder})
	if err != nil || res == nil || !res.IsError || !strings.Contains(text, "This folder comes to 1.5 MB, and a zip can hold up to 1 MB") ||
		!strings.Contains(text, "Admin > Settings > Resources") {
		t.Errorf("the tool's zip of a 1.5 MB folder under a 1 MB limit: %v %s", err, text)
	}
	status, out := c.rest(http.MethodPost, "/api/v1/resources/zip-links", jsonBody(t, map[string]any{"scope": "user", "path": folder, "folders": []string{folder}}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["error"]), "comes to 1.5 MB") || out["url"] != nil {
		t.Errorf("the portal's zip of the folder answered %d %v", status, out)
	}

	refs := make([]any, 0, 1001)
	for i := range 1001 {
		refs = append(refs, fmt.Sprintf("mcp:resource:%032x", i+1))
	}
	res, text, err = c.callRaw("manage_resource", map[string]any{"action": "download_link", "references": refs})
	if err != nil || res == nil || !res.IsError || !strings.Contains(text, "1000") {
		t.Errorf("a zip of 1,001 references: %v %s", err, text)
	}
}

// Only an administrator reads or sets the limit, and a limit out of range
// is refused.
func TestIssue3153_OnlyAnAdministratorSetsTheLimit(t *testing.T) {
	admin := connect(t)
	status, out := admin.rest(http.MethodGet, settings3153, nil)
	if status != http.StatusOK || asInt(out["default_zip_max_bytes"]) != 10<<30 {
		t.Fatalf("an administrator reading the Resources settings: %d %v", status, out)
	}
	if status, out := admin.rest(http.MethodPut, settings3153, jsonBody(t, map[string]any{"zip_max_bytes": 10})); status != http.StatusBadRequest ||
		!strings.Contains(asString(out["detail"]), "from 1 MB to 1 TB") {
		t.Errorf("a limit of 10 bytes answered %d %v", status, out)
	}
	owner := connectAs(t, devOwnerAPIKey)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		status, out := owner.rest(method, settings3153, jsonBody(t, map[string]any{"zip_max_bytes": 1 << 40}))
		if status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("a person who is not an administrator: %s answered %d %v", method, status, out)
		}
	}
	if status, out := admin.rest(http.MethodGet, settings3153, nil); status != http.StatusOK || asInt(out["zip_max_bytes"]) == 1<<40 {
		t.Errorf("the limit after a refused write is %v", out["zip_max_bytes"])
	}
}

// A folder's zip holds only the minter's own files: another person naming
// the same folder in their library gets none of them.
func TestIssue3153_AFolderZipHoldsOnlyTheMintersFiles(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	folder := folder3089("mine")
	create3089(t, owner, folder, "secret.csv", "only-the-owner")
	peer := connectAs(t, devPeerAPIKey)
	res, text, err := peer.callRaw("manage_resource", map[string]any{"action": "download_link", "folder": folder})
	if err != nil || res == nil || !res.IsError || strings.Contains(text, "secret.csv") || strings.Contains(text, "only-the-owner") {
		t.Errorf("another person's zip of the folder name: %v %s", err, text)
	}
}

// The zip is streamed: a 400 MB folder downloads whole while the replica's
// resident memory does not rise by its size.
func TestIssue3153_ALargeFolderZipHoldsBoundedMemory(t *testing.T) {
	c := connect(t)
	folder := "acceptance-3153/large-" + unique1579()
	const size = 200 << 20
	for i := range 2 {
		name := fmt.Sprintf("part-%d.bin", i)
		link := link2639(t, c, folder, name, "application/octet-stream", size, nil)
		status, got := put2639(t, asString(link["upload_url"]), io.LimitReader(rand.NewChaCha8([32]byte{byte(i)}), size), size)
		if status != http.StatusCreated {
			t.Fatalf("uploading %s answered %d: %v", name, status, got["_raw"])
		}
		ref := asString(got["reference"])
		t.Cleanup(func() {
			_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
		})
	}
	rss := issue2395ReplicaRSS(t)
	if rss() <= 0 {
		t.Fatalf("%s carries no process_resident_memory_bytes; memory cannot be measured", metricsURLs()[0])
	}
	link := asString(c.call("manage_resource", map[string]any{"action": "download_link", "folder": folder})["url"])
	var read int64
	growth := issue2395PeakGrowth(rss, func() {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, http.NoBody) // #nosec G704 -- the platform under test
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
		if err != nil {
			t.Fatalf("GET the zip: %v", err)
		}
		defer res.Body.Close() //nolint:errcheck // read below
		if res.StatusCode != http.StatusOK {
			t.Fatalf("the zip answered %d", res.StatusCode)
		}
		read, _ = io.Copy(io.Discard, res.Body)
	})
	if read < 2*size {
		t.Errorf("the zip of two 200 MB files was %d bytes", read)
	}
	if growth > 150<<20 {
		t.Errorf("the replica's resident memory rose by %d MB serving a 400 MB zip", growth>>20)
	}
}
