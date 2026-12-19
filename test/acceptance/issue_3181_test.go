//go:build integration

package acceptance

import (
	"fmt"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Issue #3181: egress.deny_cidrs lists address ranges no fetch the platform
// makes reaches, whatever an allow list says. The util connection's criteria
// run against a platform of their own, started with a list that holds an
// address this suite answers on, so "nothing connects" is read from the
// server that was not asked. The document, the specification and the portal's
// criteria run on the dev stack, whose list is dev/platform.yaml's
// documentation ranges.
//
// Wire forms: api_invoke_endpoint's body is sent as an object and as a string
// of JSON for every refused address; its connection, method, path and purpose
// are strings. save_asset's content and content_type are strings. The
// catalog's spec route takes a JSON object, its source_url a string;
// system/info is a GET. The started processes read deny_cidrs as a list of
// strings.

// issue3181Config is a deployment over the dev database. The util connection
// may fetch from loopback and from the documentation range, and the deny list
// holds IPv4 loopback, that range, and the ranges of a public name; the
// first %s is that name's ranges, the second the database.
const issue3181Config = `
server:
  name: acceptance-3181
  transport: http
  address: "%%s"
auth:
  api_keys:
    enabled: true
    keys:
      - key: "acceptance-3181-key"
        name: "acceptance"
        email: "acceptance-3181@example.com"
        roles: ["admin"]
personas:
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
apigateway:
  util_connection:
    allow_private_cidrs: ["127.0.0.0/8", "::1/128", "203.0.113.0/24"]
egress:
  deny_cidrs: [%s]
database:
  dsn: "%s"
scripts:
  worker:
    enabled: false
notifications:
  enabled: false
thumbnails:
  enabled: false
`

const (
	denied3181 = "address range refused by this deployment"
	// publicName3181 is a public name; its addresses are put in the list.
	publicName3181 = "example.com"
)

// nameRanges3181 is the ranges publicName3181's addresses are in, wide enough
// that a second lookup answering another of its addresses stays inside.
func nameRanges3181(t *testing.T) []string {
	t.Helper()
	addrs, err := net.DefaultResolver.LookupNetIP(t.Context(), "ip", publicName3181)
	if err != nil || len(addrs) == 0 {
		t.Fatalf("looking up %s: %v", publicName3181, err)
	}
	var out []string
	for _, a := range addrs {
		a = a.Unmap()
		bits := 32
		if a.Is4() {
			bits = 12
		}
		p, err := a.Prefix(bits)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p.String())
	}
	return out
}

// listen3181 is a server on one loopback address, with how often it was
// connected to.
func listen3181(t *testing.T, addr string, h http.Handler) (string, *atomic.Int64) {
	t.Helper()
	l, err := net.Listen("tcp", addr) //nolint:noctx // a loopback listener
	if err != nil {
		t.Fatalf("listening on %s: %v", addr, err)
	}
	var connected atomic.Int64
	srv := httptest.NewUnstartedServer(h)
	_ = srv.Listener.Close()
	srv.Listener = l
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			connected.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL, &connected
}

// fetch3181 asks the util connection for a URL with the body in both forms,
// and hands each answer's text to check.
func fetch3181(t *testing.T, c *client, target string, check func(form, text string, isError bool)) {
	t.Helper()
	for form, body := range bodyForms(t, map[string]any{"url": target}) {
		res, text, err := c.callRaw("api_invoke_endpoint", map[string]any{
			"connection": "util", "method": "POST", "path": "/util/fetch", "body": body,
			"purpose": "Acceptance for #3181: fetching an address the deployment refuses, and one it does not.",
		})
		if err != nil {
			t.Fatalf("api_invoke_endpoint of %s (%s): %v", target, form, err)
		}
		check(form, text, res.IsError)
	}
}

