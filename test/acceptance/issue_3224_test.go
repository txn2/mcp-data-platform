//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3224: a reviewer reads pending insights by their ids, with
// the suggested actions, from bulk_review; the listing can leave the candidate
// pages out, which gives their room to insights; and fetch still answers only
// what its caller could have found with search. A caller without
// apply_knowledge learns nothing of another person's pending insight, an
// insight its author withdrew and a memory that is not one are not found, and
// what an insight suggests is in the answer only.
//
// Wire forms: apply_knowledge takes action as a JSON string, itemize and
// omit_candidate_pages as JSON booleans, limit and offset as JSON numbers, and
// insight_ids as a JSON array of strings, the one form its schema admits and
// the form approve takes; a string is refused by both alike.

const (
	// analystKey3224 is a persona with search and fetch and no apply_knowledge.
	analystKey3224 = "acme-analyst-key"

	purpose3224  = "Reviewing a pending insight by its reference (acceptance 3224)."
	budget3224   = 40000  // the bytes of insights and sections one page holds
	response3224 = 100000 // the bytes a client takes from one answer
)

// proposed3224 is an insight's two suggested actions, each naming marker.
func proposed3224(marker string) []map[string]any {
	return []map[string]any{
		{"action_type": "update_description", "target": "column:amount", "detail": "Gross margin before returns, " + marker + "."},
		{
			"action_type": "add_curated_query", "target": "orders", "detail": "Margin by day " + marker,
			"query_sql": "SELECT day, sum(amount) FROM orders WHERE note = '" + marker + "' GROUP BY day",
		},
	}
}

