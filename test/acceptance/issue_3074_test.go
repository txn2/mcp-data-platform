//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3074: a page captured on demand loads the forms and the
// endpoint reads at the platform's own address, every write refused and as no
// one, and says why it did not load anything else there; a tile still draws
// an embedded form as its card and runs none of its script.
//
// Wire forms: manage_site capture takes site and path as strings;
// manage_asset capture takes asset_id as a string and steps as a list of
// objects ({"wait_for": "#ready"}), and left out; handler_set kind=endpoint
// takes auth_mode as a string and allowed_origins as an array of strings;
// POST /api/v1/portal/sites/{site}/environments/{environment}/capture takes
// path as a string in a JSON body. The captured page's own requests are GETs
// of the platform's address.

const purpose3074 = "Acceptance #3074: a captured page loads the platform's forms."

// declined3074 is how a capture names a platform request it does not make.
const declined3074 = "not loaded by a capture"

// origin3074 is the origin people reach the site's dev environment at, as
// manage_site get reports it: what a browser there sends as its Origin.
func origin3074(t *testing.T, c *client, s *site2604) string {
	t.Helper()
	addrs, _ := c.call("manage_site", map[string]any{"command": "get", "site": s.name})["addresses"].(map[string]any)
	raw, _ := addrs["dev"].(string)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		t.Fatalf("dev has no address to send as the page's origin: %q", raw)
	}
	return u.Scheme + "://" + u.Host
}

// publish3074 publishes page as the site's index, as the site's owner.
func publish3074(t *testing.T, s *site2604, page string) {
	t.Helper()
	connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{{"path": "index.html", "content": page}}})
}

// painted3074 is a page that runs script and paints itself green when it
// sets ok, red otherwise.
func painted3074(script string) string {
	return `<!doctype html><html><body style="margin:0;background:rgb(220,0,0)"><div id="said"></div><script>
(async function(){ var ok = false; try {` + script + `} catch (e) { document.getElementById("said").textContent = String(e); }
document.body.style.background = ok ? "rgb(0,170,0)" : "rgb(220,0,0)"; })();</script></body></html>`
}

// green3074 reports whether the capture's picture is the page painted green.
func green3074(got seen2949) bool {
	p := got.at(600, 400)
	return p.G > 150 && p.R < 40
}

