//go:build integration

package acceptance

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3239: locate with context_lines answers each matching line
// once. Hits whose windows overlap or touch are one block of whole lines, its
// matching lines carrying the offset of every hit on them; limit counts
// blocks, and count stays the number of occurrences. An asset, a script, a
// prompt and a site folder answer alike, and a block never spans two files.
//
// Wire forms: manage_site locate takes command, site, path and find as JSON
// strings and context_lines, limit and offset as JSON numbers; patch takes
// edits as a JSON array of {find, replace} objects. manage_script and
// manage_prompt take command, name and find as JSON strings and context_lines
// and limit as JSON numbers; manage_script's scripts is a JSON array of {name}
// objects.

// line52of3239 holds two hits, lines 53 and 55 one each.
const line52of3239 = `    total = row["qty"] * row["price"] - row["qty"] * row["discount"]`

// script3239 is the ticket's example: 60 lines, hits on 52, 53 and 55.
func script3239() string {
	lines := []string{"def main():", `    """Totals one row."""`}
	for n := 3; n <= 60; n++ {
		lines = append(lines, fmt.Sprintf("    # note %d", n))
	}
	lines[2] = ""
	lines[58] = "    platform.result(total + a + b + c)"
	lines[50] = `    row = {"qty": 1, "price": 2, "discount": 1}`
	lines[51] = line52of3239
	lines[52] = `    a = row["qty"]`
	lines[53] = `    c = row["price"]`
	lines[54] = `    b = row["qty"] + 1`
	return strings.Join(lines, "\n") + "\n"
}

// block3239 is a block as "first-last" and its marked lines with their number
// of hits, as "52x2".
func block3239(m map[string]any) string {
	lines := listOf(m, "lines")
	if len(lines) == 0 {
		return "no lines"
	}
	marks := []string{}
	for _, l := range lines {
		if hits, _ := l["offsets"].([]any); len(hits) > 0 {
			marks = append(marks, fmt.Sprintf("%dx%d", asInt(l["number"]), len(hits)))
		}
	}
	return fmt.Sprintf("%d-%d %s", asInt(lines[0]["number"]), asInt(lines[len(lines)-1]["number"]), strings.Join(marks, ","))
}

func blocks3239(answer map[string]any) []string {
	out := []string{}
	for _, m := range listOf(answer, "matches") {
		out = append(out, block3239(m))
	}
	return out
}

func save3239(t *testing.T, c *client, content string) string {
	t.Helper()
	id := asString(c.call("save_asset", map[string]any{
		"name": "acc-3239-" + unique1579(), "content": content, "content_type": "text/plain", "description": "Acceptance #3239.",
	})["asset_id"])
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id
}

// want3239 is the example's one block.
const want3239 = "49-58 52x2,53x1,55x1"

func check3239(t *testing.T, on string, answer map[string]any) {
	t.Helper()
	if got := blocks3239(answer); !slices.Equal(got, []string{want3239}) || asInt(answer["count"]) != 4 {
		t.Errorf("%s: blocks %v count %v; want one block %s and count 4", on, got, answer["count"], want3239)
	}
	if answer["truncated"] == true {
		t.Errorf("%s: the whole answer is called truncated", on)
	}
}

