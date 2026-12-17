//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3104, run in the refscheme environment
// (server.reference_scheme: acme): a script that exports an HTML page naming
// a managed resource under the deployment's scheme, and declares it the same
// way, publishes a page whose image loads and whose download anchor saves the
// file (the ?download=1 URL), and its run reports nothing
// undeclared; the page written in the canonical scheme behaves as before; a
// resource the body names and the script does not declare is reported in
// either spelling; and a declared resource that does not resolve still fails
// the run at the declaration.
//
// Wire forms: references= is a Starlark argument inside `source`, which
// manage_script types as a string and receives in that one form; the
// references are written once under acme:// and once under mcp://.
// manage_script's command, name and description are strings; run_script's
// name a string, args an object and wait_seconds an integer. The portal
// content, references and reference routes are GETs with no body.

// source3104 exports a page naming LOGO and OTHER, declaring LOGO only, and
// prints what the export reported.
const source3104 = `LOGO = %q
OTHER = %q

def main():
    """Publishes a page naming two files and declaring one."""
    html = "<html><body><img src='" + LOGO + "' alt='logo'><a href='" + LOGO + "' download>logo</a>" + OTHER + "</body></html>"
    out = platform.export(name = "Acceptance 3104 page", rows = html, format = "html", references = [LOGO])
    print("undeclared", out.get("undeclared_references", []))
`

// refURL3104 is a served reference URL's path.
var refURL3104 = regexp.MustCompile(`/portal/refs/[A-Za-z0-9_-]+/[A-Za-z0-9_-]+`)

// canon3104 is a display URI written under the canonical scheme.
func canon3104(uri string) string { return strings.Replace(uri, scheme2776+"://", "mcp://", 1) }

// run3104 saves and runs a page script, answering the run and its asset.
func run3104(t *testing.T, c *client, logo, other string) (map[string]any, string) {
	t.Helper()
	name := "acc-3104-" + unique1579()
	authorScript1664(t, c, name, fmt.Sprintf(source3104, logo, other))
	run := c.call("run_script", map[string]any{"name": name, "args": map[string]any{}, "wait_seconds": 120})
	outputs, _ := run["outputs"].([]any)
	assetID := ""
	if len(outputs) == 1 {
		output, _ := outputs[0].(map[string]any)
		assetID, _ = output["asset_id"].(string)
	}
	if assetID != "" {
		t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": assetID}) })
	}
	return run, assetID
}

// pageLoads3104 fails unless the asset's served page carries a reference URL
// in place of the file, in neither spelling, and that URL answers the file.
func pageLoads3104(t *testing.T, c *client, assetID, displayURI string) {
	t.Helper()
	refs := listRefs1584(t, c, assetID)
	if len(refs) != 1 {
		t.Fatalf("the asset declares %v; want exactly the one file", refs)
	}
	status, content := c.restText("/api/v1/portal/assets/" + assetID + "/content")
	if status != http.StatusOK {
		t.Fatalf("content: status %d: %s", status, content)
	}
	if strings.Contains(content, displayURI) || strings.Contains(content, canon3104(displayURI)) {
		t.Errorf("the page still names the file instead of its URL: %s", content)
	}
	if !strings.Contains(content, "/portal/refs/"+assetID+"/") || !strings.Contains(content, "?download=1") {
		t.Errorf("the download anchor does not carry the attachment URL: %s", content)
	}
	path := refURL3104.FindString(content)
	if path == "" {
		t.Fatalf("the page carries no reference URL: %s", content)
	}
	got, body := c.restText(path)
	if got != http.StatusOK || body == "" {
		t.Errorf("the reference URL %s does not load the file: %d %q", path, got, body)
	}
}

// file3104 files a CSV in a persona library, answering its URI as tools
// display it (acme://...).
func file3104(t *testing.T, c *client) string {
	t.Helper()
	f := createResource1584(t, c, "persona", personaLibrary1584, fmt.Sprintf("logo-3104-%d.csv", time.Now().UnixNano()))
	if !strings.HasPrefix(f.uri, scheme2776+"://") {
		t.Fatalf("the stack displays the resource as %s, not under %s://", f.uri, scheme2776)
	}
	return f.uri
}

