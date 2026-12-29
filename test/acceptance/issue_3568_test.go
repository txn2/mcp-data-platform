//go:build integration

package acceptance

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Issue #3568: a file extracted into a mounted folder is filed under a
// lowercase name with characters such as "(" dropped, so a site's own pages,
// which ask for the name in the archive, got a 404.
//
// Acceptance:
//
//   - an extracted file answers at the path it had in the archive and at its
//     stored address, with the same bytes and ETag, for GET, HEAD and a range;
//   - an accented name and a folder name longer than 31 characters answer as
//     written in the archive;
//   - a spelling that is neither the original nor the address is a 404, and so
//     are a path with an encoded slash, "..", a NUL and a control character;
//   - replacing the file changes both answers, and moving or deleting it ends
//     both; a file uploaded alone behaves the same;
//   - a file hidden until later, or on a private environment, is so at both;
//   - an extract of 600 renamed members gives all 600 pairs, few in the answer
//     and many in a file the caller can read;
//   - the file's details say the address it answers at on each site, to someone
//     who can open it, and name no site to anyone else.
//
// "A path that matches nothing costs at most one more lookup, and repeated
// misses are not looked up each time" counts lookups, which no surface shows:
// TestMedia_AMissIsLookedUpTwiceAtMost (internal/site/sitegw) holds it, and the
// repeated miss here answers the same 404.
//
// Wire forms: manage_resource's action, reference, path, content, content_type
// and visible_from are strings and force a boolean; manage_resource get_content's
// asset_id is a string; manage_site update's media is a
// list of objects of strings; each admits one JSON form and is sent in it. A
// request to a site is an HTTP GET or HEAD naming the hostname in Host, its path
// percent-encoded as a browser encodes it. The details are read from GET
// /api/v1/resources/{id}/site-addresses, the route the portal's page calls.

const longFolder3568 = "Photographs of the Spring Harbor Festival 2019"

// site3568 is a public stage serving, at /media/, a folder an archive of
// files with names a library changes was extracted into.
type site3568 struct {
	*site2604
	lib library2591
	c   *client
}

const (
	lobby3568  = "/media/Team%20Photos/Lobby%20(front).PNG"
	stored3568 = "/media/team-photos/lobby-front.png"
)

func newSite3568(t *testing.T) *site3568 {
	t.Helper()
	w := &site3568{site2604: mediaSite2591(t), lib: newLibrary2591(t, keyOwner2604), c: connectAs(t, keyOwner2604)}
	cleanup3141(t, w.c, w.lib.folder)
	archive := issue1879Store(t, w.c, "harbor-"+unique1579()+".zip", issue1879Zip(t,
		issue1879Entry{name: "Team Photos/Lobby (front).PNG", body: "\x89PNG lobby " + strings.Repeat("pixels ", 60)},
		issue1879Entry{name: "Café Menü.txt", body: "accented"},
		issue1879Entry{name: longFolder3568 + "/Crowd.JPG", body: "crowd"},
		issue1879Entry{name: "plain.txt", body: "plain"},
	))
	out := w.c.call("manage_resource", map[string]any{"action": "extract", "reference": archive, "path": w.lib.folder})
	if asInt(out["written"]) != 4 && len(asList(out["members"])) != 4 {
		t.Fatalf("four files are filed; the extract answered %v", out)
	}
	w.c.call("manage_site", map[string]any{"command": "update", "site": w.name, "media": []map[string]any{w.lib.mount("/media/")}})
	pollUntil2518(t, func() (pageResponse, bool) {
		r := w.get(t, stored3568)
		return r, r.status == http.StatusOK
	})
	return w
}

func (w *site3568) get(t *testing.T, path string) pageResponse {
	t.Helper()
	return getMedia2591(t, w.site2604, path, nil)
}

// both waits until the original path and the stored one answer the same thing.
func (w *site3568) both(t *testing.T, what string, original, stored string, ok func(pageResponse) bool) {
	t.Helper()
	for _, p := range []string{original, stored} {
		pollUntil2518(t, func() (pageResponse, bool) {
			r := w.get(t, p)
			return r, ok(r)
		})
	}
	t.Logf("%s: %s and %s agree", what, original, stored)
}

