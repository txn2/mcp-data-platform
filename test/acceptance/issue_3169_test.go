//go:build integration

package acceptance

import (
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3169: a run_draft answer shows the start of each text output
// it wrote: at most 2 KB each and 8 KB in all, with truncated saying whether
// there is more, and no body for a file that is not text. Never in a body: a
// sensitive form field the script did not decrypt, or a stored secret's value.
// Never in the audit row: any body.
//
// Wire forms: manage_script takes command, name and source as JSON strings,
// allow_writes as a JSON boolean, one form each, sent as literal tools/call
// params; the script passes platform.export rows as a list of dicts, as text
// and as a dict of sheets.

// draft3169 drafts source and returns its exports by name.
func draft3169(t *testing.T, c *client, args map[string]any) map[string]map[string]any {
	t.Helper()
	args["command"] = "run_draft"
	out := c.call("manage_script", args)
	if out["status"] != "succeeded" {
		t.Fatalf("the draft did not succeed: %v", out)
	}
	byName := map[string]map[string]any{}
	exports, _ := out["exports"].([]any)
	for _, e := range exports {
		row, _ := e.(map[string]any)
		name, _ := row["name"].(string)
		byName[name] = row
		if id, _ := row["asset_id"].(string); id != "" {
			t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
		}
	}
	return byName
}

// The canary is spelled in two halves, so the row's record of the source does
// not hold it and only the answer can.
const outputs3169 = `def main():
    """Writes one output of each kind."""
    rows = [{"order": i, "note": "canary" + "3169", "customer": "Acme Corporation"} for i in range(120)]
    platform.export(name = "orders", rows = rows, format = "csv")
    platform.export(name = "summary", rows = "# Week\n\n120 orders.\n", format = "markdown")
    platform.export(name = "book", rows = {"sheets": [{"name": "Orders", "columns": ["order"], "rows": rows}]}, format = "xlsx")
    for i in range(5):
        platform.export(name = "more%d" % i, rows = rows, format = "json")
`

func TestIssue3169_ADraftShowsTheStartOfEachTextOutput(t *testing.T) {
	c := connect(t)
	got := draft3169(t, c, map[string]any{"name": "acc-3169-" + unique1579(), "source": outputs3169})

	body, _ := got["orders"]["body"].(string)
	if !strings.HasPrefix(body, "order,note,customer\n0,canary3169,Acme Corporation\n") || len(body) > 2048 || got["orders"]["truncated"] != true {
		t.Errorf("the CSV's start: truncated %v, %d bytes, %q", got["orders"]["truncated"], len(body), firstRunes(body, 120))
	}
	if got["summary"]["body"] != "# Week\n\n120 orders.\n" || got["summary"]["truncated"] != false {
		t.Errorf("the short report is not whole: %v", got["summary"])
	}
	if _, shown := got["book"]["body"]; shown || got["book"] == nil {
		t.Errorf("a workbook has a body: %v", got["book"])
	}
	total := 0
	for name, row := range got {
		body, _ := row["body"].(string)
		total += len(body)
		if strings.HasPrefix(name, "more") && row["truncated"] != true {
			t.Errorf("%s was cut and does not say so: %v", name, row["truncated"])
		}
	}
	if total > 8192 || total < 6000 {
		t.Errorf("the answer carries %d bytes of bodies, want up to 8192", total)
	}

	row := awaitRow2970(t, c, "tool_name=manage_script&session_id="+url.QueryEscape(c.sessionID))
	if strings.Contains(asJSON(row), "canary3169") {
		t.Errorf("the audit row holds an output's body: %v", row)
	}
}

func TestIssue3169_AFileAnExportToolWroteHasNoBody(t *testing.T) {
	c := connect(t)
	name := "acc-3169-tool-" + unique1579()
	out := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": name, "allow_writes": true,
		"source": `def main():
    """Files an upstream response as it came."""
    platform.call("api_export", {
        "connection": "` + apiTestConnection + `",
        "method": "GET",
        "path": "/v1/sized?bytes=64",
        "name": "` + name + `",
        "purpose": "Acceptance #3169: a file an export tool wrote.",
    })
`,
	})
	writes := asList(out["writes"])
	if len(writes) != 1 || asMap(writes[0])["tool"] != "api_export" {
		t.Fatalf("the draft does not report the file: %v", out)
	}
	if _, shown := asMap(writes[0])["body"]; shown || len(asList(out["exports"])) != 0 {
		t.Errorf("a file the script never held has a body: %v", out)
	}
}

func TestIssue3169_ABodyHoldsNoSealedFieldAndNoSecret(t *testing.T) {
	admin := connect(t)
	form, table := bindForm(t, admin, "acc-3169-form", issue2179Fields, map[string]any{"auth_mode": "public"})
	issue2179Submit(t, admin.base, form, "Ana", issue2179SSN)
	formRows(t, admin, table, 1)
	secret, value := secret2051(t, admin, []string{}, fixture2051)

	got := draft3169(t, admin, map[string]any{
		"name": endpointName("acc-3169-sealed"), "allow_writes": true,
		"source": `def main():
    """Exports a submission as stored and a secret as sent."""
    rows = platform.query(connection = "` + formsConn + `", sql = "SELECT payload FROM ` + formsSchema + "." + table + `")["rows"]
    platform.export(name = "submissions", rows = [{"values": json.encode(r["payload"])} for r in rows], format = "json", destination = "resources", key = "acceptance/issue-3169/submissions")
    echoed = platform.call("api_invoke_endpoint", {
        "connection": "` + fixture2051 + `",
        "method": "POST",
        "path": "/v1/echo",
        "body": {"text": "{{secret:` + secret + `}}"},
        "purpose": "Acceptance #3169: a secret sent by a draft.",
    })
    platform.export(name = "echoed", rows = json.encode(echoed), format = "text", destination = "resources", key = "acceptance/issue-3169/echoed")
`,
	})
	if sealed := asJSON(got["submissions"]["body"]); !strings.Contains(sealed, "encb:") || strings.Contains(sealed, issue2179SSN) {
		t.Errorf("the submission's body is not the ciphertext the script read: %s", sealed)
	}
	echoed := asJSON(got["echoed"]["body"])
	if !strings.Contains(echoed, "[REDACTED:"+secret+"]") || strings.Contains(echoed, value) {
		t.Errorf("the echoed body is not redacted: %s", echoed)
	}
}
