//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3200: locate finds a text across named scripts or an
// application's, patch changes several scripts in one call that saves all of
// them or none, a dry run says what each save would, and each version's
// history says which other scripts the same change saved. Never: a call
// changes a script its caller could not patch alone, tells them of one they
// cannot see, or saves some of the scripts and not the rest.
//
// Wire forms: names is sent as a JSON array and as a string of one, scripts as
// a JSON array of objects and as a string of one, edits as a JSON array of
// objects, application, change_summary, owner_email and find as JSON strings,
// dry_run and user_agreed as JSON booleans and limit as a JSON number, sent as
// literal tools/call params.

const orders3200 = "sales.orders"

// source3200 is a script that publishes the table it reads.
func source3200(table string) string {
	return fmt.Sprintf(`def main():
    """Publishes the table it reads."""
    platform.result({"table": "%s", "kind": "count"})

def test_publishes():
    """The kind is published."""
    main()
    assert.eq(testing.outputs().result["kind"], "count")
`, table)
}

// pinned3200 is a script of the same table whose test fails once it moves.
func pinned3200() string {
	return source3200(orders3200) + `
def test_reads_the_first_table():
    """The table is the first one."""
    main()
    assert.eq(testing.outputs().result["table"], "sales" + ".orders")
`
}

// scripts3200 saves one script of c's for each source and answers their names.
func scripts3200(t *testing.T, c *client, sources ...string) []string {
	t.Helper()
	stem := "acc-3200-" + unique1579()
	names := make([]string, 0, len(sources))
	for i, source := range sources {
		name := fmt.Sprintf("%s-%d", stem, i)
		out := c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #3200.", "source": source})
		if out["status"] != "created" {
			t.Fatalf("%s was not saved: %v", name, out)
		}
		t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
		names = append(names, name)
	}
	return names
}

// moves3200 is the edit that moves a script to the new table, its test too.
func moves3200(to string) []any {
	return []any{map[string]any{"op": "replace", "find": orders3200, "replace": to, "occurrence": "all"}}
}

func (c *client) patch3200(args map[string]any) map[string]any {
	c.t.Helper()
	sent := map[string]any{"command": "patch"}
	for k, v := range args {
		sent[k] = v
	}
	return c.call("manage_script", sent)
}

// refused3200 is the text a manage_script call is refused with.
func (c *client) refused3200(args map[string]any) string {
	c.t.Helper()
	res, text, err := c.callRaw("manage_script", args)
	if err != nil {
		c.t.Fatal(err)
	}
	if !res.IsError {
		c.t.Fatalf("not refused: %s", text)
	}
	return text
}

// at3200 fails the test unless every script is at version.
func (c *client) at3200(names []string, version float64, when string) {
	c.t.Helper()
	for _, name := range names {
		if v, _ := c.saved2919(name); v != version {
			c.t.Fatalf("%s left %s at version %v, want %v", when, name, v, version)
		}
	}
}

func named3200(rows []map[string]any) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, fmt.Sprint(row["name"]))
	}
	slices.Sort(out)
	return out
}

func TestIssue3200_LocateFindsATextAcrossAnApplicationAndNamedScripts(t *testing.T) {
	c := connect(t)
	names := scripts3200(t, c,
		source3200(orders3200), source3200("sales.returns"), source3200("sales.stock"), source3200(orders3200))
	app := "acc3200-" + unique1579()
	c.call("manage_application", map[string]any{"command": "create", "name": app, "description": "Acceptance #3200."})
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_application", map[string]any{"command": "delete", "application": app})
	})
	for _, name := range names {
		id := fmt.Sprint(c.call("manage_script", map[string]any{"command": "get", "name": name})["id"])
		c.call("manage_application", map[string]any{"command": "add_part", "application": app, "kind": "script", "part_id": id})
	}

	want := []string{names[0], names[3]}
	for form, scope := range map[string]map[string]any{
		"an application":      {"application": app},
		"names as an array":   {"names": names},
		"names as a string":   {"names": asJSON(names)},
		"scripts as an array": {"scripts": []any{map[string]any{"name": names[0]}, map[string]any{"name": names[1]}, map[string]any{"name": names[3]}}},
	} {
		scope["command"], scope["find"] = "locate", orders3200
		found := c.call("manage_script", scope)
		rows := listOf(found, "scripts")
		if got := named3200(rows); !slices.Equal(got, want) {
			t.Fatalf("%s: found %v, want %v: %v", form, got, want, found)
		}
		if found["total"] != float64(2) || found["truncated"] != false {
			t.Errorf("%s: total %v, truncated %v", form, found["total"], found["truncated"])
		}
		for _, row := range rows {
			if matches := listOf(row, "matches"); len(matches) != 1 || !strings.Contains(asJSON(matches), orders3200) || row["version"] != float64(1) {
				t.Errorf("%s: %v", form, row)
			}
		}
	}

	// The limit holds over the whole call, and the total is still the total.
	cut := c.call("manage_script", map[string]any{"command": "locate", "names": names, "find": orders3200, "limit": 1})
	shown := 0
	for _, row := range listOf(cut, "scripts") {
		shown += len(listOf(row, "matches"))
	}
	if shown != 1 || cut["total"] != float64(2) || cut["truncated"] != true {
		t.Errorf("a limit of 1 showed %d of %v, truncated %v", shown, cut["total"], cut["truncated"])
	}
}

