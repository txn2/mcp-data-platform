//go:build integration

package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// Acceptance for #3724: the box for a comment on a work item and an epic is open
// before anything is typed, and the reply box of the feedback panel opens when
// it is given the focus. The cases run in a browser: ui/e2e/comments. The empty
// box beside its approved picture is ui/e2e/approved.
//
// Wire forms: the page sends a comment as the portal's routes take it, with the
// ids of the files as an array of strings and an empty body.

// browser3724 runs one case of ui/e2e/comments with key.
func browser3724(t *testing.T, key, grep string, extra ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/comments/playwright.config.ts", "--grep", regexp.QuoteMeta(grep)+"$")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "COMMENTS_BASE_URL="+baseURL(), "PORTAL_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// pages3724 is a project with the peer as a Member, and where its work item and
// epic are in the portal.
func pages3724(t *testing.T) (w *work3259, env []string) {
	t.Helper()
	w = newWork3259(t, "Comments")
	w.member(t, emailPeer2892, "member")
	things := w.things3596(t, "Order the tills")
	at := func(what string) string {
		return "/portal/projects/" + w.id + "/work/" + asString(things[what]["reference"])
	}
	return w, []string{"COMMENTS_ITEM=" + at("a work item"), "COMMENTS_EPIC=" + at("an epic"), "COMMENTS_PAGE=" + asString(things["a work item"]["id"])}
}

func TestIssue3724_TheBoxIsOpenBeforeAnythingIsTyped(t *testing.T) {
	_, env := pages3724(t)
	for _, what := range []string{"a work item", "an epic"} {
		t.Run(what, func(t *testing.T) {
			browser3724(t, keyPeer2892, "the box is open before anything is typed, on "+what, env...)
		})
	}
}

func TestIssue3724_AFileIsSentWithoutAText(t *testing.T) {
	_, env := pages3724(t)
	browser3724(t, keyPeer2892, "a file is attached and sent without a text", env...)
}

func TestIssue3724_TheReplyBoxInThePanelOpensWithTheFocus(t *testing.T) {
	admin := connect(t)
	asset, marker := longestLabels2580(t, admin)
	browser3724(t, devAPIKey(), "the reply box in the feedback panel opens when it is given the focus", "COMMENTS_ASSET=/portal/assets/"+asset, "COMMENTS_MARKER="+marker)
}
