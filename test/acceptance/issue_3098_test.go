//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// Acceptance for #3098: GET /api/v1/admin/webhooks/status?view=sources answers
// each source's name, enabled, health, failing and last_event_at, reading no
// series, so the webhooks table draws without the counts.
//
// Wire forms: GET with query parameters only: view=sources, view=sources with
// source=<name>, view=<unknown>, and no view at all; source creation is the
// admin API's one JSON object (auth.mode "hmac", enabled true and false).

// sources3098 is how many sources the first criterion reads, per the ticket.
const sources3098 = 30

// status3098 reads the status as an administrator.
func status3098(t *testing.T, c *client, query string) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/status"+query, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET status%s: %d %v", query, status, out)
	}
	return out
}

// entries3098 is a status answer's sources by name.
func entries3098(t *testing.T, out map[string]any) map[string]map[string]any {
	t.Helper()
	list, ok := out["sources"].([]any)
	if !ok {
		t.Fatalf("sources is not a list: %v", out["sources"])
	}
	byName := map[string]map[string]any{}
	for _, raw := range list {
		e, _ := raw.(map[string]any)
		name, _ := e["name"].(string)
		byName[name] = e
	}
	return byName
}

// fill3098 creates sources until the deployment holds at least 30, one of
// them turned off, and returns the off one and a silent one it created.
func fill3098(t *testing.T, c *client) (off, silent string) {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing sources: %d %v", status, out)
	}
	have, _ := out["sources"].([]any)
	off = issue1870Name("acc3098-off")
	body := issue1870HMAC(off, "whsec_3098", nil)
	body["enabled"] = false
	issue1870Create(t, c, body)
	silent = issue1870Name("acc3098-quiet")
	issue1870Create(t, c, issue1870HMAC(silent, "whsec_3098", nil))
	for i := len(have) + 2; i < sources3098; i++ {
		issue1870Create(t, c, issue1870HMAC(issue1870Name(fmt.Sprintf("acc3098-%02d", i)), "whsec_3098", nil))
	}
	return off, silent
}

// TestIssue3098_TheSourcesViewCarriesHealthAndNoSeries covers the first two
// sentences: with 30 sources the view answers 30 entries carrying name, health
// and the last event time and none of the series; a source turned off reads
// disabled and one with no event reads silent, the same as the full answer.
func TestIssue3098_TheSourcesViewCarriesHealthAndNoSeries(t *testing.T) {
	c := connect(t)
	off, silent := fill3098(t, c)
	_, list := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources", http.NoBody)
	all, _ := list["sources"].([]any)
	if len(all) < sources3098 {
		t.Fatalf("the deployment holds %d sources, want at least %d", len(all), sources3098)
	}

	view := status3098(t, c, "?view=sources")
	for _, key := range []string{"volume", "rejections", "statuses", "replicas", "ack", "compactions", "sizing", "spools", "history", "range"} {
		if _, ok := view[key]; ok {
			t.Errorf("the sources view carries %q", key)
		}
	}
	got := entries3098(t, view)
	if len(got) != len(all) {
		t.Fatalf("the view answers %d entries for %d sources", len(got), len(all))
	}
	for name, e := range got {
		keys := make([]string, 0, len(e))
		for k := range e {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != "enabled,failing,health,last_event_at,name" {
			t.Errorf("%s carries %v, want name, enabled, health, failing and last_event_at only", name, keys)
		}
	}
	if got[off]["health"] != "disabled" || got[silent]["health"] != "silent" {
		t.Fatalf("the off source reads %v and the quiet one %v", got[off]["health"], got[silent]["health"])
	}
	full := entries3098(t, status3098(t, c, ""))
	for _, name := range []string{off, silent} {
		if full[name]["health"] != got[name]["health"] || fmt.Sprint(full[name]["last_event_at"]) != fmt.Sprint(got[name]["last_event_at"]) {
			t.Errorf("%s: the full answer reads %v/%v, the view %v/%v", name,
				full[name]["health"], full[name]["last_event_at"], got[name]["health"], got[name]["last_event_at"])
		}
	}
}

// TestIssue3098_SourceNarrowsTheView: view=sources with source=<name> answers
// that one source.
func TestIssue3098_SourceNarrowsTheView(t *testing.T) {
	c := connect(t)
	name := issue1870Name("acc3098-one")
	issue1870Create(t, c, issue1870HMAC(name, "whsec_3098", nil))
	got := entries3098(t, status3098(t, c, "?view=sources&source="+name))
	if len(got) != 1 || got[name] == nil {
		t.Fatalf("view=sources&source=%s answered %v", name, got)
	}
}

// TestIssue3098_AnUnknownViewIsRefusedNamingTheValues: an unknown view is a
// 400 whose text names the values allowed.
func TestIssue3098_AnUnknownViewIsRefusedNamingTheValues(t *testing.T) {
	c := connect(t)
	status, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/status?view=table", http.NoBody)
	detail, _ := out["detail"].(string)
	if status != http.StatusBadRequest || !strings.Contains(detail, `"sources"`) || !strings.Contains(detail, "left out") {
		t.Fatalf("view=table answered %d %q, want 400 naming sources and leaving it out", status, detail)
	}
}

// TestIssue3098_WithNoViewTheAnswerIsUnchanged: the default answer keeps every
// key it had, each source with its counts.
func TestIssue3098_WithNoViewTheAnswerIsUnchanged(t *testing.T) {
	c := connect(t)
	name := issue1870Name("acc3098-full")
	issue1870Create(t, c, issue1870HMAC(name, "whsec_3098", nil))
	out := status3098(t, c, "")
	for _, key := range []string{"generated_at", "range", "from", "until", "bucket_seconds", "silent_after_seconds", "sources", "volume", "rejections", "spools", "history"} {
		if _, ok := out[key]; !ok {
			t.Errorf("the full answer lost %q", key)
		}
	}
	e := entries3098(t, out)[name]
	for _, key := range []string{"name", "enabled", "health", "auth_mode", "input", "connection", "table", "last_event_at", "last_hour", "last_day", "pending", "failing", "ack_last_hour", "ack_last_day"} {
		if _, ok := e[key]; !ok {
			t.Errorf("a source in the full answer lost %q: %v", key, e)
		}
	}
}
