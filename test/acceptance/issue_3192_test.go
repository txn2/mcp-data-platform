//go:build integration

package acceptance

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// Acceptance for #3192: a copy of a file is indexed as the file is, when the
// call names no index: none stays none and metadata stays metadata, for one
// file and for several in one call. An index on the call is used instead, a
// copy onto a file already there keeps that file's policy, and the
// deployment's rules cap the copy at its new address.
//
// Wire forms: manage_resource takes action, reference, path, filename, folder,
// if_exists and index as JSON strings, index left out, as "full", "metadata"
// and "none"; references and filenames are JSON arrays of strings. reference
// and references are sent as mcp:resource:<id> and as mcp://....
//
// The criterion that searches runs in the embeddings environment
// (test/acceptance/environments.txt): the plain stack reads no file's
// contents, so nothing would be found there whatever the policy.

// create3192 files content in folder under a policy ("" for the rules').
func create3192(t *testing.T, c *client, folder, index, content string) file3191 {
	t.Helper()
	where := map[string]any{"path": folder, "content_type": "text/plain", "filename": "export-" + unique1579() + ".txt"}
	if index != "" {
		where["index"] = index
	}
	return create3191(t, c, content, where)
}

// copy3192 is manage_resource copy, whose files are removed after the test.
func copy3192(t *testing.T, c *client, args map[string]any) map[string]any {
	t.Helper()
	sent := map[string]any{"action": "copy"}
	maps.Copy(sent, args)
	out := c.call("manage_resource", sent)
	made := []any{out}
	if many, ok := out["applied"].([]any); ok {
		made = many
	}
	for _, m := range made {
		id := asString(asMap(m)["resource_id"])
		if id == "" {
			t.Fatalf("copying %v: %v", args, out)
		}
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	}
	return out
}

// policy3192 is a stored file's policy and whether somebody chose it.
func policy3192(t *testing.T, c *client, id string) (policy string, chosen bool) {
	t.Helper()
	status, row := c.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the resource: %d %v", status, row)
	}
	return asString(row["index_policy"]), row["index_policy_explicit"] == true
}

// TestIssue3192_ACopyKeepsTheFilesIndexing: one copy for each policy, named by
// reference and by address, reports the source's, and whether the policy was
// chosen or came from the rules is the source's too.
func TestIssue3192_ACopyKeepsTheFilesIndexing(t *testing.T) {
	c := connect(t)
	from, to := "acc-3192/from-"+unique1579(), "acc-3192/to-"+unique1579()
	for _, index := range []string{"none", "metadata", "full", ""} {
		src := create3192(t, c, from, index, "One month's export.")
		want := index
		if want == "" {
			want = "full"
		}
		for i, name := range []string{"mcp:resource:" + src.id, src.uri} {
			out := copy3192(t, c, map[string]any{"reference": name, "path": to, "filename": "copy-" + unique1579() + ".txt"})
			if out["index_policy"] != want {
				t.Errorf("a copy of a file under %q named as form %d reports %v", index, i, out["index_policy"])
			}
			if policy, chosen := policy3192(t, c, asString(out["resource_id"])); policy != want || chosen != (index != "") {
				t.Errorf("a copy of a file under %q is stored as %s, chosen %v", index, policy, chosen)
			}
		}
	}
}

// TestIssue3192_SeveralFilesKeepTheirOwn: files of each policy copied in one
// call, named by reference and address and by name in their folder, each keep
// their own.
func TestIssue3192_SeveralFilesKeepTheirOwn(t *testing.T) {
	c := connect(t)
	from := "acc-3192/many-" + unique1579()
	policies := []string{"none", "metadata", "full"}
	refs, names := make([]string, len(policies)), make([]string, len(policies))
	for i, index := range policies {
		f := create3192(t, c, from, index, "One month's export.")
		refs[i], names[i] = "mcp:resource:"+f.id, f.uri[strings.LastIndex(f.uri, "/")+1:]
		if i == 1 {
			refs[i] = f.uri
		}
	}
	for how, args := range map[string]map[string]any{
		"references": {"references": refs},
		"filenames":  {"folder": from, "filenames": names},
	} {
		args["path"] = "acc-3192/" + how + "-" + unique1579()
		applied := rows3187(t, copy3192(t, c, args), "applied")
		if len(applied) != len(policies) {
			t.Fatalf("by %s: %v", how, applied)
		}
		for i, a := range applied {
			if a["index_policy"] != policies[i] {
				t.Errorf("by %s, the copy of a file under %s reports %v", how, policies[i], a["index_policy"])
			}
			if policy, _ := policy3192(t, c, asString(a["resource_id"])); policy != policies[i] {
				t.Errorf("by %s, the copy of a file under %s is stored as %s", how, policies[i], policy)
			}
		}
	}
}

// TestIssue3192_AnIndexOnTheCallIsUsed: index full copies a none file as full.
func TestIssue3192_AnIndexOnTheCallIsUsed(t *testing.T) {
	c := connect(t)
	src := create3192(t, c, "acc-3192/said-"+unique1579(), "none", "One month's export.")
	out := copy3192(t, c, map[string]any{"reference": "mcp:resource:" + src.id, "path": "acc-3192/said-to-" + unique1579(), "index": "full"})
	if out["index_policy"] != "full" {
		t.Errorf("a copy with index full reports %v", out["index_policy"])
	}
}