func TestIssue3200_OnePatchSavesEveryScriptWithOneSummary(t *testing.T) {
	c := connect(t)
	names := scripts3200(t, c, source3200(orders3200), source3200(orders3200), source3200(orders3200))
	const summary = "Reads the orders from the new table."

	each := func(find, with string) []any {
		out := make([]any, 0, len(names))
		for _, name := range names {
			out = append(out, map[string]any{"name": name, "edits": []any{edit2919(find, with)}})
		}
		return out
	}
	for i, step := range []struct {
		form string
		args map[string]any
	}{
		{"names as an array", map[string]any{"names": names, "edits": moves3200("sales.orders_v2")}},
		{"names as a string", map[string]any{"names": asJSON(names), "edits": []any{edit2919("orders_v2", "orders_v3")}}},
		{"scripts as an array", map[string]any{"scripts": each("orders_v3", "orders_v4")}},
		{"scripts as a string", map[string]any{"scripts": asJSON(each("orders_v4", "orders_v5"))}},
	} {
		version := float64(i + 2)
		step.args["change_summary"], step.args["user_agreed"] = summary, true
		out := c.patch3200(step.args)
		rows := listOf(out, "scripts")
		if out["status"] != "updated" || !slices.Equal(named3200(rows), names) {
			t.Fatalf("%s: %v", step.form, out)
		}
		for _, row := range rows {
			if row["version"] != version || !strings.Contains(fmt.Sprint(row["diff"]), "orders_v") {
				t.Errorf("%s: %v", step.form, row)
			}
		}
		c.at3200(names, version, step.form)
	}

	// Each version carries the summary, and names every script of its change:
	// to the tool and to a reader of the portal who owns none of them.
	reader := connectAs(t, devPeerAPIKey)
	for _, name := range names {
		got := c.call("manage_script", map[string]any{"command": "get", "name": name})
		_, history := reader.rest(http.MethodGet, "/api/v1/portal/scripts/"+fmt.Sprint(got["id"])+"/versions", http.NoBody)
		for surface, rows := range map[string][]map[string]any{
			"the tool":   listOf(c.call("manage_script", map[string]any{"command": "versions", "name": name}), "versions"),
			"the portal": listOf(history, "data"),
		} {
			if len(rows) != 5 {
				t.Fatalf("%s: %s has %d versions, want 5", surface, name, len(rows))
			}
			for _, row := range rows[:4] {
				together, _ := row["saved_together"].(map[string]any)
				scripts := listOf(together, "scripts")
				if row["change_summary"] != summary || !slices.Equal(named3200(scripts), names) || together["others"] != float64(0) {
					t.Errorf("%s: version %v of %s: summary %v, saved together %v", surface, row["version"], name, row["change_summary"], together)
				}
				for _, s := range scripts {
					if s["version"] != row["version"] || s["id"] == "" {
						t.Errorf("%s: the other script's version: %v", surface, s)
					}
				}
			}
			if rows[4]["saved_together"] != nil {
				t.Errorf("%s: a version saved alone says it was saved with others: %v", surface, rows[4])
			}
		}
	}

	// One of the three is deleted: it is counted, and not named.
	c.call("manage_script", map[string]any{"command": "delete", "name": names[2]})
	history := listOf(c.call("manage_script", map[string]any{"command": "versions", "name": names[0]}), "versions")
	together, _ := history[0]["saved_together"].(map[string]any)
	if together["others"] != float64(1) || !slices.Equal(named3200(listOf(together, "scripts")), names[:2]) || strings.Contains(asJSON(together), names[2]) {
		t.Errorf("after a delete, the history says %v", together)
	}
}