// captured3224 captures an insight as c, with two suggested actions.
func captured3224(t *testing.T, c *client, marker string) string {
	t.Helper()
	out := c.call("memory_capture", map[string]any{
		"type": "business_knowledge", "category": "business_context", "confidence": "high",
		"content":           "The amount of an order is its gross margin before returns, says " + marker + ".",
		"suggested_actions": proposed3224(marker),
	})
	id := asString(out["id"])
	if id == "" {
		t.Fatalf("memory_capture returned no id: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("memory_manage", map[string]any{"command": "forget", "id": id}) })
	return id
}

// named3224 is what bulk_review answers for ids.
func named3224(c *client, ids ...string) map[string]any {
	c.t.Helper()
	return c.call("apply_knowledge", map[string]any{"action": "bulk_review", "itemize": true, "insight_ids": ids})
}

// status3224 is what the answer says of an id it did not return, or "".
func status3224(out map[string]any, id string) string {
	for _, row := range listOf(out, "not_pending") {
		if asString(row["id"]) == id {
			return asString(row["status"])
		}
	}
	return ""
}

func TestIssue3224_AReviewerReadsAnotherPersonsInsightWithItsActions(t *testing.T) {
	ana, lee := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	marker := handlerNonce("acc-3224-read")
	id := captured3224(t, ana, marker)

	out := named3224(lee, id)
	rows := listOf(out, "insights")
	if len(rows) != 1 || asString(rows[0]["id"]) != id {
		t.Fatalf("bulk_review of %s answered %v", id, out)
	}
	if !strings.Contains(asString(rows[0]["insight_text"]), marker) || asString(rows[0]["captured_by"]) != devOwnerEmail {
		t.Errorf("the insight reads %v", rows[0])
	}
	actions := listOf(rows[0], "suggested_actions")
	if len(actions) != 2 || rows[0]["suggested_actions_count"] != float64(2) {
		t.Fatalf("the insight carries %d actions, want both: %v", len(actions), rows[0])
	}
	for i, want := range proposed3224(marker) {
		for field, value := range want {
			if actions[i][field] != value {
				t.Errorf("action %d's %s is %v, want %v", i, field, actions[i][field], value)
			}
		}
	}

	// fetch keeps its rule: the reviewer could not have found it by search.
	doc := lee.call("fetch", map[string]any{"reference": "mcp:insight:" + id, "purpose": purpose3224})
	if doc["found"] != false || strings.Contains(asJSON(doc), marker) {
		t.Errorf("fetch of another person's pending insight answered %v", doc)
	}
}

// TestIssue3224_TheIdsTakeTheFormApproveTakes: a list of one and of several is
// read, and the string form is refused by bulk_review and approve alike.
func TestIssue3224_TheIdsTakeTheFormApproveTakes(t *testing.T) {
	c := connect(t)
	first := captured3224(t, c, handlerNonce("acc-3224-form-a"))
	second := captureMemory1625(t, c, "The returns desk opens at nine, says "+handlerNonce("acc-3224-form-b")+".", "business_knowledge", nil)
	for _, ids := range [][]string{{first}, {first, second}} {
		if rows := listOf(named3224(c, ids...), "insights"); len(rows) != len(ids) {
			t.Errorf("%d ids returned %d insights", len(ids), len(rows))
		}
	}
	asText, _ := json.Marshal([]string{first})
	for name, form := range map[string]any{"a string": first, "a string of JSON": string(asText)} {
		for _, args := range []map[string]any{
			{"action": "bulk_review", "itemize": true, "insight_ids": form},
			{"action": "approve", "insight_ids": form},
		} {
			res, text, err := c.callRaw("apply_knowledge", args)
			if err == nil && !res.IsError {
				t.Errorf("%s took %s as insight_ids: %s", args["action"], name, text)
			}
		}
	}
}

func TestIssue3224_AStaleAndAMadeUpIdDoNotFailTheCall(t *testing.T) {
	c := connect(t)
	pending := captured3224(t, c, handlerNonce("acc-3224-pending"))
	approved := captureMemory1625(t, c, "Pallets are counted twice at the north dock, says "+handlerNonce("acc-3224-approved")+".", "business_knowledge", nil)
	rejected := captureMemory1625(t, c, "Umbrellas sell out first in the west region, says "+handlerNonce("acc-3224-rejected")+".", "business_knowledge", nil)
	c.call("apply_knowledge", map[string]any{"action": "approve", "insight_ids": []string{approved}})
	c.call("apply_knowledge", map[string]any{"action": "reject", "insight_ids": []string{rejected}})
	slug := handlerNonce("acc-3224-page")
	applied := captureMemory1625(t, c, "The loyalty desk closes at six on Sundays, says "+slug+".", "business_knowledge", nil)
	page := c.call("apply_knowledge", map[string]any{
		"action": "apply", "sink": "knowledge_page", "confirm": true, "insight_ids": []string{applied},
		"page": map[string]any{"slug": slug, "title": slug, "body": "The loyalty desk closes at six on Sundays.", "force_new": true},
	})
	t.Cleanup(func() {
		_, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+asString(page["page_id"]), http.NoBody)
	})

	out := named3224(c, pending, approved, rejected, applied, "no-such-insight")
	if rows := listOf(out, "insights"); len(rows) != 1 || asString(rows[0]["id"]) != pending || len(listOf(rows[0], "suggested_actions")) != 2 {
		t.Errorf("the pending insight is not returned in full: %v", out)
	}
	for id, want := range map[string]string{approved: "approved", rejected: "rejected", applied: "applied", "no-such-insight": "not_found"} {
		if got := status3224(out, id); got != want {
			t.Errorf("%s is said to be %q, want %q: %v", id, got, want, out["not_pending"])
		}
	}
}

// TestIssue3224_AWithdrawnInsightAndAMemoryAreNotFound: neither is told from an
// id that names nothing, in the read or in a decision, and a decision on a
// withdrawn insight does not bring it back.
func TestIssue3224_AWithdrawnInsightAndAMemoryAreNotFound(t *testing.T) {
	ana, lee := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	marker := handlerNonce("acc-3224-hidden")
	withdrawn := captured3224(t, ana, marker)
	ana.call("memory_manage", map[string]any{"command": "forget", "id": withdrawn})
	preference := captureMemory1625(t, ana, "I like my reports sorted by region, says "+marker+".", "personal_preference", nil)

	out := named3224(lee, withdrawn, preference, "no-such-insight")
	if len(listOf(out, "insights")) != 0 || strings.Contains(asJSON(out), marker) {
		t.Errorf("a record that is no pending insight is returned: %v", out)
	}
	for _, id := range []string{withdrawn, preference, "no-such-insight"} {
		if got := status3224(out, id); got != "not_found" {
			t.Errorf("%s is said to be %q, want not_found", id, got)
		}
	}
	for _, action := range []string{"approve", "supersede"} {
		refused := lee.call("apply_knowledge", map[string]any{"action": action, "insight_ids": []string{withdrawn}})
		if refused["updated"] != float64(0) || !strings.Contains(asJSON(refused), "not found") {
			t.Errorf("%s of a withdrawn insight answered %v", action, refused)
		}
	}
}

// TestIssue3224_ACallerWithoutTheToolLearnsNothing: apply_knowledge, fetch and
// search answer a real id and a made-up one in the same words.
func TestIssue3224_ACallerWithoutTheToolLearnsNothing(t *testing.T) {
	ana, analyst := connectAs(t, devOwnerAPIKey), connectAs(t, analystKey3224)
	marker := handlerNonce("acc-3224-private")
	id := captured3224(t, ana, marker)
	unknown := strings.Repeat("0", len(id))

	answers := map[string][]string{}
	for _, asked := range []string{id, unknown} {
		plain := func(text string) string { return strings.ReplaceAll(text, asked, "<id>") }
		res, err := analyst.callTool3224("apply_knowledge", map[string]any{"action": "bulk_review", "itemize": true, "insight_ids": []string{asked}})
		if err == nil && !strings.HasPrefix(res, "error:") {
			t.Fatalf("a persona without apply_knowledge called it: %s", res)
		}
		answers["apply_knowledge"] = append(answers["apply_knowledge"], plain(fmt.Sprint(res, err)))
		doc := analyst.call("fetch", map[string]any{"reference": "mcp:insight:" + asked, "purpose": purpose3224})
		if doc["found"] != false {
			t.Errorf("fetch of %s answered %v", asked, doc)
		}
		answers["fetch"] = append(answers["fetch"], plain(fmt.Sprint(doc["found"], doc["document"])))
		if found := analyst.call("search", map[string]any{"intent": asked, "purpose": purpose3224}); strings.Contains(asJSON(found), marker) {
			t.Errorf("search for %s found the insight: %v", asked, found)
		}
	}
	for tool, said := range answers {
		if said[0] != said[1] {
			t.Errorf("%s tells a real id from a made-up one:\n%s\n%s", tool, said[0], said[1])
		}
	}
	if found := analyst.call("search", map[string]any{"intent": marker, "purpose": purpose3224}); strings.Contains(asJSON(found), id) {
		t.Errorf("search for the insight's words found it: %v", found)
	}
}

// callTool3224 is a call's text, prefixed "error:" for a refusal.
func (c *client) callTool3224(tool string, args map[string]any) (string, error) {
	c.t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		return "", err
	}
	if res.IsError {
		return "error:" + text, nil
	}
	return text, nil
}

