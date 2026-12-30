//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Acceptance for #3706: a site's thumbnail is the picture `capture` takes of its
// home page. A call that fails does not stop it, a redirect inside the site is
// followed and one to another site is not; a failure is tried again without a
// new release, at a limited rate, and those of the version before are tried
// after the upgrade; an environment without a picture shows the one another
// environment has of the same release; and whoever manages the site can have it
// drawn again from the card (ui/e2e/site-preview).
//
// Wire forms: manage_site takes command, site and note as strings and files as
// a list of objects of strings; manage_application takes strings; the tile
// routes take the site and the environment in their path and no body.

// failing3706 answers 500 while MODE is down.
const failing3706 = `def handle(req):
    """Fails while MODE is down."""
    if platform.env("MODE", default="up") == "down":
        fail("down")
    return {"json": {"ok": True}}
`

// files3706 is what manage_site publish takes: pairs of a path and its content.
func files3706(pairs ...string) []map[string]any {
	var out []map[string]any
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, map[string]any{"path": pairs[i], "content": pairs[i+1]})
	}
	return out
}

func publish3706(t *testing.T, s *site2604, files []map[string]any) {
	t.Helper()
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "acceptance", "files": files})
}

// calling3706 is a site whose page calls an endpoint of its application, which
// answers 500 in dev.
func calling3706(t *testing.T, prefix string) *site2604 {
	t.Helper()
	admin := connectFor(t, 5*time.Minute)
	name := prefix + "app-" + unique1579()
	admin.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{"name": name, "description": "Acceptance #3706", "environments": []string{"dev", "prod"}})
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": name})
	})
	ep := endpointName("acc-3706")
	id := saveEndpointScript(t, admin, ep, failing3706, sample2696)
	bindEndpoint(t, admin, ep, "", map[string]any{"endpoint": ep, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}})
	admin.application(map[string]any{"command": "add_part", "application": name, "kind": "script", "part_id": id})
	admin.application(map[string]any{"command": "set_variable", "application": name, "variable": "MODE", "value": "down", "environment": "dev"})
	admin.application(map[string]any{"command": "release", "application": name, "note": "dev"})
	s := newSite2604(t, keyAdmin2604, prefix)
	admin.application(map[string]any{"command": "add_part", "application": name, "kind": "site", "part_id": s.name + "/dev"})
	r := endpointRequest(t, admin.base, http.MethodGet, "/environments/dev/endpoints/"+ep+"/", bearer(admin.apiKey), "")
	if r.status != http.StatusInternalServerError {
		t.Fatalf("the endpoint answers %d, not the 500 this is about", r.status)
	}
	publish3706(t, s, files3706("index.html", fmt.Sprintf(`<!doctype html><h1>Orders</h1><script>fetch("/endpoints/%s/")</script>`, ep)))
	return s
}

func TestIssue3706_APageWhoseEndpointFailsHasAThumbnail(t *testing.T) {
	s := calling3706(t, "acc3706-fails-")
	if status := tile2658(t, s, s.key, "dev", http.StatusOK); status != http.StatusOK {
		t.Errorf("the tile answers %d; recorded: %v", status, envOf2664(t, s, "dev")["tile_failure"])
	}
}

func TestIssue3706_ARedirectInsideTheSiteIsFollowed(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "acc3706-inside-")
	publish3706(t, s, files3706("news/index.html", "<!doctype html><h1>News</h1>", "_redirects", "/ /news/ 302\n"))
	if status := tile2658(t, s, s.key, "dev", http.StatusOK); status != http.StatusOK {
		t.Errorf("the tile answers %d; recorded: %v", status, envOf2664(t, s, "dev")["tile_failure"])
	}
}

// row3706 is what is recorded of an environment's tile.
type row3706 struct {
	key, failure    string
	renderer, tries int
	again           float64
	leased          bool
}