func TestIssue3239_NearHitsAreOneBlockOnEveryKind(t *testing.T) {
	c := connect(t)
	src, find := script3239(), `row["qty"]`
	check3239(t, "asset", c.call("manage_asset", map[string]any{"action": "locate", "asset_id": save3239(t, c, src), "find": find, "context_lines": 3}))

	name := "acc-3239-" + unique1579()
	c.saveScript(map[string]any{"command": "create", "name": name, "source": src}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	check3239(t, "script", c.call("manage_script", map[string]any{"command": "locate", "name": name, "find": find, "context_lines": 3}))
	several := c.call("manage_script", map[string]any{"command": "locate", "scripts": []map[string]any{{"name": name}}, "find": find, "context_lines": 3})
	if rows := listOf(several, "scripts"); len(rows) != 1 {
		t.Errorf("several scripts: %.400s", asJSON(several))
	} else {
		check3239(t, "several scripts", rows[0])
	}
	if several["truncated"] == true {
		t.Errorf("several scripts: the whole answer is called truncated")
	}

	c.call("manage_prompt", map[string]any{"command": "create", "name": name, "display_name": "Acceptance 3239", "description": "Acceptance #3239.", "content": src})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_prompt", map[string]any{"command": "delete", "name": name}) })
	check3239(t, "prompt", c.call("manage_prompt", map[string]any{"command": "locate", "name": name, "find": find, "context_lines": 3}))
}

func TestIssue3239_FarHitsAreTheirOwnBlocksAndLimitCountsThem(t *testing.T) {
	c := connect(t)
	lines := make([]string, 60)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	lines[9], lines[29], lines[49] = "needle needle", "a needle", "the needle"
	id := save3239(t, c, strings.Join(lines, "\n"))
	locate := func(extra map[string]any) map[string]any {
		args := map[string]any{"action": "locate", "asset_id": id, "find": "needle", "context_lines": 2}
		for k, v := range extra {
			args[k] = v
		}
		return c.call("manage_asset", args)
	}
	if got := blocks3239(locate(nil)); !slices.Equal(got, []string{"8-12 10x2", "28-32 30x1", "48-52 50x1"}) {
		t.Errorf("hits 20 lines apart answered %v", got)
	}
	one := locate(map[string]any{"limit": 1})
	if got := blocks3239(one); !slices.Equal(got, []string{"8-12 10x2"}) || one["truncated"] != true || asInt(one["count"]) != 4 {
		t.Errorf("limit 1 answered %v truncated %v count %v", got, one["truncated"], one["count"])
	}
}

func TestIssue3239_AMarkedLineIsAPatchAnchor(t *testing.T) {
	c := connect(t)
	id := save3239(t, c, "alpha\nuse x and x\nbeta\nsame x\nsame x\n")
	found := c.call("manage_asset", map[string]any{"action": "locate", "asset_id": id, "find": "x", "context_lines": 0})
	if got := blocks3239(found); !slices.Equal(got, []string{"2-2 2x2", "4-5 4x1,5x1"}) {
		t.Fatalf("blocks %v", got)
	}
	whole := asString(listOf(listOf(found, "matches")[0], "lines")[0]["text"])
	c.call("manage_asset", map[string]any{"action": "patch", "asset_id": id, "edits": editOf(whole, "use y")})
	if got := asString(c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": id})["content"]); got != "alpha\nuse y\nbeta\nsame x\nsame x\n" {
		t.Errorf("after the patch: %q", got)
	}
	twice := asString(listOf(listOf(found, "matches")[1], "lines")[0]["text"])
	if msg := refused2588(t, c, map[string]any{"action": "patch", "asset_id": id, "edits": editOf(twice, "z")}); !strings.Contains(msg, "AMBIGUOUS") {
		t.Errorf("a line held twice as an anchor: %s", msg)
	}
}

// Every block of a site folder is answered once across its pages, in its own
// file, whatever the page size.
func TestIssue3239_ASiteFolderPagesByBlock(t *testing.T) {
	c := connect(t)
	s := newSite2518(t, c)
	body := "x\nx\n1\n2\n3\nx x\n1\n2\n3\nx\n"
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "3239", "files": []map[string]any{
		{"path": "a.txt", "content": body}, {"path": "b.txt", "content": body},
	}})
	got, offset := []string{}, 0
	for range 10 {
		out := c.call("manage_site", map[string]any{
			"command": "locate", "site": s.name, "find": "x", "context_lines": 0, "limit": 2, "offset": offset,
		})
		if asInt(out["count"]) != 10 {
			t.Errorf("count at offset %d is %v; want the 10 occurrences", offset, out["count"])
		}
		for _, f := range listOf(out, "files") {
			for _, b := range blocks3239(f) {
				got = append(got, asString(f["path"])+" "+b)
			}
		}
		if offset = asInt(out["next_offset"]); offset == 0 {
			break
		}
	}
	want := []string{
		"a.txt 1-2 1x1,2x1", "a.txt 6-6 6x2", "a.txt 10-10 10x1",
		"b.txt 1-2 1x1,2x1", "b.txt 6-6 6x2", "b.txt 10-10 10x1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the pages held\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// An asset and a site the caller cannot open give them no line of either. A
// script's source is every signed-in caller's to read (#1866), so a search over
// several scripts has none to withhold.
func TestIssue3239_ACallerWithNoAccessGetsNoLine(t *testing.T) {
	owner, other := connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	secret := "acc3239-" + unique1579()
	id := save3239(t, owner, "near "+secret+"\nx\n")
	site := "acc3239-" + unique1579()
	owner.call("manage_site", map[string]any{"command": "create", "name": site, "description": "Acceptance #3239"})
	t.Cleanup(func() { _, _, _ = connect(t).callRaw("manage_site", map[string]any{"command": "delete", "site": site}) })
	owner.call("manage_site", map[string]any{"command": "publish", "site": site, "note": "3239", "files": []map[string]any{
		{"path": "index.html", "content": "<p>near " + secret + "</p>\n<p>x</p>\n"},
	}})
	for ref, args := range map[string]map[string]any{
		id: {"action": "locate", "asset_id": id}, site: {"command": "locate", "site": site},
	} {
		args["find"], args["context_lines"] = "x", 5
		if mine := asJSON(owner.call(contentTool(args), args)); !strings.Contains(mine, secret) {
			t.Fatalf("%s: the owner's locate holds no planted line: %.300s", ref, mine)
		}
		res, text, err := other.callRaw(contentTool(args), args)
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError || strings.Contains(text+asJSON(res), secret) {
			t.Errorf("%s: a caller with no access was answered: %.300s", ref, text)
		}
	}
}
