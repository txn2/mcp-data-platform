//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// open3263 creates n projects as c, several at a time, and answers their ids.
func open3263(t *testing.T, c *client, n int) []string {
	t.Helper()
	const workers = 8
	ids := make([]string, n)
	next := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range next {
				_, text, _ := c.callRaw("manage_project", map[string]any{
					"command": "create", "name": fmt.Sprintf("Batch %d %s", i, unique1579()), "description": "Acceptance #3263",
				})
				var made struct {
					ID string `json:"id"`
				}
				_ = json.Unmarshal([]byte(text), &made)
				ids[i] = made.ID
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
	t.Cleanup(func() {
		gone := make(chan string)
		var done sync.WaitGroup
		for range workers {
			done.Go(func() {
				for id := range gone {
					_, _, _ = c.callRaw("manage_project", map[string]any{"command": "delete", "project": id})
				}
			})
		}
		for _, id := range ids {
			if id != "" {
				gone <- id
			}
		}
		close(gone)
		done.Wait()
	})
	if slices.Contains(ids, "") {
		t.Fatal("a project was not created")
	}
	return ids
}

// TestIssue3263_ABatchOfFiftyAnswersInUnder300msWith500Projects: a 50-item
// work_create by a person who opens 500 projects.
func TestIssue3263_ABatchOfFiftyAnswersInUnder300msWith500Projects(t *testing.T) {
	c := connectAtFor(t, baseURL(), keyOwner2892, 10*time.Minute)
	ids := open3263(t, c, 500)
	took := []time.Duration{}
	for b := range 5 {
		items := make([]any, 0, 50)
		for n := range 50 {
			items = append(items, map[string]any{"title": fmt.Sprintf("Item %d-%d", b, n)})
		}
		start := time.Now()
		out := c.call("manage_project", map[string]any{"command": "work_create", "project": ids[0], "work_items": items})
		took = append(took, time.Since(start))
		results, _ := out["results"].([]any)
		if len(results) != 50 {
			t.Fatalf("the batch answered %d results, want 50", len(results))
		}
		for _, r := range results {
			if entry, _ := r.(map[string]any); entry["work_item"] == nil {
				t.Fatalf("an entry was not created: %v", r)
			}
		}
	}
	slices.Sort(took)
	t.Logf("50 items with 500 projects: %v", took)
	if median := took[len(took)/2]; median >= 300*time.Millisecond {
		t.Errorf("a batch of 50 took %v (median of %v), want under 300ms", median, took)
	}
}

// TestIssue3263_EachEntryIsStillCheckedAndRefusedAsItsOwnCall: a batch that
// names a project the caller cannot open, an item that is not there and a
// change that is refused answers each in the words its own call answers in,
// and applies the rest. work_items is sent as a list and as a string of JSON.
//
// Wire forms: work_items as an array and as a string holding the array.
func TestIssue3263_EachEntryIsStillCheckedAndRefusedAsItsOwnCall(t *testing.T) {
	owner, peer := connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	mine := project2892(t, peer, "Batch mine", "")
	hidden := project2892(t, owner, "Batch hidden", "")
	secret := reference3263(t, owner.call("manage_project", map[string]any{"command": "work_create", "project": hidden, "title": "Hidden item"}))
	own := reference3263(t, peer.call("manage_project", map[string]any{"command": "work_create", "project": mine, "title": "Own item"}))

	alone := func(args map[string]any) string {
		res, text, err := peer.callRaw("manage_project", args)
		if err != nil || !res.IsError {
			t.Fatalf("%v was not refused: %v %s", args, err, firstRunes(text, 300))
		}
		return refusal3263(text)
	}
	refusedAlone := []string{
		alone(map[string]any{"command": "work_update", "ref": secret, "state": "doing"}),
		alone(map[string]any{"command": "work_update", "ref": own, "state": "blocked"}),
	}
	entries := []any{
		map[string]any{"ref": secret, "state": "doing"},
		map[string]any{"ref": own, "state": "blocked"},
		map[string]any{"ref": own, "state": "doing"},
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range []any{entries, string(raw)} {
		out := peer.call("manage_project", map[string]any{"command": "work_update", "work_items": form})
		results, _ := out["results"].([]any)
		if len(results) != len(entries) {
			t.Fatalf("results: %v", out)
		}
		for i, want := range refusedAlone {
			entry, _ := results[i].(map[string]any)
			if got, _ := entry["error"].(string); got == "" || !strings.Contains(want, got) {
				t.Errorf("entry %d was refused with %q; its own call answers %q", i, got, want)
			}
		}
		last, _ := results[2].(map[string]any)
		if item, _ := last["work_item"].(map[string]any); item["state"] != "doing" {
			t.Errorf("the entry that may be made was not: %v", last)
		}
	}

	// A project the caller cannot open is refused on every entry of a create.
	refused := alone(map[string]any{"command": "work_create", "project": hidden, "title": "Not mine"})
	out := peer.call("manage_project", map[string]any{"command": "work_create", "project": hidden, "work_items": []any{map[string]any{"title": "Not mine"}, map[string]any{"title": "Nor this"}}})
	results, _ := out["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("results: %v", out)
	}
	for i, r := range results {
		entry, _ := r.(map[string]any)
		if got, _ := entry["error"].(string); got == "" || !strings.Contains(refused, got) {
			t.Errorf("entry %d of the create was refused with %q; its own call answers %q", i, got, refused)
		}
	}
}

// TestIssue3263_AMemberRemovedIsRefusedOnTheirNextCall: the projects a batch
// reads are not kept past it.
func TestIssue3263_AMemberRemovedIsRefusedOnTheirNextCall(t *testing.T) {
	owner, peer := connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	id := project2892(t, owner, "Batch removed", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})
	batch := map[string]any{"command": "work_create", "project": id, "work_items": []any{map[string]any{"title": "One"}, map[string]any{"title": "Two"}}}
	created := func() int {
		n := 0
		results, _ := peer.call("manage_project", batch)["results"].([]any)
		for _, r := range results {
			if entry, _ := r.(map[string]any); entry["work_item"] != nil {
				n++
			}
		}
		return n
	}
	if n := created(); n != 2 {
		t.Fatalf("a member created %d of 2 items", n)
	}
	owner.call("manage_project", map[string]any{"command": "remove_member", "project": id, "email": emailPeer2892})
	if n := created(); n != 0 {
		t.Errorf("a removed member created %d items on their next call", n)
	}
}

// reference3263 is the reference of the work item a call answered.
func reference3263(t *testing.T, out map[string]any) string {
	t.Helper()
	item, _ := out["work_item"].(map[string]any)
	ref, _ := item["reference"].(string)
	if ref == "" {
		t.Fatalf("no work item: %v", out)
	}
	return ref
}

// refusal3263 is the sentence a refused call's text carries.
func refusal3263(text string) string {
	var body map[string]any
	if json.Unmarshal([]byte(text), &body) == nil {
		if s, _ := body["error"].(string); s != "" {
			return s
		}
	}
	return text
}