func tileRow3706(t *testing.T, s *site2604, env string) row3706 {
	t.Helper()
	var r row3706
	// Asked again and again, so its connection is given back at once.
	db, err := sql.Open("postgres", issue1694DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	err = db.QueryRowContext(t.Context(), `
		SELECT t.tile_key, t.failure, t.renderer, t.tries, COALESCE(extract(epoch FROM t.retry_at - now()), 0), COALESCE(t.lease_until > now(), FALSE)
		  FROM site_tiles t JOIN sites s ON s.id = t.site_id WHERE s.name = $1 AND t.environment = $2`, s.name, env).
		Scan(&r.key, &r.failure, &r.renderer, &r.tries, &r.again, &r.leased)
	if err != nil {
		t.Fatalf("reading %s's tile row: %v", env, err)
	}
	return r
}

// failed3706 waits for env's failure to be recorded and answers it.
func failed3706(t *testing.T, s *site2604, env string) string {
	t.Helper()
	var said string
	pollUntil(t, "a recorded failure of "+env, 3*time.Minute, func() (bool, string) {
		said, _ = envOf2664(t, s, env)["tile_failure"].(string)
		return said != "", "none yet"
	})
	return said
}

// TestIssue3706_ARedirectToAnotherSiteIsNotFollowed: the page it leads to is
// never asked for, the reason is recorded, and it is left alone for a quarter
// of an hour rather than tried in a loop.
func TestIssue3706_ARedirectToAnotherSiteIsNotFollowed(t *testing.T) {
	var asked atomic.Int64
	l, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	away := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = io.WriteString(w, "<h1>elsewhere</h1>")
	})}
	go func() { _ = away.Serve(l) }()
	t.Cleanup(func() { _ = away.Close() })
	_, port, _ := net.SplitHostPort(l.Addr().String())

	s := newSite2604(t, keyAdmin2604, "acc3706-away-")
	publish3706(t, s, files3706("index.html", fmt.Sprintf(`<!doctype html><script>location.replace("http://host.docker.internal:%s/")</script>`, port)))
	if said := failed3706(t, s, "dev"); !strings.Contains(said, "another website") {
		t.Errorf("the recorded failure is %q", said)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the other website was asked %d times", n)
	}
	first := tileRow3706(t, s, "dev")
	if first.key != "" || first.tries != 1 || first.again < 12*60 || first.again > 15*60 {
		t.Errorf("recorded: %+v, want no picture and the next try in 15 minutes", first)
	}
	time.Sleep(45 * time.Second)
	if now := tileRow3706(t, s, "dev"); now.tries != 1 || now.leased {
		t.Errorf("45 seconds later it was tried again: %+v", now)
	}
	if status, _ := s.rest(t, s.key, http.MethodGet, "/environments/dev/tile", nil); status != http.StatusNotFound {
		t.Errorf("the tile answers %d", status)
	}

	// Its time comes, and it is tried once more, then waits longer.
	if _, err := devDB(t).ExecContext(t.Context(), `UPDATE site_tiles t SET retry_at = now() FROM sites s WHERE s.id = t.site_id AND s.name = $1`, s.name); err != nil {
		t.Fatal(err)
	}
	pollUntil(t, "a second try", 2*time.Minute, func() (bool, string) {
		r := tileRow3706(t, s, "dev")
		return r.tries == 2 && r.again > 50*60, fmt.Sprintf("%+v", r)
	})
}

// TestIssue3706_AnEnvironmentShowsThePictureOfTheSameRelease: prod has none of
// its own and shows dev's to whoever may open both.
func TestIssue3706_AnEnvironmentShowsThePictureOfTheSameRelease(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "acc3706-same-")
	s.publish(t, s.key, "one")
	agentsMayPromote2643(t, s.name, "prod")
	s.promote(t, "dev", "prod")
	for _, env := range []string{"dev", "prod"} {
		if status := tile2658(t, s, s.key, env, http.StatusOK); status != http.StatusOK {
			t.Fatalf("%s's tile answers %d", env, status)
		}
	}
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	// As if prod's could not be drawn: its row says so, and that it is not due.
	own := tileRow3706(t, s, "prod").key
	if _, err := devDB(t).ExecContext(t.Context(), `UPDATE site_tiles t SET tile_key = '', failure = 'acceptance', retry_at = now() + interval '1 hour' FROM sites s WHERE s.id = t.site_id AND s.name = $1 AND t.environment = 'prod'`, s.name); err != nil {
		t.Fatal(err)
	}
	if status, _ := s.rest(t, s.key, http.MethodGet, "/environments/prod/tile", nil); status != http.StatusOK {
		t.Errorf("prod's tile answers %d while dev has a picture of the same release", status)
	}
	if status, _ := s.rest(t, keyPeer2604, http.MethodGet, "/environments/prod/tile", nil); status != http.StatusNotFound {
		t.Errorf("a person who may not open dev is given its picture: %d", status)
	}
	if status, got := s.rest(t, keyPeer2604, http.MethodPost, "/environments/prod/tile", nil); status != http.StatusForbidden {
		t.Errorf("a person who only views the site asks for a new picture: %d %v", status, got["_raw"])
	}
	if status, got := s.rest(t, s.key, http.MethodPost, "/environments/prod/tile", nil); status != http.StatusNoContent {
		t.Fatalf("asking for a new picture: %d %v", status, got["_raw"])
	}
	pollUntil(t, "prod's own picture", 2*time.Minute, func() (bool, string) {
		r := tileRow3706(t, s, "prod")
		return r.key == own && r.failure == "", fmt.Sprintf("%+v", r)
	})
	if status, _ := s.rest(t, keyPeer2604, http.MethodGet, "/environments/prod/tile", nil); status != http.StatusOK {
		t.Errorf("prod's own picture answers %d", status)
	}
}

