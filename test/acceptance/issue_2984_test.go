//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2984: an update_description may change part of a
// description by anchored edits instead of resending it whole. One word is
// changed and the rest kept, rollback restores the previous description, an
// anchor that matches nothing refuses the apply and writes nothing, and the
// same holds on a column and on a glossary term.
//
// Wire forms: apply_knowledge takes action, entity_urn and changeset_id as
// strings, confirm as a JSON boolean, and changes as a JSON array of objects
// whose edits is an array of objects of find and replace strings, one form
// each, sent as literal tools/call params.

const base2984 = "Orders placed online, loaded daily from the shop."

// edit2984 is an update_description change of target by one anchored edit.
func edit2984(target, find, replace string) map[string]any {
	return map[string]any{"change_type": "update_description", "target": target, "edits": []any{map[string]any{"find": find, "replace": replace}}}
}

func TestIssue2984_AnAnchoredEditChangesOneWord(t *testing.T) {
	c := connect(t)
	ref := issue1920Dataset(t)
	for _, target := range []string{"", "column:amount"} {
		column := strings.TrimPrefix(target, "column:")
		issue1920Apply(t, c, ref.String(), issue1920Change("update_description", target, base2984))
		out := issue1920Apply(t, c, ref.String(), edit2984(target, "daily", "hourly"))
		if got := issue1920Aspects(t, c, ref, column)["description"]; got != strings.Replace(base2984, "daily", "hourly", 1) {
			t.Errorf("%q: after the edit the description is %v", target, got)
		}
		issue1920Rollback(t, c, out["changeset_id"].(string))
		if got := issue1920Aspects(t, c, ref, column)["description"]; got != base2984 {
			t.Errorf("%q: after the rollback the description is %v", target, got)
		}
	}
}

func TestIssue2984_AnAnchorThatMatchesNothingWritesNothing(t *testing.T) {
	c := connect(t)
	ref := issue1920Dataset(t)
	issue1920Apply(t, c, ref.String(), issue1920Change("update_description", "", base2984))
	res, text, err := c.callRaw("apply_knowledge", map[string]any{
		"action": "apply", "entity_urn": ref.String(), "confirm": true,
		"changes": []any{edit2984("", "weekly", "hourly")},
	})
	if err != nil || !res.IsError {
		t.Fatalf("an anchor that matches nothing was applied: %v %s", err, text)
	}
	if got := issue1920Aspects(t, c, ref, "")["description"]; got != base2984 {
		t.Errorf("the refused apply wrote %v", got)
	}
}

func TestIssue2984_AGlossaryTermTakesAnAnchoredEdit(t *testing.T) {
	c := connect(t)
	ref := issue1920Dataset(t)
	issue1920Apply(t, c, ref.String(), issue1920Change("add_glossary_term", "", "Issue 2984 Net Revenue "+unique1579()))
	terms, _ := issue1920Aspects(t, c, ref, "")["glossary_terms"].([]any)
	if len(terms) != 1 {
		t.Fatalf("no glossary term: %v", terms)
	}
	term := asString(terms[0])
	issue1920Apply(t, c, term, issue1920Change("update_description", "", "Revenue net of refunds, counted daily."))
	issue1920Apply(t, c, term, edit2984("", "daily", "hourly"))
	if got := text2892(issue1917Fetch(t, c, term)); !strings.Contains(got, "Revenue net of refunds, counted hourly.") {
		t.Errorf("the glossary term after the edit: %s", got)
	}
}
