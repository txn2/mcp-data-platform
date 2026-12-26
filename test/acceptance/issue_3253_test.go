//go:build integration

package acceptance

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Acceptance for #3253: a content record shows on a site from one time until
// another, and before and after is nowhere on it.
//
// Wire forms: manage_resource create and update take visible_from and
// visible_until as strings holding an ISO 8601 time with a zone (Z and an
// offset, with and without seconds), and "" on an update to clear one; the
// portal's PATCH /api/v1/resources/{id} takes the same two as strings in a JSON
// body, and POST /api/v1/resources as multipart form fields. manage_site update
// takes media as a list of objects, set_environment shared_cache_seconds as a
// number. A request to a site is an HTTP GET naming the hostname in Host.

// ahead3253 is how far ahead a criterion sets a time: long enough for the site
// to be checked before it, short enough to be waited for.
const ahead3253 = 30 * time.Second

// within3253 bounds a change after its time: the minute the ticket promises.
const within3253 = time.Minute

const feed3253 = "---\n---\n<rss>{% for p in site.data.posts %}<item><title>{{ p.title }}</title><link>/posts/{{ p.slug }}/</link></item>{% endfor %}</rss>"

// files3253 is a site that lists its posts everywhere one is listed: the front
// page, the feed, the sitemap, the search index and the 404 page.
func files3253() []map[string]any {
	return append(files2955(),
		map[string]any{"path": "feed.xml", "content": feed3253},
		map[string]any{"path": "search.json", "content": "---\n---\n[{% for p in site.data.posts %}{\"title\":\"{{ p.title }}\",\"url\":\"/posts/{{ p.slug }}/\"},{% endfor %}null]"},
		map[string]any{"path": "404.html", "content": "---\n---\n<h1>not here</h1>{% for p in site.data.posts %}<a href=\"/posts/{{ p.slug }}/\">{{ p.title }}</a>{% endfor %}"},
	)
}

// timed3253 is a content site, the folder its posts are in and that folder
// served raw as media too.
type timed3253 struct {
	s   *site2604
	lib library2591
	c   *client
}

func newTimed3253(t *testing.T) *timed3253 {
	t.Helper()
	w := &timed3253{s: newSite2604(t, keyOwner2604, "acc3253-"), lib: newLibrary2591(t, keyOwner2604), c: connectAs(t, keyOwner2604)}
	w.lib.post(t, "always.json", `{"title":"Always here"}`)
	content, raw := w.lib.mount("/content/"), w.lib.mount("/raw/")
	content["content"] = true
	w.c.call("manage_site", map[string]any{"command": "update", "site": w.s.name, "media": []map[string]any{content, raw}})
	w.c.call("manage_site", map[string]any{"command": "publish", "site": w.s.name, "note": "v1", "files": files3253()})
	w.s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, w.s.name, "stage")
	w.s.promote(t, "dev", "stage")
	w.s.publicDomain(t, "stage")
	shows2955(t, w.s, "/posts/always/", "Always here")
	shows2955(t, w.s, "/raw/posts/always.json", "Always here")
	return w
}

// create files a post through manage_resource with the times given.
func (w *timed3253) create(t *testing.T, name, body string, times map[string]any) string {
	t.Helper()
	args := map[string]any{
		"action": "create", "path": w.lib.folder + "/posts", "filename": name, "display_name": name,
		"description": "Acceptance 3253", "content": body, "content_type": "application/json",
	}
	maps.Copy(args, times)
	got := w.c.call("manage_resource", args)
	id, _ := got["resource_id"].(string)
	if id == "" {
		t.Fatalf("creating %s: %v", name, got)
	}
	return id
}

// times3253 is a file as manage_resource get answers it.
func (w *timed3253) times3253(id string) map[string]any {
	got, _ := w.c.call("manage_resource", map[string]any{"action": "get", "reference": "mcp:resource:" + id})["resource"].(map[string]any)
	return got
}

func (w *timed3253) update(t *testing.T, id string, times map[string]any) map[string]any {
	t.Helper()
	args := map[string]any{"action": "update", "reference": "mcp:resource:" + id}
	maps.Copy(args, times)
	return w.c.call("manage_resource", args)
}

// db3253 is one pool for the file: the clock is read many times a second.
var db3253 = sync.OnceValue(func() *sql.DB {
	db, err := sql.Open("postgres", issue1694DevDSN())
	if err != nil {
		panic(err)
	}
	db.SetMaxOpenConns(2)
	return db
})