// TestIssue3706_FailuresOfTheVersionBeforeAreDrawn: v1.200.2 records under
// renderer 4 and spends five attempts.
func TestIssue3706_FailuresOfTheVersionBeforeAreDrawn(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "acc3706-before-")
	s.publish(t, s.key, "one")
	if status := tile2658(t, s, s.key, "dev", http.StatusOK); status != http.StatusOK {
		t.Fatalf("dev's tile answers %d", status)
	}
	if _, err := devDB(t).ExecContext(t.Context(), `
		UPDATE site_tiles t SET renderer = 4, attempt_renderer = 4, tile_key = '', attempts = 5, failure = 'the release has no index.html at its root to draw', drawn_at = NULL
		  FROM sites s WHERE s.id = t.site_id AND s.name = $1`, s.name); err != nil {
		t.Fatal(err)
	}
	pollUntil(t, "a picture", 2*time.Minute, func() (bool, string) {
		r := tileRow3706(t, s, "dev")
		return r.key != "" && r.failure == "" && r.renderer > 4, fmt.Sprintf("%+v", r)
	})
}

// gate3706 is the way to the stack's renderer, open or shut.
type gate3706 struct {
	at   string
	open atomic.Bool
	mu   sync.Mutex
	held []net.Conn
}

func newGate3706(t *testing.T) *gate3706 {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &gate3706{at: "http://" + l.Addr().String()}
	t.Cleanup(func() {
		_ = l.Close()
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, c := range g.held {
			_ = c.Close()
		}
	})
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", "127.0.0.1:"+rendererPort3706())
			if !g.open.Load() || err != nil {
				_ = in.Close()
				if err == nil {
					_ = out.Close()
				}
				continue
			}
			g.mu.Lock()
			g.held = append(g.held, in, out)
			g.mu.Unlock()
			go func() { _, _ = io.Copy(out, in); _ = out.Close() }()
			go func() { _, _ = io.Copy(in, out); _ = in.Close() }()
		}
	}()
	return g
}

// TestIssue3706_ATileMissedWhileTheRendererWasDownIsDrawnOnceItIsBack: this
// tree's platform, with the way to its renderer shut and then opened.
func TestIssue3706_ATileMissedWhileTheRendererWasDownIsDrawnOnceItIsBack(t *testing.T) {
	g := newGate3706(t)
	config := strings.NewReplacer(
		"thumbnails:\n  enabled: false", "thumbnails:\n  enabled: true\n  renderer_url: \""+g.at+"\"",
		"  typecheck:\n    dir: \"%s\"\n    compile_cache: %t\n", "  typecheck:\n    enabled: false\n",
	).Replace(issue2833Config)
	p := startPlatform(t, fmt.Sprintf(config, deployment2833(t), devS3Port2616()))
	p.serving(t, 3*time.Minute)
	c := connectAtFor(t, p.base, "acceptance-2833-key", 10*time.Minute)
	c.call("manage_site", map[string]any{"command": "create", "name": "down", "description": "Acceptance #3706"})
	c.call("manage_site", map[string]any{"command": "publish", "site": "down", "note": "one", "files": files3706("index.html", "<h1>one</h1>")})
	tile := func() int {
		status, _ := restOn2559(t, p.base, "acceptance-2833-key", http.MethodGet, portal2559+"/"+url.PathEscape("down")+"/environments/dev/tile", nil)
		return status
	}
	time.Sleep(30 * time.Second)
	if status := tile(); status != http.StatusNotFound {
		t.Fatalf("with no renderer the tile answers %d", status)
	}
	g.open.Store(true)
	pollUntil(t, "the tile", 5*time.Minute, func() (bool, string) {
		status := tile()
		return status == http.StatusOK, fmt.Sprint(status)
	})
}

// TestIssue3706_TheCardCreatesThePreviewAgain: from a card that has none, and
// from the menu of one that has, without a reload.
func TestIssue3706_TheCardCreatesThePreviewAgain(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "acc3706-card-")
	s.publish(t, s.key, "one")
	if status := tile2658(t, s, s.key, "dev", http.StatusOK); status != http.StatusOK {
		t.Fatalf("dev's tile answers %d", status)
	}
	if _, err := devDB(t).ExecContext(t.Context(), `UPDATE site_tiles t SET tile_key = '', failure = 'acceptance', retry_at = now() + interval '1 hour' FROM sites s WHERE s.id = t.site_id AND s.name = $1`, s.name); err != nil {
		t.Fatal(err)
	}
	playwright3706(t, "site-preview", "the card creates the preview again", "SITE_NAME="+s.name)
}