// TestIssue3181_ARefusedRangeIsNeverConnectedTo: an address in the list, a
// name resolving into it, an allowed URL redirecting into it, the IPv4-mapped
// form of it, and a range an allow list holds too are refused through the
// real client; nothing connects, and the refusal names no range and no
// setting. An address outside the list is fetched as before.
func TestIssue3181_ARefusedRangeIsNeverConnectedTo(t *testing.T) {
	denied, connected := listen3181(t, "127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("the refused server answered"))
	}))
	allowed, _ := listen3181(t, "[::1]:0", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/into" {
			http.Redirect(w, r, denied+"/report.csv", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("allowed-3181"))
	}))
	// The refused server answers this suite, so no connection below means it
	// was not dialed.
	self, err := http.Get(denied) //nolint:noctx,gosec // the suite's own listener
	if err != nil {
		t.Fatal(err)
	}
	_ = self.Body.Close()
	http.DefaultClient.CloseIdleConnections()
	before := connected.Load()

	named := nameRanges3181(t)
	ranges := append([]string{"127.0.0.0/8", "203.0.113.0/24"}, named...)
	p := startPlatform(t, fmt.Sprintf(issue3181Config, `"`+strings.Join(ranges, `", "`)+`"`, issue1694DevDSN()))
	p.serving(t, 90*time.Second)
	c := connectAt(t, p.base, "acceptance-3181-key")

	port := denied[strings.LastIndex(denied, ":"):]
	for what, target := range map[string]string{
		"an address in the range and in the allow list": denied + "/report.csv",
		"the IPv4-mapped form":                          "http://[::ffff:127.0.0.1]" + port + "/report.csv",
		"a name resolving into the range":               "http://localhost" + port + "/report.csv",
		"a public name resolving into the range":        "https://" + publicName3181 + "/",
		"an allowed URL redirecting into the range":     allowed + "/into",
		"a public address in the range":                 "http://203.0.113.7/report.csv",
	} {
		fetch3181(t, c, target, func(form, text string, _ bool) {
			if !strings.Contains(text, denied3181) || !strings.Contains(text, "403") {
				t.Errorf("%s (%s) was not refused: %s", what, form, text)
			}
			for _, says := range append([]string{"deny_cidrs", "allow_private_cidrs", "127.0.0.0/8", "203.0.113.0/24"}, named...) {
				if strings.Contains(text, says) {
					t.Errorf("%s (%s): the refusal says %q: %s", what, form, says, text)
				}
			}
		})
	}
	if got := connected.Load(); got != before {
		t.Errorf("the refused address was connected to %d times", got-before)
	}
	fetch3181(t, c, allowed+"/ok", func(form, text string, isError bool) {
		if isError || !strings.Contains(text, "allowed-3181") {
			t.Errorf("an address outside the list (%s): %s", form, text)
		}
	})
}

// TestIssue3181_WithNoListAFetchIsAsBefore: with no egress section the same
// allow list admits the address, and no address is refused under the new
// class.
func TestIssue3181_WithNoListAFetchIsAsBefore(t *testing.T) {
	open, _ := listen3181(t, "127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("open-3181"))
	}))
	p := startPlatform(t, fmt.Sprintf(issue3181Config, "", issue1694DevDSN()))
	p.serving(t, 90*time.Second)
	c := connectAt(t, p.base, "acceptance-3181-key")
	fetch3181(t, c, open, func(form, text string, isError bool) {
		if isError || !strings.Contains(text, "open-3181") {
			t.Errorf("an allowed private address with no list (%s): %s", form, text)
		}
	})
	fetch3181(t, c, "http://10.255.255.1/", func(form, text string, _ bool) {
		if !strings.Contains(text, "403") || strings.Contains(text, denied3181) {
			t.Errorf("a private address with no list (%s): %s", form, text)
		}
	})
	status, info := restOn2559(t, p.base, "acceptance-3181-key", http.MethodGet, "/api/v1/admin/system/info", nil)
	if got, ok := info["egress_deny_cidrs"].([]any); status != http.StatusOK || !ok || len(got) != 0 {
		t.Errorf("no list reads %d %v, want an empty list", status, info["egress_deny_cidrs"])
	}
}

// TestIssue3181_ABadEntryStopsTheStart: an entry that is not a range stops
// the process, which names the entry.
func TestIssue3181_ABadEntryStopsTheStart(t *testing.T) {
	for _, bad := range []string{"203.0.113.0/33", "office-network", "203.0.113.7"} {
		p := startPlatform(t, fmt.Sprintf(issue3181Config, `"203.0.113.0/24", "`+bad+`"`, issue1694DevDSN()))
		out := p.exited(t, 90*time.Second)
		if !strings.Contains(out, "egress.deny_cidrs") || !strings.Contains(out, bad) {
			t.Errorf("the start did not name %q:\n%s", bad, out)
		}
	}
}