// clock3253 is the database's clock, which is the one a time is judged by.
func clock3253(t *testing.T) time.Time {
	t.Helper()
	var now time.Time
	if err := db3253().QueryRowContext(t.Context(), `SELECT now()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now.UTC()
}

// spelled3253 is every way a value could be written in something served.
func spelled3253(value string) []string {
	quoted, _ := json.Marshal(value)
	return []string{
		value, strings.Trim(string(quoted), `"`), html.EscapeString(value),
		url.QueryEscape(value), url.PathEscape(value),
		base64.StdEncoding.EncodeToString([]byte(value)), base64.RawURLEncoding.EncodeToString([]byte(value)),
		hex.EncodeToString([]byte(value)),
	}
}

// kept3253 is what stage's render stored: the files it serves, and what the
// next render starts from.
func (w *timed3253) kept3253(t *testing.T) (files, state string) {
	t.Helper()
	var f, st []byte
	if err := db3253().QueryRowContext(t.Context(), `SELECT r.files, r.state FROM site_environments e JOIN sites s ON s.id = e.site_id
		JOIN site_renders r ON r.id = e.render_id WHERE s.name = $1 AND e.name = 'stage'`, w.s.name).Scan(&f, &st); err != nil {
		t.Fatal(err)
	}
	return gunzip3253(t, f), gunzip3253(t, st)
}

func gunzip3253(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// rendered3253 is every address of what stage serves: the files its render
// wrote, the raw folder's, and some that are not there.
func (w *timed3253) rendered3253(t *testing.T) []string {
	t.Helper()
	files, _ := w.kept3253(t)
	var listed []struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(files), &listed); err != nil {
		t.Fatal(err)
	}
	out := []string{"", "raw/posts/always.json", "nothing/here", "_viewer/nothing"}
	for _, f := range listed {
		out = append(out, f.Path)
	}
	slices.Sort(out)
	return out
}

// nowhere3253 fails when any of the values is in anything stage serves, its
// headers included, or in what the platform stored for the environment.
func (w *timed3253) nowhere3253(t *testing.T, values ...string) {
	t.Helper()
	paths := w.rendered3253(t)
	if !slices.Contains(paths, "sitemap.xml") || !slices.Contains(paths, "feed.xml") || !slices.Contains(paths, "posts/always/index.html") {
		t.Fatalf("the search missed files the site serves: %v", paths)
	}
	files, state := w.kept3253(t)
	_, content := status2955(t, w.s, "stage")
	stored := files + state + asJSON(content)
	for _, v := range values {
		for _, form := range spelled3253(v) {
			if strings.Contains(stored, form) {
				t.Errorf("%q is in what stage's render recorded, as %q", v, form)
			}
		}
	}
	for _, p := range paths {
		r := getMedia2591(t, w.s, "/"+p, nil)
		whole := r.body
		for k, vs := range r.header {
			whole += "\n" + k + ": " + strings.Join(vs, ", ")
		}
		for _, v := range values {
			for _, form := range spelled3253(v) {
				if strings.Contains(whole, form) {
					t.Errorf("/%s serves %q, as %q", p, v, form)
				}
			}
		}
	}
}

// likeNothing3253 compares what an address answers with what one that never
// existed answers: the status, every header but the request's own, and the body.
func (w *timed3253) likeNothing3253(t *testing.T, path, never string) {
	t.Helper()
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, headers := range []map[string]string{nil, {"Range": "bytes=0-7"}, {"If-None-Match": `"x"`}} {
			got, want := onHost(t, publicHost2619(w.s, "stage"), method, path, headers, ""), onHost(t, publicHost2619(w.s, "stage"), method, never, headers, "")
			// Connection is the proxy's: it closes a connection at its thousandth request.
			for _, own := range []string{"Date", "Connection", "X-Request-Id", instanceHeader, "Traceparent", "Server-Timing"} {
				got.header.Del(own)
				want.header.Del(own)
			}
			if got.status != http.StatusNotFound || got.status != want.status || got.body != want.body || asJSON(got.header) != asJSON(want.header) {
				t.Errorf("%s %s %v tells itself from a file that never existed:\n%d %v %s\n%d %v %s", method, path, headers, got.status, got.header, got.body, want.status, want.header, want.body)
			}
		}
	}
}