// TestIssue3200_OneRefusedScriptSavesNone: one script's test fails, another
// call's edit is in only two of the three, and neither saves any of them.
func TestIssue3200_OneRefusedScriptSavesNone(t *testing.T) {
	c := connect(t)
	names := scripts3200(t, c, source3200(orders3200), pinned3200(), source3200(orders3200))
	out := c.patch3200(map[string]any{"names": names, "edits": moves3200("sales.orders_v2")})
	if out["status"] != "invalid" || out["ok"] != false || !strings.Contains(fmt.Sprint(out["message"]), names[1]) {
		t.Fatalf("a failing test did not refuse the call: %v", out)
	}
	for _, row := range listOf(out, "scripts") {
		refused := row["name"] == names[1]
		if row["ok"] != !refused || strings.Contains(asJSON(row["save_refusal"]), "test_reads_the_first_table") != refused {
			t.Errorf("the report of %v: ok %v, %v", row["name"], row["ok"], row["save_refusal"])
		}
	}
	c.at3200(names, 1, "a call with a failing test")

	// Two of the scripts would save, and the third has nothing to edit.
	names = append(names[:1:1], scripts3200(t, c, source3200("sales.returns"), source3200(orders3200))...)
	out = c.patch3200(map[string]any{"names": names, "edits": moves3200("sales.orders_v2")})
	if out["ok"] != false || !strings.Contains(asJSON(listOf(out, "scripts")), "PATCH_NO_MATCH") {
		t.Fatalf("an edit absent from one script did not refuse the call: %v", out)
	}
	c.at3200(names, 1, "a call whose edit one script does not hold")
	for _, name := range names {
		if got := c.call("manage_script", map[string]any{"command": "get", "name": name}); got["pending_change"] != nil {
			t.Errorf("the refused call left %s a pending change", name)
		}
	}
}

func TestIssue3200_ADryRunReportsEveryScriptAndSavesNothing(t *testing.T) {
	c := connect(t)
	names := scripts3200(t, c, source3200(orders3200), pinned3200())
	out := c.patch3200(map[string]any{"names": names, "edits": moves3200("sales.orders_v2"), "dry_run": true})
	rows := listOf(out, "scripts")
	if out["dry_run"] != true || out["ok"] != false || len(rows) != 2 {
		t.Fatalf("the dry run: %v", out)
	}
	for _, row := range rows {
		if row["ok"] != (row["name"] == names[0]) || !strings.Contains(fmt.Sprint(row["diff"]), "+") || row["tests"] == nil {
			t.Errorf("the dry run of %v does not say its diff, its tests and whether it would save: %v", row["name"], row)
		}
	}
	good := c.patch3200(map[string]any{"names": names[:1], "edits": moves3200("sales.orders_v2"), "dry_run": true})
	if good["ok"] != true {
		t.Errorf("a dry run of a script that would save: %v", good)
	}
	c.at3200(names, 1, "a dry run")
}

// TestIssue3200_AnotherPersonsScriptRefusesTheCall: naming someone else's
// script beside one's own gives no right over it, by name, by owner or by
// reference, and one the caller cannot see answers as one nobody has.
func TestIssue3200_AnotherPersonsScriptRefusesTheCall(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	mine := scripts3200(t, owner, source3200(orders3200), source3200(orders3200))
	theirs := scripts3200(t, peer, source3200(orders3200))[0]
	id := fmt.Sprint(peer.call("manage_script", map[string]any{"command": "get", "name": theirs})["id"])
	edits := moves3200("sales.orders_v2")
	each := func(entry map[string]any) []any {
		entry["edits"] = edits
		return []any{map[string]any{"name": mine[0], "edits": edits}, entry}
	}
	for form, args := range map[string]map[string]any{
		"by name":      {"names": append(slices.Clone(mine), theirs), "edits": edits},
		"by reference": {"names": append(slices.Clone(mine), "mcp:script:"+id), "edits": edits},
		"by owner":     {"scripts": each(map[string]any{"name": theirs, "owner_email": devPeerEmailAddr})},
		"in a dry run": {"names": append(slices.Clone(mine), theirs), "edits": edits, "dry_run": true},
	} {
		args["command"] = "patch"
		if text := owner.refused3200(args); !strings.Contains(text, theirs) {
			t.Errorf("%s: the refusal does not name the script: %s", form, text)
		}
		owner.at3200(mine, 1, form)
		peer.at3200([]string{theirs}, 1, form)
	}

	// A script being written is its author's alone until it is saved. Naming it
	// says what naming nothing says.
	hidden := "acc-3200-hidden-" + unique1579()
	if out := peer.call("manage_script", map[string]any{"command": "create", "name": hidden, "source": pinned3200() + "\ndef test_never():\n    assert.eq(1, 2)\n"}); out["status"] == "created" {
		t.Fatalf("the script was saved: %v", out)
	}
	nobody := "acc-3200-nobody-" + unique1579()
	for _, command := range []string{"patch", "locate"} {
		said := func(name string) string {
			args := map[string]any{"command": command, "names": append(slices.Clone(mine), name)}
			if command == "patch" {
				args["edits"] = edits
			} else {
				args["find"] = orders3200
			}
			return strings.ReplaceAll(owner.refused3200(args), name, "NAME")
		}
		if a, b := said(hidden), said(nobody); a != b || !strings.Contains(a, "not found") {
			t.Errorf("%s says a script one cannot see exists: %q, and of one nobody has: %q", command, a, b)
		}
	}
	owner.at3200(mine, 1, "a call naming a script nobody has")
}