// TestIssue3192_ACopyOntoAFileKeepsThatFiles: if_exists replace writes new
// content into the file that is there, whose policy stays.
func TestIssue3192_ACopyOntoAFileKeepsThatFiles(t *testing.T) {
	c := connect(t)
	src := create3192(t, c, "acc-3192/onto-"+unique1579(), "none", "The new month.")
	folder := "acc-3192/there-" + unique1579()
	there := create3192(t, c, folder, "metadata", "The old month.")
	out := copy3192(t, c, map[string]any{
		"reference": "mcp:resource:" + src.id, "path": folder, "filename": there.uri[strings.LastIndex(there.uri, "/")+1:], "if_exists": "replace",
	})
	if out["resource_id"] != there.id || out["index_policy"] != "metadata" {
		t.Errorf("a copy onto a file under metadata: %v", out)
	}
	if content, _ := read3191(c, there.uri); content != "The new month." {
		t.Errorf("the file that was there holds %q", content)
	}
}

// TestIssue3192_ARuleCapsTheCopy: the deployment caps capped/** at metadata,
// so a full file copied there is metadata, and index full on the call does not
// widen it.
func TestIssue3192_ARuleCapsTheCopy(t *testing.T) {
	c := connect(t)
	src := create3192(t, c, "acc-3192/open-"+unique1579(), "full", "One month's export.")
	for _, index := range []string{"", "full"} {
		args := map[string]any{"reference": "mcp:resource:" + src.id, "path": "capped/acc-3192-" + unique1579()}
		if index != "" {
			args["index"] = index
		}
		if out := copy3192(t, c, args); out["index_policy"] != "metadata" {
			t.Errorf("a copy with index %q into a capped folder reports %v", index, out["index_policy"])
		}
	}
}

// TestIssue3192_TheToolSaysWhatLeavingIndexOutDoes: the parameter's
// description names copy.
func TestIssue3192_TheToolSaysWhatLeavingIndexOutDoes(t *testing.T) {
	for _, tool := range connect(t).tools() {
		if tool.Name != "manage_resource" {
			continue
		}
		props := asMap(asMap(tool.InputSchema)["properties"])
		if said := asString(asMap(props["index"])["description"]); !strings.Contains(said, "copy") {
			t.Errorf("index says %q", said)
		}
		return
	}
	t.Fatal("manage_resource is not listed")
}

// matches3192 is how each hit of a search's answer matched, by its id.
func matches3192(t *testing.T, answer string) map[string]string {
	t.Helper()
	var out struct {
		Groups []struct {
			Hits []struct {
				Ref   string `json:"ref"`
				Match string `json:"match"`
			} `json:"hits"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(answer), &out); err != nil {
		t.Fatalf("reading the search's answer: %v: %s", err, answer)
	}
	matches := map[string]string{}
	for _, g := range out.Groups {
		for _, h := range g.Hits {
			matches[h.Ref] = h.Match
		}
	}
	return matches
}

// TestIssue3192_ASearchForTheContentsFindsNoCopy: a phrase only the contents
// hold finds the copy of a full file and neither the copy of a none file nor of
// a metadata one.
func TestIssue3192_ASearchForTheContentsFindsNoCopy(t *testing.T) {
	c := connectFor(t, 2*issue2111Indexed)
	phrase := "quorvex" + strings.Map(func(r rune) rune { return 'a' + (r - '0') }, unique1579())
	from, to := "acc-3192/search-"+unique1579(), "acc-3192/search-to-"+unique1579()
	ids := map[string]string{}
	for _, index := range []string{"none", "metadata", "full"} {
		src := create3192(t, c, from, index, "The "+phrase+" ledger closed in balance.")
		ids[index] = asString(copy3192(t, c, map[string]any{"reference": "mcp:resource:" + src.id, "path": to})["resource_id"])
	}
	// How it matched is asked, not its score: a source's scores are spread from
	// 1 for its best hit to 0 for its last, so of two files with the phrase the
	// second has 0 when nothing else is found (#3723).
	got := issue2111AwaitSearch(t, c, phrase, func(s string) bool { return matches3192(t, s)[ids["full"]] == knowledge.MatchText })
	// Ranked by meaning a search also lists near files without the phrase, so a
	// copy known by its title may be there.
	matches := matches3192(t, got)
	if _, there := matches[ids["none"]]; there || matches[ids["metadata"]] == knowledge.MatchText {
		t.Errorf("a copy whose contents are not searched was found by them: %v, of %v", matches, ids)
	}
	var withText []string
	rows, err := issue2111DB(t).Query(`SELECT id FROM resources WHERE path = $1 AND content_text <> ''`, to)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		withText = append(withText, id)
	}
	if err := rows.Err(); err != nil || !slices.Equal(withText, []string{ids["full"]}) {
		t.Errorf("contents were read of %v, %v; want the full copy's alone", withText, err)
	}
}