func TestIssue3568_AFileAnswersAtItsOriginalPath(t *testing.T) {
	w := newSite3568(t)
	host := publicHost2619(w.site2604, "stage")
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		original, stored := onHost(t, host, method, lobby3568, nil, ""), onHost(t, host, method, stored3568, nil, "")
		if original.status != http.StatusOK || stored.status != http.StatusOK {
			t.Fatalf("%s: the original path answers %d and the stored one %d", method, original.status, stored.status)
		}
		if original.body != stored.body || original.header.Get("ETag") == "" || original.header.Get("ETag") != stored.header.Get("ETag") {
			t.Errorf("%s: the two differ: ETag %q and %q, %d and %d bytes", method, original.header.Get("ETag"), stored.header.Get("ETag"), len(original.body), len(stored.body))
		}
	}
	part := map[string]string{"Range": "bytes=0-3"}
	original, stored := getMedia2591(t, w.site2604, lobby3568, part), getMedia2591(t, w.site2604, stored3568, part)
	if original.status != http.StatusPartialContent || original.body != "\x89PNG" || original.body != stored.body || original.header.Get("ETag") != stored.header.Get("ETag") {
		t.Errorf("a range of the original path: %d %q, of the stored one: %d %q", original.status, original.body, stored.status, stored.body)
	}

	for path, body := range map[string]string{
		"/media/Caf%C3%A9%20Men%C3%BC.txt":                                        "accented",
		"/media/" + strings.ReplaceAll(longFolder3568, " ", "%20") + "/Crowd.JPG": "crowd",
		"/media/plain.txt": "plain",
	} {
		if r := w.get(t, path); r.status != http.StatusOK || r.body != body {
			t.Errorf("%s answers %d %q", path, r.status, r.body)
		}
	}
}

func TestIssue3568_NoOtherSpellingAnswers(t *testing.T) {
	w := newSite3568(t)
	for _, path := range []string{
		"/media/Team%20Photos/LOBBY%20(front).png",
		"/media/Team%20Photos/lobby%20(front).PNG",
		"/media/Team%20Photos%2FLobby%20(front).PNG",
		"/media/Team%20Photos/Nobody.PNG",
		"/media/Team%20Photos/Nobody.PNG", // the same miss again
		"/media/Other/..%2F..%2FTeam%20Photos/Lobby%20(front).PNG",
		"/media/Team%20Photos/Lobby%20(front).PNG%01",
	} {
		if r := w.get(t, path); r.status != http.StatusNotFound || strings.Contains(r.body, "pixels") {
			t.Errorf("%s answers %d, not a 404", path, r.status)
		}
	}
	// A proxy in front may refuse a NUL itself; nothing serves the file.
	if r := w.get(t, "/media/Team%20Photos/Lobby%20(front).PNG%00"); r.status == http.StatusOK || r.status >= http.StatusInternalServerError {
		t.Errorf("a path with a NUL answers %d", r.status)
	}
}

// fileAt3568 is the reference of a file filed under folder.
func (w *site3568) fileAt3568(t *testing.T, name string) string {
	t.Helper()
	for _, f := range folderFiles3141(t, w.c, w.lib.folder) {
		if asString(f["filename"]) == name {
			return asString(f["reference"])
		}
	}
	t.Fatalf("no file %s was filed", name)
	return ""
}

func TestIssue3568_ReplacingMovingAndDeletingChangeBoth(t *testing.T) {
	w := newSite3568(t)
	ref := w.fileAt3568(t, "lobby-front.png")
	w.c.call("manage_resource", map[string]any{"action": "replace_content", "reference": ref, "content": "second picture", "content_type": "image/png"})
	w.both(t, "replaced", lobby3568, stored3568, func(r pageResponse) bool {
		return r.status == http.StatusOK && r.body == "second picture"
	})
	gone := func(r pageResponse) bool { return r.status == http.StatusNotFound }
	id := strings.TrimPrefix(ref, "mcp:resource:")
	if status, got := rest2559(t, keyOwner2604, http.MethodPatch, "/api/v1/resources/"+id, map[string]any{"path": w.lib.folder + "-away"}); status != http.StatusOK {
		t.Fatalf("moving the file out: %d %v", status, got["_raw"])
	}
	cleanup3141(t, w.c, w.lib.folder+"-away")
	w.both(t, "moved out", lobby3568, stored3568, gone)

	crowd := "/media/" + strings.ReplaceAll(longFolder3568, " ", "%20") + "/Crowd.JPG"
	file := w.fileAt3568(t, "crowd.jpg")
	w.c.call("manage_resource", map[string]any{"action": "delete", "reference": file, "force": true})
	w.both(t, "deleted", crowd, "/media/photographs-of-the-spring-harbo/crowd.jpg", gone)
}

func TestIssue3568_AFileUploadedAloneBehavesTheSame(t *testing.T) {
	w := newSite3568(t)
	w.lib.upload(t, keyOwner2604, "team-photos", "Garden (rear) @2x.PNG", "image/png", []byte("garden"))
	w.both(t, "uploaded alone", "/media/Team%20Photos/Garden%20(rear)%20@2x.PNG", "/media/team-photos/garden-rear-2x.png", func(r pageResponse) bool {
		return r.status == http.StatusOK && r.body == "garden"
	})
	if r := w.get(t, "/media/Team%20Photos/GARDEN%20(rear)%20@2x.PNG"); r.status != http.StatusNotFound {
		t.Errorf("another spelling answers %d", r.status)
	}
}