// TestIssue3200_CallsThatOverlapDoNotMix: two calls over a script in common are
// sent at once, round after round. Every script ends at a version the call that
// was answered with success reported, holding that call's text.
func TestIssue3200_CallsThatOverlapDoNotMix(t *testing.T) {
	c := connect(t)
	names := scripts3200(t, c, source3200(orders3200), source3200(orders3200), source3200(orders3200))
	sets := [][]string{{names[0], names[1]}, {names[2], names[1]}}
	calls := []*client{connect(t), connect(t)}
	at := map[string]float64{names[0]: 1, names[1]: 1, names[2]: 1}
	for round := range 5 {
		texts := make([]string, len(sets))
		saved := make([]bool, len(sets))
		var both sync.WaitGroup
		for i, set := range sets {
			both.Go(func() {
				res, text, err := calls[i].callRaw("manage_script", map[string]any{
					"command": "patch", "names": set,
					"edits": []any{map[string]any{"op": "replace", "pattern": `"table": "[^"]*"`, "replace": fmt.Sprintf(`"table": "round%d_call%d"`, round, i)}},
				})
				texts[i], saved[i] = text, err == nil && !res.IsError && strings.Contains(text, `"updated"`)
			})
		}
		both.Wait()
		if !saved[0] && !saved[1] {
			t.Fatalf("round %d: neither call saved: %q, %q", round, texts[0], texts[1])
		}
		for i, set := range sets {
			if !saved[i] && !strings.Contains(texts[i], names[1]) {
				t.Errorf("round %d: the refused call does not name the script that changed: %s", round, texts[i])
			}
			for _, name := range set {
				if saved[i] {
					at[name]++
				}
			}
		}
		for i, set := range sets {
			for _, name := range set {
				version, source := c.saved2919(name)
				if version != at[name] {
					t.Fatalf("round %d: %s is at version %v, and the calls that saved left it at %v: %q, %q", round, name, version, at[name], texts[0], texts[1])
				}
				if saved[i] && name != names[1] && !strings.Contains(source, fmt.Sprintf("round%d_call%d", round, i)) {
					t.Errorf("round %d: %s does not hold the text of the call that saved it: %s", round, name, source)
				}
			}
		}
	}
}

func TestIssue3200_ACallIsBounded(t *testing.T) {
	c := connect(t)
	name := scripts3200(t, c, source3200(orders3200))[0]
	many := make([]string, 0, 21)
	for i := range 21 {
		many = append(many, fmt.Sprintf("%s-%d", name, i))
	}
	edits := moves3200("sales.orders_v2")
	for reason, args := range map[string]map[string]any{
		"at most 20":               {"command": "patch", "names": many, "edits": edits},
		"at most 20 ":              {"command": "locate", "names": many, "find": orders3200},
		"names " + name + " twice": {"command": "patch", "names": []string{name, name}, "edits": edits},
		"names or scripts":         {"command": "patch", "names": []string{name}, "scripts": []any{map[string]any{"name": name, "edits": edits}}},
	} {
		if text := c.refused3200(args); !strings.Contains(text, strings.TrimSpace(reason)) {
			t.Errorf("the refusal does not say %q: %s", reason, text)
		}
	}
	c.at3200([]string{name}, 1, "a refused call")
}