// TestIssue3224_APageWithoutCandidatePagesHoldsMore: with 60 short insights
// pending, leaving the candidate pages out returns more of them, inside the
// output budget, and the page that was not asked to is as it was.
func TestIssue3224_APageWithoutCandidatePagesHoldsMore(t *testing.T) {
	c := connect(t)
	pending := func() float64 {
		n, _ := c.call("apply_knowledge", map[string]any{"action": "bulk_review"})["total_pending"].(float64)
		return n
	}
	places := []string{"dock", "vault", "kiosk", "tannery", "foundry", "orchard"}
	for i := 0; pending() < 60; i++ {
		if i == 120 {
			t.Fatalf("120 captures left %v insights pending", pending())
		}
		captureMemory1625(t, c, fmt.Sprintf("Gate %d of the %s opens at %02d:%02d, says %s.", i, places[i%len(places)], i%24, (i*7)%60, handlerNonce("acc-3224-many")), "business_knowledge", nil)
	}

	read := func(omit bool) (map[string]any, int) {
		args := map[string]any{"action": "bulk_review", "itemize": true, "limit": 100}
		if omit {
			args["omit_candidate_pages"] = true
		}
		res, text, err := c.callRaw("apply_knowledge", args)
		if err != nil || res.IsError {
			t.Fatalf("bulk_review: %v %s", err, text)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("bulk_review: %v", err)
		}
		return out, len(text)
	}
	with, _ := read(false)
	without, size := read(true)
	many, few := listOf(without, "insights"), listOf(with, "insights")
	if len(many) <= len(few) {
		t.Errorf("a page without candidate pages holds %d insights and one with them %d", len(many), len(few))
	}
	items, _ := json.MarshalIndent(without["insights"], "", "  ")
	if len(items) > budget3224*11/10 || size > response3224 {
		t.Errorf("the page is %d bytes of insights in an answer of %d", len(items), size)
	}
	if _, ok := without["sections"]; ok || slices.ContainsFunc(many, func(row map[string]any) bool { _, ok := row["candidate_pages"]; return ok }) {
		t.Errorf("a page asked to leave the candidate pages out holds them")
	}
	if _, ok := with["sections"].([]any); !ok || slices.ContainsFunc(few, func(row map[string]any) bool { _, ok := row["candidate_pages"].([]any); return !ok }) {
		t.Errorf("a page not asked to leaves the candidate pages out")
	}
}