// by3253 polls until done and fails past limit after at, by the database's
// clock; it answers when it was done.
func by3253(t *testing.T, at time.Time, what string, done func() bool) time.Time {
	t.Helper()
	for {
		ok, now := done(), clock3253(t)
		if ok {
			return now
		}
		if now.After(at.Add(within3253)) {
			t.Fatalf("%s: not within a minute of %s", what, at)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (w *timed3253) holds3253(t *testing.T, path, text string) bool {
	t.Helper()
	r := getMedia2591(t, w.s, path, nil)
	return r.status == http.StatusOK && strings.Contains(r.body, text)
}

// everywhere3253 are the files that list a post, and its page.
func everywhere3253(slug string) []string {
	return []string{"/", "/feed.xml", "/sitemap.xml", "/search.json", "/posts/" + slug + "/", "/raw/posts/" + slug + ".json"}
}

// Until its time a record's text, title and address are in nothing the site
// serves, and its own address answers as a file that never existed; within a
// minute after, it is in all of them. Past visible_until it is gone from all.
func TestIssue3253_ARecordIsNowhereUntilItsTimeAndGoneAfterIt(t *testing.T) {
	w := newTimed3253(t)
	mark := unique1579()
	title, slug, text := "Harbor bridge opens "+mark, "bridge-"+mark, `The ribbon is cut by "Ann" & Bo `+mark
	from := clock3253(t).Add(ahead3253)
	until := from.Add(ahead3253)
	body, _ := json.Marshal(map[string]any{"title": title, "body": text})
	id := w.create(t, slug+".json", string(body), map[string]any{"visible_from": from.Format(time.RFC3339Nano), "visible_until": until.Format(time.RFC3339Nano)})
	// Another record after it: once this one is on the site, the site has been
	// rendered with the hidden one in its folder.
	w.create(t, "after-"+mark+".json", `{"title":"After it"}`, nil)
	shows2955(t, w.s, "/posts/after-"+mark+"/", "After it")

	w.nowhere3253(t, title, slug, text)
	w.likeNothing3253(t, "/posts/"+slug+"/", "/posts/never-"+mark+"/")
	w.likeNothing3253(t, "/raw/posts/"+slug+".json", "/raw/posts/never-"+mark+".json")
	if now := clock3253(t); !now.Before(from) {
		t.Fatalf("the search took until %s, past %s: it proved nothing", now, from)
	}

	// People who can open the folder see it, marked.
	got := w.times3253(id)
	if got["visible_from"] == nil || got["visible_until"] == nil {
		t.Errorf("the file does not say its times: %v", got)
	}

	for _, p := range everywhere3253(slug) {
		if shown := by3253(t, from, p+" shows it", func() bool { return w.holds3253(t, p, slug) || w.holds3253(t, p, title) }); shown.Before(from) {
			t.Errorf("%s showed it at %s, before %s", p, shown, from)
		}
	}
	for _, p := range everywhere3253(slug) {
		by3253(t, until, p+" drops it", func() bool { return !w.holds3253(t, p, slug) && !w.holds3253(t, p, title) })
	}
	w.nowhere3253(t, title, slug, text)
	w.likeNothing3253(t, "/posts/"+slug+"/", "/posts/never-"+mark+"/")
	w.likeNothing3253(t, "/raw/posts/"+slug+".json", "/raw/posts/never-"+mark+".json")
}

// Clearing visible_from shows the record at the next render, and moving it
// later hides it again. Times survive a new version of the content.
func TestIssue3253_ClearingShowsMovingLaterHidesAndAVersionKeepsThem(t *testing.T) {
	w := newTimed3253(t)
	far := time.Now().Add(48 * time.Hour)
	id := w.create(t, "launch.json", `{"title":"Launch"}`, map[string]any{"visible_from": far.UTC().Format("2006-01-02T15:04Z07:00")})
	w.update(t, id, map[string]any{"visible_from": ""})
	shows2955(t, w.s, "/posts/launch/", "Launch")
	shows2955(t, w.s, "/raw/posts/launch.json", "Launch")

	// The portal's own route, with an offset for a zone.
	zone := time.FixedZone("", -7*3600)
	status, got := rest2559(t, keyOwner2604, http.MethodPatch, "/api/v1/resources/"+id, map[string]any{"visible_from": far.In(zone).Format(time.RFC3339), "visible_until": far.Add(time.Hour).Format(time.RFC3339)})
	want2559(t, "setting times in the portal", status, http.StatusOK, got)
	gone2955(t, w.s, "/posts/launch/")
	gone2955(t, w.s, "/raw/posts/launch.json")

	edit2955(t, id, `{"title":"Launch day"}`)
	w.c.call("manage_resource", map[string]any{
		"action": "create", "path": w.lib.folder + "/posts", "filename": "launch.json", "display_name": "launch", "description": "Acceptance 3253",
		"content": `{"title":"Launch day two"}`, "content_type": "application/json", "if_exists": "replace",
	})
	status, got = rest2559(t, keyOwner2604, http.MethodGet, "/api/v1/resources/"+id, nil)
	want2559(t, "reading the file", status, http.StatusOK, got)
	held, err := time.Parse(time.RFC3339, fmt.Sprint(got["visible_from"]))
	if err != nil || held.Unix() != far.Unix() || got["visible_until"] == nil {
		t.Errorf("a new version changed the times: %v", got["_raw"])
	}
	w.create(t, "beside.json", `{"title":"Beside"}`, nil)
	shows2955(t, w.s, "/posts/beside/", "Beside")
	w.nowhere3253(t, "Launch day", "launch")

	status, got = rest2559(t, keyOwner2604, http.MethodPatch, "/api/v1/resources/"+id, map[string]any{"visible_from": "", "visible_until": ""})
	want2559(t, "clearing both in the portal", status, http.StatusOK, got)
	if got["visible_from"] != nil || got["visible_until"] != nil {
		t.Errorf("a cleared time is still there: %v", got["_raw"])
	}
	shows2955(t, w.s, "/posts/launch/", "Launch day two")
}

// A time without a zone is refused, and so is visible_until at or before
// visible_from, whichever of the two is sent; a refusal changes nothing.
func TestIssue3253_ATimeWithoutAZoneOrOutOfOrderIsRefused(t *testing.T) {
	w := newTimed3253(t)
	id := w.create(t, "a.json", `{"title":"A"}`, map[string]any{"visible_from": "2030-01-01T09:00:00Z"})
	bad := map[string]map[string]any{
		"zone":               {"visible_until": "2031-01-01T09:00:00"},
		"visible_until":      {"visible_until": "2030-01-01T09:00:00Z"},
		"after visible_from": {"visible_until": "2029-01-01T09:00:00Z"},
		"later":              {"visible_from": "2030-01-01T09:00:00Z", "visible_until": "2030-01-01T10:00:00+02:00"},
	}
	for want, times := range bad {
		args := map[string]any{"action": "update", "reference": "mcp:resource:" + id}
		maps.Copy(args, times)
		if res, text, err := w.c.callRaw("manage_resource", args); err != nil || !res.IsError || !strings.Contains(text, "visible_") {
			t.Errorf("update with %v (%s): %v %s", times, want, err, text)
		}
		if status, got := rest2559(t, keyOwner2604, http.MethodPatch, "/api/v1/resources/"+id, times); status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(got["_raw"]), "visible_") {
			t.Errorf("PATCH with %v: %d %v", times, status, got["_raw"])
		}
	}
	for _, times := range []map[string]any{{"visible_from": "tomorrow"}, {"visible_from": "2031-01-01"}, {"visible_from": "2031-01-01T00:00:00Z", "visible_until": "2030-01-01T00:00:00Z"}} {
		args := map[string]any{"action": "create", "path": w.lib.folder + "/posts", "filename": "refused.json", "display_name": "r", "description": "Acceptance 3253", "content": "{}", "content_type": "application/json"}
		maps.Copy(args, times)
		if res, text, err := w.c.callRaw("manage_resource", args); err != nil || !res.IsError || !strings.Contains(text, "visible_") {
			t.Errorf("create with %v: %v %s", times, err, text)
		}
	}
	// A time where it would do nothing is refused, not ignored.
	if res, text, err := w.c.callRaw("manage_resource", map[string]any{"action": "replace_content", "reference": "mcp:resource:" + id, "content": "{}", "visible_from": "2031-01-01T00:00:00Z"}); err != nil || !res.IsError || !strings.Contains(text, "visible_from") {
		t.Errorf("replace_content with a time: %v %s", err, text)
	}
	got := w.times3253(id)
	if from, _ := time.Parse(time.RFC3339, fmt.Sprint(got["visible_from"])); from.UTC().Format(time.RFC3339) != "2030-01-01T09:00:00Z" || got["visible_until"] != nil {
		t.Errorf("a refused change moved the times: %v", got)
	}
}

// A page past its time goes although another record keeps the site from
// rendering cleanly: hiding never waits for a good render.
func TestIssue3253_HidingDoesNotWaitForAGoodRender(t *testing.T) {
	w := newTimed3253(t)
	second := newLibrary2591(t, keyOwner2604)
	second.folder += "-second"
	second.post(t, "second.json", `{"title":"Second"}`)
	content, more, raw := w.lib.mount("/content/"), second.mount("/more/"), w.lib.mount("/raw/")
	content["content"], more["content"] = true, true
	w.c.call("manage_site", map[string]any{"command": "update", "site": w.s.name, "media": []map[string]any{content, more, raw}})
	shows2955(t, w.s, "/posts/second/", "Second")
	mark := unique1579()
	until := clock3253(t).Add(ahead3253)
	w.create(t, "offer-"+mark+".json", `{"title":"Offer `+mark+`"}`, map[string]any{"visible_until": until.Format(time.RFC3339Nano)})
	shows2955(t, w.s, "/posts/offer-"+mark+"/", "Offer "+mark)
	shows2955(t, w.s, "/", "Offer "+mark)

	// Two content folders holding one file cannot be read as one: every render
	// of the site fails from here.
	second.post(t, "always.json", `{"title":"Always too"}`)
	pollUntil2518(t, func() (pageResponse, bool) {
		_, content := status2955(t, w.s, "stage")
		return pageResponse{body: fmt.Sprint(content)}, len(asList2955(content["failures"])) > 0
	})
	if now := clock3253(t); !now.Before(until) {
		t.Fatalf("the render failed at %s, past %s: it proved nothing", now, until)
	}
	for _, p := range everywhere3253("offer-" + mark) {
		by3253(t, until, p+" drops it", func() bool { return !w.holds3253(t, p, "offer-"+mark) && !w.holds3253(t, p, "Offer "+mark) })
	}
	w.nowhere3253(t, "Offer "+mark, "offer-"+mark)
	// What the failing render did not touch is still up.
	if !w.holds3253(t, "/posts/always/", "Always here") {
		t.Error("a page nobody hid went with it")
	}
}

// A shared cache may not keep a page past the next time anything on it
// changes, and a record's raw file is not kept past its own end.
func TestIssue3253_ACachedPageDoesNotOutliveTheNextTime(t *testing.T) {
	w := newTimed3253(t)
	w.c.call("manage_site", map[string]any{"command": "set_environment", "site": w.s.name, "environment": "stage", "shared_cache_seconds": 60})
	until := clock3253(t).Add(ahead3253)
	w.create(t, "short.json", `{"title":"Short"}`, map[string]any{"visible_until": until.Format(time.RFC3339Nano)})
	shows2955(t, w.s, "/posts/short/", "Short")
	for _, p := range []string{"/", "/posts/short/", "/feed.xml", "/raw/posts/short.json"} {
		pollUntil2518(t, func() (pageResponse, bool) {
			before := clock3253(t)
			r := getMedia2591(t, w.s, p, nil)
			var age int
			for _, d := range strings.Split(r.header.Get("Cache-Control"), ",") {
				if n, err := fmt.Sscanf(strings.TrimSpace(d), "s-maxage=%d", &age); n == 1 && err == nil && before.Add(time.Duration(age)*time.Second).After(until.Add(time.Second)) {
					return r, false
				}
			}
			return r, r.status == http.StatusOK && !strings.Contains(r.header.Get("Cache-Control"), "immutable")
		})
	}
	for _, p := range []string{"/", "/raw/posts/short.json"} {
		by3253(t, until, p+" is gone", func() bool { return !w.holds3253(t, p, "Short") })
	}
}

// However many replicas watch the time, stage's pages change once for it, and
// a render that changes nothing else does not follow.
func TestIssue3253_ReplicasChangeThePagesOnce(t *testing.T) {
	w := newTimed3253(t)
	from := clock3253(t).Add(ahead3253)
	w.create(t, "once.json", `{"title":"Once"}`, map[string]any{"visible_from": from.Format(time.RFC3339Nano)})
	render := func() string {
		var id string
		if err := db3253().QueryRowContext(t.Context(), `SELECT COALESCE(e.render_id, '') FROM site_environments e JOIN sites s ON s.id = e.site_id WHERE s.name = $1 AND e.name = 'stage'`, w.s.name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	seen := []string{render()}
	by3253(t, from, "the page shows", func() bool {
		if now := render(); now != seen[len(seen)-1] {
			seen = append(seen, now)
		}
		return w.holds3253(t, "/posts/once/", "Once")
	})
	for range 25 {
		if now := render(); now != seen[len(seen)-1] {
			seen = append(seen, now)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if len(seen) != 2 {
		t.Errorf("stage served %d renders across one time: %v", len(seen)-1, seen)
	}
}

// Times are set in the portal on the file's details: the upload form takes
// them, a listing marks the file, and the details say a site makes a page of
// it, naming the site only to someone who can open it.
func TestIssue3253_ThePortalSetsAndShowsTheTimes(t *testing.T) {
	w := newTimed3253(t)
	id := w.create(t, "seen.json", `{"title":"Seen"}`, map[string]any{"visible_from": "2030-01-01T09:00:00Z"})
	_, got := rest2559(t, keyOwner2604, http.MethodGet, "/api/v1/resources/"+id, nil)
	on, _ := got["on_sites"].(map[string]any)
	if names := fmt.Sprint(on["names"]); !strings.Contains(names, w.s.name) || got["visible_from"] == nil {
		t.Errorf("the file's details: %v", got["_raw"])
	}
	_, list := rest2559(t, keyOwner2604, http.MethodGet, "/api/v1/resources?scope=user&scope_id="+url.QueryEscape(w.lib.scopeID)+"&path="+url.QueryEscape(w.lib.folder+"/posts"), nil)
	marked := false
	for _, r := range asList(list["resources"]) {
		marked = marked || r["id"] == id && r["visible_from"] != nil
	}
	if !marked {
		t.Errorf("the folder's listing does not mark the file: %v", list["_raw"])
	}
	// A file of a folder no site makes pages from says so.
	other := newLibrary2591(t, keyOwner2604)
	plain := other.upload(t, keyOwner2604, "", "plain.json", "application/json", []byte(`{}`))
	if _, got := rest2559(t, keyOwner2604, http.MethodGet, "/api/v1/resources/"+plain, nil); got["on_sites"] != nil {
		t.Errorf("a file on no site: %v", got["_raw"])
	}
	// The form takes both, with the zone an offset.
	formed := uploadTimed3253(t, w.lib, "formed.json", map[string]string{"visible_from": "2030-01-01T09:00+01:00", "visible_until": "2030-02-01T09:00:00Z"}, http.StatusCreated)
	if formed["visible_from"] == nil || formed["visible_until"] == nil {
		t.Errorf("an upload with times: %v", formed)
	}
	if refused := uploadTimed3253(t, w.lib, "unformed.json", map[string]string{"visible_from": "2030-01-01T09:00"}, http.StatusBadRequest); !strings.Contains(fmt.Sprint(refused), "visible_from") {
		t.Errorf("an upload with a time without a zone: %v", refused)
	}
}

// uploadTimed3253 is a file uploaded through the portal's form with times.
func uploadTimed3253(t *testing.T, l library2591, name string, times map[string]string, want int) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := map[string]string{"scope": "user", "scope_id": l.scopeID, "path": l.folder + "/posts", "display_name": name, "description": "Acceptance 3253"}
	maps.Copy(fields, times)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(`{"title":"Formed"}`))
	_ = w.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL()+"/api/v1/resources", &buf) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", keyOwner2604)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	got := map[string]any{}
	_ = json.Unmarshal(raw, &got)
	if res.StatusCode != want {
		t.Fatalf("uploading %s with %v: %d %s", name, times, res.StatusCode, raw)
	}
	return got
}

// The built-in CMS guide publishes at a time with visible_from, and runs no
// schedule for it.
func TestIssue3253_TheCMSGuideUsesTheTimes(t *testing.T) {
	got := connectAs(t, keyOwner2604).call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-building-a-cms", "purpose": "Acceptance #3253: how the guide publishes at a time."})
	text := asJSON(got)
	if !strings.Contains(text, "visible_from") || strings.Contains(text, "kind=schedule") {
		t.Errorf("the guide still schedules a script to publish: %.400s", text)
	}
}