// TestIssue3104_APageWrittenInTheDisplaySchemeLoadsItsFile is the ticket's
// reproduction.
func TestIssue3104_APageWrittenInTheDisplaySchemeLoadsItsFile(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	uri := file3104(t, c)
	run, assetID := run3104(t, c, uri, "")
	if run["status"] != "succeeded" || assetID == "" {
		t.Fatalf("the run did not publish the page: %v", run)
	}
	log, _ := run["log"].(string)
	if strings.Contains(log, "undeclared_references:") || printedUndeclared3104(log) != "undeclared []" {
		t.Errorf("the run reports a declared file as undeclared: %q", log)
	}
	pageLoads3104(t, c, assetID, uri)
}

// TestIssue3104_APageWrittenInTheCanonicalSchemeBehavesAsToday.
func TestIssue3104_APageWrittenInTheCanonicalSchemeBehavesAsToday(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	uri := file3104(t, c)
	run, assetID := run3104(t, c, canon3104(uri), "")
	if run["status"] != "succeeded" || assetID == "" {
		t.Fatalf("the run did not publish the page: %v", run)
	}
	if log, _ := run["log"].(string); strings.Contains(log, "undeclared_references:") {
		t.Errorf("the run reports a declared file as undeclared: %q", log)
	}
	pageLoads3104(t, c, assetID, uri)
}

// TestIssue3104_AnUndeclaredFileIsReportedInEitherSpelling: the body names a
// file the script does not declare, once under each scheme; each is reported.
func TestIssue3104_AnUndeclaredFileIsReportedInEitherSpelling(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	uri := file3104(t, c)
	stamp := unique1579()
	shown := scheme2776 + "://global/acceptance/issue-3104-shown-" + stamp + ".png"
	stored := "mcp://global/acceptance/issue-3104-stored-" + stamp + ".png"
	run, _ := run3104(t, c, uri, "<img src='"+shown+"'><img src='"+stored+"'>")
	if run["status"] != "succeeded" {
		t.Fatalf("the run failed: %v", run)
	}
	log, _ := run["log"].(string)
	for _, missing := range []string{"issue-3104-shown-" + stamp, "issue-3104-stored-" + stamp} {
		if !strings.Contains(log, "undeclared_references: Acceptance 3104 page:") || !strings.Contains(log, missing) {
			t.Errorf("the run does not report %s as undeclared: %q", missing, log)
		}
	}
	if printed := printedUndeclared3104(log); strings.Contains(printed, "logo-3104-") {
		t.Errorf("the declared file is reported as undeclared: %q", printed)
	}
}

// printedUndeclared3104 is the line the script printed with the export's
// undeclared_references.
func printedUndeclared3104(log string) string {
	for line := range strings.SplitSeq(log, "\n") {
		if strings.HasPrefix(line, "undeclared ") {
			return line
		}
	}
	return ""
}

// TestIssue3104_ADeclaredFileThatDoesNotResolveIsStillRefused: the
// declaration is still manage_asset's, made canonical first.
func TestIssue3104_ADeclaredFileThatDoesNotResolveIsStillRefused(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	missing := scheme2776 + "://global/acceptance/issue-3104-missing-" + unique1579() + ".png"
	run, _ := run3104(t, c, missing, "")
	if run["status"] != "failed" {
		t.Fatalf("status = %v; want failed: %v", run["status"], run)
	}
	msg, _ := run["error"].(string)
	if !strings.Contains(msg, `output "Acceptance 3104 page" was written, and declaring its references failed`) ||
		!strings.Contains(msg, missing[strings.Index(missing, "issue-3104-missing-"):]) {
		t.Errorf("the failure does not name the output and the file: %q", msg)
	}
}