func TestIssue3568_AHiddenOrPrivateFileStaysSoAtBothPaths(t *testing.T) {
	w := newSite3568(t)
	ref := w.fileAt3568(t, "lobby-front.png")
	w.c.call("manage_resource", map[string]any{"action": "update", "reference": ref, "visible_from": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)})
	w.both(t, "hidden", lobby3568, stored3568, func(r pageResponse) bool { return r.status == http.StatusNotFound })
	for _, path := range []string{lobby3568, stored3568, "/media/plain.txt"} {
		if r := onHost(t, w.host("dev"), http.MethodGet, path, nil, ""); r.status == http.StatusOK || strings.Contains(r.body, "pixels") {
			t.Errorf("dev is private, and an anonymous request for %s answered %d", path, r.status)
		}
	}
}

// pairs3568 is every renamed member an extract's answer gives, member to
// address, from the answer or from the file it names.
func pairs3568(t *testing.T, c *client, out map[string]any) map[string]string {
	t.Helper()
	pairs := map[string]string{}
	for _, m := range asList(out["renamed_members"]) {
		pairs[asString(m["member"])] = asString(m["address"])
	}
	file, _ := out["renamed_file"].(map[string]any)
	if file == nil {
		return pairs
	}
	ref := asString(file["reference"])
	issue1879Cleanup(t, c, ref)
	body := asString(c.call("manage_resource", map[string]any{"action": "get_content", "reference": ref})["content"])
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(rows) == 0 || !slices.Equal(rows[0], []string{"member", "address"}) {
		t.Fatalf("the file of renamed members does not read as member,address: %v %.200s", err, body)
	}
	for _, r := range rows[1:] {
		pairs[r[0]] = r[1]
	}
	return pairs
}

func TestIssue3568_AnExtractGivesEveryRenamedMember(t *testing.T) {
	c := connectAs(t, keyOwner2604)
	for _, n := range []int{60, 600} {
		folder := "acceptance-3568/" + unique1579()
		cleanup3141(t, c, folder)
		entries := make([]issue1879Entry, 0, n+1)
		entries = append(entries, issue1879Entry{name: "kept/as-it-is.txt", body: "x"})
		for i := range n {
			entries = append(entries, issue1879Entry{name: fmt.Sprintf("Set %d/Row (%04d).TXT", i%3, i), body: "x"})
		}
		archive := issue1879Store(t, c, "renamed-"+unique1579()+".zip", issue1879Zip(t, entries...))
		out := extract3141(t, c, map[string]any{"action": "extract", "reference": archive, "path": folder})
		if asInt(out["renamed"]) != n {
			t.Errorf("%d members are renamed; the answer says %v", n, out["renamed"])
		}
		pairs := pairs3568(t, c, out)
		if len(pairs) != n {
			t.Errorf("an extract of %d renamed members gives %d pairs", n, len(pairs))
		}
		if got := pairs["Set 1/Row (0001).TXT"]; !strings.HasSuffix(got, folder+"/set-1/row-0001.txt") {
			t.Errorf("Set 1/Row (0001).TXT is said to be at %q", got)
		}
		if _, listed := pairs["kept/as-it-is.txt"]; listed {
			t.Error("a member that kept its path is listed as renamed")
		}
	}
}

func TestIssue3568_TheDetailsGiveTheAddressOnEachSite(t *testing.T) {
	w := newSite3568(t)
	id := strings.TrimPrefix(w.fileAt3568(t, "lobby-front.png"), "mcp:resource:")
	status, got := rest2559(t, keyOwner2604, http.MethodGet, "/api/v1/resources/"+id+"/site-addresses", nil)
	want2559(t, "reading the file's addresses", status, http.StatusOK, got)
	served := map[string]string{}
	for _, a := range asList(got["addresses"]) {
		served[asString(a["site"])+"/"+asString(a["environment"])] = asString(a["address"])
	}
	for env, host := range map[string]string{"dev": w.host("dev"), "stage": publicHost2619(w.site2604, "stage")} {
		if at := served[w.name+"/"+env]; !strings.Contains(at, "://"+host) || !strings.HasSuffix(at, stored3568) {
			t.Errorf("%s serves the file at %q: %v", env, at, got["_raw"])
		}
	}
	if _, details := rest2559(t, keyOwner2604, http.MethodGet, "/api/v1/resources/"+id, nil); asString(details["original_filename"]) != "Lobby-front.PNG" {
		t.Errorf("the file's original name: %v", details["original_filename"])
	}
	// It is the owner's own file: someone who cannot read it is told of none.
	if status, got := rest2559(t, keyPeer2604, http.MethodGet, "/api/v1/resources/"+id+"/site-addresses", nil); status != http.StatusNotFound || strings.Contains(fmt.Sprint(got["_raw"]), w.name) {
		t.Errorf("someone who cannot read the file: %d %v", status, got["_raw"])
	}
	// A file no site serves has an empty list, not null.
	other := newLibrary2591(t, keyOwner2604).upload(t, keyOwner2604, "", "alone.txt", "text/plain", []byte("x"))
	if _, got := rest2559(t, keyOwner2604, http.MethodGet, "/api/v1/resources/"+other+"/site-addresses", nil); !strings.Contains(fmt.Sprint(got["_raw"]), `"addresses":[]`) {
		t.Errorf("a file on no site: %v", got["_raw"])
	}
}
