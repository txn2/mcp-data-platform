//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3126: a site capture loads the page at the environment's
// own address, so location and relative URLs are a visitor's there, and the
// answer's drawn_at says where it was drawn; requests to the platform's
// routes still carry the environment's Origin.
//
// Wire forms: manage_site capture takes site, environment and path as
// strings, environment sent and left out; POST
// /api/v1/portal/sites/{site}/environments/{environment}/capture takes path
// as a string in a JSON body; handler_set kind=endpoint takes auth_mode as a
// string and allowed_origins as an array of strings. The page's own requests
// are GETs.

// page3126 paints the first band green at dev's address, blue at the main
// address and red anywhere else, the second green when a relative read
// answered, and the third green when the public form at the platform's
// address answered the page's Origin.
func page3126(devHost, mainHost, formURL string) string {
	return fmt.Sprintf(`<!doctype html><body style="margin:0"><div id="a" style="height:100px;background:rgb(220,0,0)"></div>
<div id="b" style="height:100px;background:rgb(220,0,0)"></div><div id="c" style="height:100px;background:rgb(220,0,0)"></div><p id="at"></p>
<script>
document.getElementById("at").textContent = location.hostname;
var host = location.hostname;
document.getElementById("a").style.background = host === %q ? "rgb(0,170,0)" : host === %q ? "rgb(0,0,200)" : "rgb(220,0,0)";
fetch("data.json").then(function(r){ return r.json(); }).then(function(j){ if (j.ok) document.getElementById("b").style.background = "rgb(0,170,0)"; });
fetch(%q).then(function(r){ if (r.ok) document.getElementById("c").style.background = "rgb(0,170,0)"; });
</script></body>`, devHost, mainHost, formURL)
}

// band3126 is the colour of a band of the picture: green, blue or red.
func band3126(got seen2949, n int) string {
	p := got.at(600, 100*n+50)
	switch {
	case p.G > 150 && p.R < 40 && p.B < 40:
		return "green"
	case p.B > 150 && p.R < 40 && p.G < 40:
		return "blue"
	default:
		return fmt.Sprintf("other %v", p)
	}
}

// TestIssue3126_EachEnvironmentIsDrawnAtItsOwnAddress: dev's capture runs at
// dev's address and prod's at the main address, each answering its own
// drawn_at; relative reads and the platform's form both answer.
func TestIssue3126_EachEnvironmentIsDrawnAtItsOwnAddress(t *testing.T) {
	admin := connect(t)
	base := issue1696PortalBase(t, admin)
	s := newSite2604(t, keyOwner2604, "acc3126-")
	owner := connectAs(t, keyOwner2604)
	origin := origin3074(t, owner, s)
	form, _ := bindForm(t, admin, "acc-3126", formFields, map[string]any{"auth_mode": "public", "allowed_origins": []string{origin, strings.Replace(origin, s.host("dev"), s.host(""), 1)}})
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": page3126(s.host("dev"), s.host(""), base+"/endpoints/"+form+"/")},
		{"path": "data.json", "content": `{"ok":true}`},
	}})
	s.promote(t, "dev", "prod")

	for _, c := range []struct {
		args       map[string]any
		host, band string
	}{
		{map[string]any{"site": s.name, "path": "/"}, s.host("dev"), "green"},
		{map[string]any{"site": s.name, "environment": "prod", "path": "/"}, s.host(""), "blue"},
	} {
		got, refusal := capture2949(t, owner, c.args)
		if refusal != "" {
			t.Fatalf("%v: %s", c.args, refusal)
		}
		at := asString(got.out["drawn_at"])
		if !strings.HasPrefix(at, "https://"+c.host) || !strings.HasSuffix(at, "/") {
			t.Errorf("%s: drawn_at is %q", c.host, at)
		}
		if b := band3126(got, 0); b != c.band {
			t.Errorf("%s: the page's location.hostname is not the environment's: band %s", c.host, b)
		}
		if band3126(got, 1) != "green" || band3126(got, 2) != "green" || got.failed() != "[]" {
			t.Errorf("%s: a relative read or the platform's form did not answer: %s %s, failed %s", c.host, band3126(got, 1), band3126(got, 2), got.failed())
		}
	}

	status, out := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/"})
	want2559(t, "capturing in the portal", status, http.StatusOK, out)
	if at := asString(out["drawn_at"]); !strings.HasPrefix(at, "https://"+s.host("dev")) {
		t.Errorf("the portal's capture says it was drawn at %q", at)
	}
}