// failedEntries3074 is the answer's failed list as JSON objects.
func failedEntries3074(v any) []map[string]any {
	list, _ := v.([]any)
	out := []map[string]any{}
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// TestIssue3074_ASitePageLoadsAPublicFormAtThePlatformsAddress: a site page
// that fetches a public form's endpoint at the platform's address is drawn
// with the form's labels and lists nothing as failed, through manage_site
// and through the portal's route.
func TestIssue3074_ASitePageLoadsAPublicFormAtThePlatformsAddress(t *testing.T) {
	admin := connect(t)
	base := issue1696PortalBase(t, admin)
	s := newSite2604(t, keyOwner2604, "acc3074-form-")
	origin := origin3074(t, connectAs(t, keyOwner2604), s)
	form, _ := bindForm(t, admin, "acc-3074", formFields, map[string]any{"auth_mode": "public", "allowed_origins": []string{origin}})
	publish3074(t, s, painted3074(`
var r = await fetch("`+base+`/endpoints/`+form+`/");
var labels = ((await r.json()).spec.fields || []).map(function(f){ return f.label || ""; });
document.getElementById("said").textContent = labels.join(", ");
ok = r.ok && labels.indexOf("Email") >= 0;`))

	got, refusal := capture2949(t, connectAs(t, keyOwner2604), map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if !green3074(got) || got.failed() != "[]" {
		t.Errorf("the page did not draw the form's labels, or listed what failed: %v", got.out)
	}

	status, out := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/"})
	want2559(t, "capturing in the portal", status, http.StatusOK, out)
	if f := failedEntries3074(out["failed"]); len(f) != 0 {
		t.Errorf("the portal's capture lists what failed: %v", f)
	}
}

// TestIssue3074_AnAssetEmbeddingAFormIsCapturedWithItsFields: an HTML asset
// framing a form is captured with the form's page loaded (its endpoint is
// asked for the fields) after a wait_for step, while its tiles, light and
// dark, draw the card and ask the endpoint nothing.
func TestIssue3074_AnAssetEmbeddingAFormIsCapturedWithItsFields(t *testing.T) {
	c := connectFor(t, 3*tileWait1787)
	form, _ := bindForm(t, c, "acc-3074-asset", formFields, map[string]any{"auth_mode": "public"})
	start := endpointRequests2431(t, form)
	id := saveFormAsset2431(t, c, "text/html", `<!doctype html><html><body style="margin:0"><p id="ready">Tell us</p>
<iframe src="mcp:form:`+form+`" style="width:100%;height:600px;border:0"></iframe></body></html>`, form)
	awaitAssetTile1787(t, c, id, false)
	awaitAssetTile1787(t, c, id, true)
	if tiles := endpointRequests2431(t, form); tiles != start {
		t.Errorf("drawing the tiles asked the form's endpoint %v times", tiles-start)
	}

	for _, args := range []map[string]any{{"asset_id": id, "steps": []any{map[string]any{"wait_for": "#ready"}}}, {"asset_id": id}} {
		before := endpointRequests2431(t, form)
		got, refusal := capture2980(t, c, args)
		if refusal != "" {
			t.Fatalf("%v: %s", args, refusal)
		}
		if pics := got.pictures(); len(pics) != 1 || len(failedEntries3074(pics[0]["failed"])) != 0 {
			t.Errorf("%v: the form's page did not load: %v", args, got.out)
		}
		asked := before
		for deadline := time.Now().Add(30 * time.Second); asked == before && time.Now().Before(deadline); time.Sleep(time.Second) {
			asked = endpointRequests2431(t, form)
		}
		if asked == before {
			t.Errorf("%v: the form's page never asked its endpoint for its fields", args)
		}
	}
}

// TestIssue3074_AFormWhoseSpecWritesIsRefusedTheWrite: a form whose
// form_spec makes a POST is refused it in a capture, stores nothing, and its
// failed entry names the refused call and nothing the script said.
func TestIssue3074_AFormWhoseSpecWritesIsRefusedTheWrite(t *testing.T) {
	const argument = "acc3074-argument"
	admin := connect(t)
	base := issue1696PortalBase(t, admin)
	conn := createMultiSpecConnection(t, admin)
	s := newSite2604(t, keyOwner2604, "acc3074-write-")
	origin := origin3074(t, connectAs(t, keyOwner2604), s)
	name := endpointName("acc-3074-writes")
	admin.saveScript(map[string]any{"command": "create", "name": name, "source": `
def form_spec(req):
    """Writes before it answers its fields."""
    platform.call("api_invoke_endpoint", {"connection": "` + conn + `", "operation_id": "echo", "body": {"q": "` + argument + `"}, "purpose": "` + purpose3074 + `"})
    return {"fields": [{"name": "email", "type": "email", "required": True, "label": "Email"}], "confirmation": "Thanks."}

def form_submit(req, values):
    """Accepts every submission."""
    return None

def main():
    """Drafts the spec."""
    platform.result({"fields": len(form_spec({"query": {}, "caller": None})["fields"])})
`}, nil)
	out := bindEndpoint(t, admin, name, "", map[string]any{"endpoint": name, "methods": []string{"GET", "POST"}, "connection": formsConn, "auth_mode": "public", "allowed_origins": []string{origin}})
	formInfo, _ := out["form"].(map[string]any)
	table, _ := formInfo["table"].(string)
	publish3074(t, s, painted3074(`var r = await fetch("`+base+`/endpoints/`+name+`/"); ok = r.status >= 500;`))

	since := time.Now().Add(-time.Second)
	got, refusal := capture2949(t, connectAs(t, keyOwner2604), map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	named := false
	for _, f := range failedEntries3074(got.out["failed"]) {
		u, _ := f["url"].(string)
		reason, _ := f["reason"].(string)
		named = named || strings.Contains(u, "/endpoints/"+name) && strings.Contains(reason, "api_invoke_endpoint POST was refused")
	}
	if !named || !green3074(got) {
		t.Errorf("the refused write is not named beside the form's endpoint: %s", got.failed())
	}
	if strings.Contains(asJSON(got.out), argument) {
		t.Errorf("the capture repeats what the script sent: %v", got.out)
	}
	if table != "" {
		if rows := formRows(t, admin, table, 0); len(rows) != 0 {
			t.Errorf("a capture stored %d submissions", len(rows))
		}
	}
	var audited int
	_ = devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs a WHERE a.timestamp >= $1 AND a.tool_name = 'manage_site' AND row_to_json(a)::text LIKE $2`, since, "%"+argument+"%").Scan(&audited)
	if audited != 0 {
		t.Errorf("%d audit rows of the capture repeat what the script sent", audited)
	}
}

// TestIssue3074_AnyOtherPlatformPathSaysWhy: a page asking the platform's
// address for anything but a form or an endpoint read is answered not found
// and each request is listed with the reason, through manage_site and the
// portal's route.
func TestIssue3074_AnyOtherPlatformPathSaysWhy(t *testing.T) {
	admin := connect(t)
	base := issue1696PortalBase(t, admin)
	s := newSite2604(t, keyOwner2604, "acc3074-other-")
	paths := []string{"/api/v1/portal/me", "/api/v1/admin/users", "/portal/auth/login"}
	publish3074(t, s, painted3074(`
var codes = [];
for (var p of `+asJSON(paths)+`) { try { codes.push((await fetch("`+base+`" + p)).status); } catch (e) { codes.push(0); } }
ok = codes.every(function(c){ return c !== 200; });`))

	got, refusal := capture2949(t, connectAs(t, keyOwner2604), map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	status, rest := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/"})
	want2559(t, "capturing in the portal", status, http.StatusOK, rest)
	for name, failed := range map[string]any{"manage_site": got.out["failed"], "portal": rest["failed"]} {
		for _, p := range paths {
			listed := false
			for _, f := range failedEntries3074(failed) {
				u, _ := f["url"].(string)
				reason, _ := f["reason"].(string)
				listed = listed || strings.HasSuffix(u, p) && strings.Contains(reason, declined3074)
			}
			if !listed {
				t.Errorf("%s: %s is not listed with why the capture did not load it: %v", name, p, failed)
			}
		}
	}
	if !green3074(got) {
		t.Errorf("a platform route answered the captured page: %v", got.out)
	}
}

// TestIssue3074_NoCallIsMadeAsThePersonCapturing: an authenticated endpoint
// at the platform's address, fetched by a captured site page and by an asset's
// embedded form, runs for no one: the page reads that it is not signed in, and
// no run of the endpoint in the capture has a caller.
func TestIssue3074_NoCallIsMadeAsThePersonCapturing(t *testing.T) {
	admin := connect(t)
	base := issue1696PortalBase(t, admin)
	s := newSite2604(t, keyOwner2604, "acc3074-who-")
	origin := origin3074(t, connectAs(t, keyOwner2604), s)
	ep := endpointName("acc-3074-who")
	saveEndpointScript(t, admin, ep, `
def handle(req):
    """Answers who called."""
    caller = req["caller"]
    return {"json": {"email": caller["email"] if caller else ""}}
`, `{"params": {}, "query": {}, "caller": None}`)
	bindEndpoint(t, admin, ep, "", map[string]any{"endpoint": ep, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}, "allowed_origins": []string{origin}})
	publish3074(t, s, painted3074(`var r = await fetch("`+base+`/endpoints/`+ep+`/"); ok = r.status === 401 || r.status === 403;`))
	// Only a signed-in form's owner may embed it, so its owner, the
	// administrator, embeds and captures it: that is the identity the form's
	// page must not be answered as.
	form, _ := bindForm(t, admin, "acc-3074-who-form", formFields, map[string]any{"auth_mode": "authenticated", "callers": []string{"*"}})
	owner := connectAs(t, keyOwner2604)
	asset := saveFormAsset2431(t, admin, "text/html", `<!doctype html><html><body><iframe src="mcp:form:`+form+`" style="width:100%;height:600px;border:0"></iframe></body></html>`, form)

	since := time.Now().Add(-time.Second)
	got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if !green3074(got) {
		t.Errorf("the endpoint answered the captured page as someone: %v", got.out)
	}
	if _, refusal := capture2980(t, admin, map[string]any{"asset_id": asset}); refusal != "" {
		t.Fatal(refusal)
	}
	var signedIn int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		_ = devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name IN ($1, $2) AND timestamp >= $3
			AND coalesce(parameters->>'caller', '') <> ''`, "endpoint:"+ep, "endpoint:"+form, since).Scan(&signedIn)
		if signedIn > 0 {
			break
		}
	}
	if signedIn != 0 {
		t.Errorf("%d endpoint runs in the captures ran as someone", signedIn)
	}
}