// TestIssue3224_TheSchemaNamesInsightIds: the tool's own text sends a reviewer
// to insight_ids for the full actions and not to fetch.
func TestIssue3224_TheSchemaNamesInsightIds(t *testing.T) {
	c := connect(t)
	for _, tool := range c.tools() {
		if tool.Name != "apply_knowledge" {
			continue
		}
		schema := asJSON(tool.InputSchema)
		if strings.Contains(schema, "fetch mcp:insight") {
			t.Errorf("the schema still sends a reviewer to fetch an insight")
		}
		for _, want := range []string{"insight_ids", "omit_candidate_pages"} {
			if !strings.Contains(schema, want) {
				t.Errorf("the schema does not name %s", want)
			}
		}
		return
	}
	t.Fatal("apply_knowledge is not listed")
}

// TestIssue3224_TheActionsReachNoAuditRowAndNoLog: the reviewer's read returns
// what the insight suggests, and no audit row, log or span holds a word of it.
func TestIssue3224_TheActionsReachNoAuditRowAndNoLog(t *testing.T) {
	ana, lee := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id := captured3224(t, ana, handlerNonce("acc-3224-capture"))
	// The capture's own call is recorded with what it was sent, so the actions
	// this criterion looks for are written past it.
	canary := handlerNonce("acc-3224-canary <b>&")
	db := devDB(t)
	issue1904Exec(t, db, `UPDATE memory_records SET metadata = jsonb_set(metadata, '{suggested_actions}', $2::jsonb) WHERE id = $1`, id, asJSON(proposed3224(canary)))

	start := time.Now().Add(-time.Second)
	if out := named3224(lee, id); listOf(listOf(out, "insights")[0], "suggested_actions")[0]["detail"] != "Gross margin before returns, "+canary+"." {
		t.Fatalf("the read did not return the actions: %v", out)
	}
	issue1904Await(t, "the read's audit row", func() bool {
		return issue1904Count(t, db, `SELECT count(*) FROM audit_logs WHERE tool_name = 'apply_knowledge' AND parameters::text LIKE '%'||$2||'%' AND timestamp >= $1`, start, id) > 0
	})
	var rows string
	if err := db.QueryRowContext(t.Context(), `SELECT COALESCE(string_agg(row_to_json(a)::text, E'\n'), '') FROM audit_logs a WHERE timestamp >= $1`, start).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	canaries := map[string]string{"suggested action": canary}
	noCanary(t, "the audit log", []byte(rows), canaries)
	noCanary(t, "the logs and spans", []byte(devSinkText(t)), canaries)
}