// denials3181 waits for egress_blocked_total{reason="denied"} to pass a count.
func denials3181(t *testing.T, before float64) {
	t.Helper()
	waitFor(t, `egress_blocked_total{reason="denied"}`, func() (bool, string) {
		now := metricSeries(scrapeRaw(t), "egress_blocked_total", map[string]string{"reason": "denied"})
		return now > before, fmt.Sprintf("%v, was %v", now, before)
	})
}

// TestIssue3181_ADocumentIsDrawnWithoutARefusedFile: a document loading a
// file from a refused range gets its tile without the file, and the refusal
// is counted under the new class.
func TestIssue3181_ADocumentIsDrawnWithoutARefusedFile(t *testing.T) {
	c := connectFor(t, 2*tileWait1787)
	before := metricSeries(scrapeRaw(t), "egress_blocked_total", map[string]string{"reason": "denied"})
	id := saveAsset1787(t, c, "text/html", `<!DOCTYPE html><html><body style="margin:0;background:#1d4ed8;height:100vh">
<img src="https://203.0.113.9/chart-3181.png" alt=""></body></html>`)
	awaitAssetTile1787(t, c, id, false)
	img := tile1787(t, c, "/api/v1/portal/assets/"+id, "")
	if got := share1787(img, img.Bounds(), color.RGBA{R: 0x1d, G: 0x4e, B: 0xd8}, 12); got < 0.9 {
		t.Errorf("the document's own page covers %.1f%% of the tile: it was not drawn", 100*got)
	}
	denials3181(t, before)
}

// TestIssue3181_ASpecificationInTheRangeIsRefused: a catalog's specification
// is not fetched from a refused range, and the refusal names no range.
func TestIssue3181_ASpecificationInTheRangeIsRefused(t *testing.T) {
	c := connect(t)
	id := "acc-3181-" + strings.ToLower(unique1579())
	if status := c.restJSON(http.MethodPost, "/api/v1/admin/api-catalogs", map[string]any{
		"id": id, "name": id, "display_name": "Acceptance 3181", "description": "Refused ranges.",
	}); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("creating the catalog: %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/admin/api-catalogs/"+id, http.NoBody) })
	before := metricSeries(scrapeRaw(t), "egress_blocked_total", map[string]string{"reason": "denied"})
	for _, host := range []string{"203.0.113.9", "[2001:db8:40::9]", "[::ffff:203.0.113.9]"} {
		status, out := c.rest(http.MethodPut, "/api/v1/admin/api-catalogs/"+id+"/specs/s", jsonBody(t, map[string]any{
			"source_kind": "url", "source_url": "https://" + host + "/openapi.json",
		}))
		text := fmt.Sprint(out)
		if status < http.StatusBadRequest || !strings.Contains(text, "denied") {
			t.Errorf("a specification at %s: %d %s", host, status, text)
		}
		if strings.Contains(text, "203.0.113.0/24") || strings.Contains(text, "2001:db8:40::/48") {
			t.Errorf("a specification at %s: the refusal names the range: %s", host, text)
		}
	}
	denials3181(t, before)
}

// TestIssue3181_AnAdministratorReadsTheList: Admin > Settings > Refused
// addresses reads the ranges in force from system/info, which no one else may
// read.
func TestIssue3181_AnAdministratorReadsTheList(t *testing.T) {
	status, info := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/admin/system/info", nil)
	if got := fmt.Sprint(info["egress_deny_cidrs"]); status != http.StatusOK || got != "[203.0.113.0/24 2001:db8:40::/48]" {
		t.Errorf("the administrator reads %d %s", status, got)
	}
	status, out := rest2559(t, devPeerAPIKey, http.MethodGet, "/api/v1/admin/system/info", nil)
	if status < http.StatusBadRequest || strings.Contains(fmt.Sprint(out), "203.0.113") {
		t.Errorf("someone who is no administrator reads %d %v", status, out)
	}
}
