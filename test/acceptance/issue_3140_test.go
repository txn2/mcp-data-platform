//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3140: agents are kept on Resources and tables. The S3 tools
// and the from_bucket parameters say they reach buckets outside the platform;
// a scratch CREATE TABLE over the managed-resources bucket is refused without
// naming the bucket, pointing to manage_table register and manage_feedback;
// trino_describe_table of a table manage_table register made answers the
// resource it reads.
//
// Wire forms: tools/list takes no params; trino_execute takes connection,
// sql and purpose as strings; manage_resource takes action, display_name,
// description, filename, path, content_type and content as strings;
// manage_table takes action, reference, connection, table_name and
// registration_id as strings; trino_describe_table takes connection,
// catalog, schema and table as strings; all sent as literal tools/call
// params, the only forms their schemas admit.

const scope3140 = "outside the platform"

// TestIssue3140_S3ToolsSayTheyReachBucketsOutsideThePlatform: s3_list and
// s3_object, and the from_bucket parameters of manage_site and
// manage_resource, carry the outside-the-platform scope.
func TestIssue3140_S3ToolsSayTheyReachBucketsOutsideThePlatform(t *testing.T) {
	c := connect(t)
	seen := map[string]bool{}
	for _, tool := range c.tools() {
		switch tool.Name {
		case "s3_list", "s3_object":
			seen[tool.Name] = true
			if !strings.Contains(tool.Description, scope3140) || !strings.Contains(tool.Description, "Resources") {
				t.Errorf("%s's description does not give the scope: %s", tool.Name, firstRunes(tool.Description, 400))
			}
		case "manage_site", "manage_resource":
			seen[tool.Name] = true
			schema, _ := json.Marshal(tool.InputSchema)
			if !strings.Contains(string(schema), "from_bucket") || !strings.Contains(string(schema), scope3140) {
				t.Errorf("%s's from_bucket does not give the scope", tool.Name)
			}
		}
	}
	for _, name := range []string{"s3_list", "s3_object", "manage_site", "manage_resource"} {
		if !seen[name] {
			t.Errorf("tools/list has no %s", name)
		}
	}
}

// TestIssue3140_ScratchTableOverResourcesIsRefusedWithoutTheBucket: the
// refusal names the route, never the bucket.
func TestIssue3140_ScratchTableOverResourcesIsRefusedWithoutTheBucket(t *testing.T) {
	c := connect(t)
	table := "acc3140_" + unique1579()
	res, text, err := c.callRaw("trino_execute", map[string]any{
		"connection": scratchResourceConnection,
		"sql":        fmt.Sprintf("CREATE TABLE scratch_resources.uploads.%s (line varchar) WITH (external_location = 's3a://managed-resources/acc-3140/', format = 'TEXTFILE')", table),
		"purpose":    "Acceptance #3140: a table over the resource bucket is refused without naming it.",
	})
	if err != nil || !res.IsError {
		_, _, _ = c.callRaw("trino_execute", map[string]any{"connection": scratchResourceConnection, "sql": "DROP TABLE IF EXISTS scratch_resources.uploads." + table, "purpose": "Acceptance #3140 cleanup."})
		t.Fatalf("the CREATE TABLE was not refused: %v %s", err, firstRunes(text, 300))
	}
	if strings.Contains(text, "managed-resources") {
		t.Errorf("the refusal names the bucket: %s", text)
	}
	for _, want := range []string{"manage_table register", "manage_feedback"} {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal does not name %s: %s", want, text)
		}
	}
}

// TestIssue3140_DescribeOfARegisteredTableAnswersItsResource: describe names
// the mcp:resource: reference the table was registered over.
func TestIssue3140_DescribeOfARegisteredTableAnswersItsResource(t *testing.T) {
	c := connect(t)
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	created := c.call("manage_resource", map[string]any{
		"action": "create", "display_name": "Acceptance 3140 " + stamp, "path": "acceptance/issue-3140",
		"description": "Acceptance #3140: a CSV a table is registered over.", "filename": "acc-3140-" + stamp + ".csv",
		"content_type": "text/csv", "content": "store_id,units\n1,10\n2,20\n",
	})
	reference, _ := created["reference"].(string)
	if reference == "" {
		t.Fatalf("manage_resource create answered no reference: %v", created)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": reference, "force": true})
	})
	reg := c.call("manage_table", map[string]any{"action": "register", "reference": reference, "connection": scratchResourceConnection, "table_name": "acc_3140_" + stamp})
	t.Cleanup(func() {
		if id, _ := reg["registration_id"].(string); id != "" {
			_, _, _ = c.callRaw("manage_table", map[string]any{"action": "unregister", "registration_id": id})
		}
	})
	parts := strings.Split(asString(reg["query_table"]), ".")
	if len(parts) != 3 {
		t.Fatalf("register answered query_table %v", reg["query_table"])
	}
	res, text, err := c.callRaw("trino_describe_table", map[string]any{
		"connection": scratchResourceConnection, "catalog": parts[0], "schema": parts[1], "table": parts[2],
		"purpose": "Checking that a registered table names the resource it reads, for #3140's criterion.",
	})
	if err != nil || res.IsError {
		t.Fatalf("describe: %v %s", err, firstRunes(text, 300))
	}
	all := text
	for _, content := range res.Content {
		raw, _ := json.Marshal(content)
		all += string(raw)
	}
	if !strings.Contains(all, reference) {
		t.Errorf("describe does not answer the resource %s: %s", reference, firstRunes(all, 600))
	}
}
