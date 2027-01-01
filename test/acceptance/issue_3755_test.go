//go:build integration

package acceptance

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3755: a picture named in the text of a work item or an epic is
// drawn there, as it is in a comment, and a file attached to a comment is drawn
// or linked by its type and not by the ending of its name. What the page draws
// runs in a browser: ui/e2e/comments/pictures.spec.ts.
//
// Wire forms: text is a string on manage_project and on the portal's routes;
// attachments is an array of strings.

const drawn3755 = "the text's picture is drawn at its place, and nothing is asked of another host"

// at3755 is where an item of the project is in the portal.
func (w *work3259) at3755(thing map[string]any) string {
	return "/portal/projects/" + w.id + "/work/" + url.PathEscape(asString(thing["reference"]))
}

// TestIssue3755_APictureInTheTextIsDrawn: written by an agent into a work item
// and into an epic, and shown to a Member. The text also names a picture on
// another host, which nothing asks for.
func TestIssue3755_APictureInTheTextIsDrawn(t *testing.T) {
	w := newWork3259(t, "Pictures")
	w.member(t, emailPeer2892, "member")
	text := "Open it like this:\n\n![The till](" + w.picture3742(t) + ")\n\nThen count.\n\n![Elsewhere](https://pictures.example.com/till.png)"
	for what, thing := range map[string]map[string]any{
		"a work item": w.item(t, map[string]any{"title": "Order the tills", "text": text}),
		"an epic":     w.do(t, "epic_create", map[string]any{"title": "Open the shop", "text": text}),
	} {
		t.Run(what, func(t *testing.T) {
			if got := asString(w.get(t, w.peer, asString(thing["reference"]))["text"]); got != text {
				t.Fatalf("the text as read: %q", got)
			}
			browser3724(t, keyPeer2892, drawn3755, "COMMENTS_ITEM="+w.at3755(thing))
		})
	}
}

// TestIssue3755_WhoMayNotOpenTheFileReadsItsWords: the Lead names a file of
// their own; a Member reads the words, and the server refuses them the file.
func TestIssue3755_WhoMayNotOpenTheFileReadsItsWords(t *testing.T) {
	w := newWork3259(t, "A private picture")
	w.member(t, emailPeer2892, "member")
	made := w.lead.call("manage_resource", map[string]any{
		"action": "create", "filename": "own-" + unique1568() + ".png", "content_type": "image/png",
		"display_name": "The Lead's own", "description": "Only the Lead's", "content_base64": onePixelPNG,
	})
	id := asString(made["resource_id"])
	thing := w.item(t, map[string]any{"title": "Order the tills", "text": "See ![the drawer of the till](" + asString(made["reference"]) + ") first."})
	for _, rest := range []string{"", "/content"} {
		if status, out := w.peer.rest(http.MethodGet, "/api/v1/resources/"+id+rest, http.NoBody); status != http.StatusNotFound && status != http.StatusForbidden {
			t.Errorf("the Member asks for the Lead's own file%s: %d %v", rest, status, out)
		}
	}
	browser3724(t, keyPeer2892, "a picture the reader may not open is its words", "COMMENTS_ITEM="+w.at3755(thing))
}

// TestIssue3755_AnAttachedFileIsDrawnByItsType: a PNG whose name has no ending
// is drawn, and a PDF is a link.
func TestIssue3755_AnAttachedFileIsDrawnByItsType(t *testing.T) {
	w := newWork3259(t, "Attached")
	w.member(t, emailPeer2892, "member")
	thing := w.item(t, map[string]any{"title": "Order the tills"})
	page := asString(thing["id"])
	pixel, err := base64.StdEncoding.DecodeString(onePixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	status, plan := attach3595(t, w.lead, page, "plan.png", pixel, map[string]string{"display_name": "Shelf plan"})
	if status != http.StatusCreated {
		t.Fatalf("attaching the picture: %d %v", status, plan)
	}
	costs := attached3595(t, w.lead, page, "Costs.pdf", []byte(pdf3032))
	thread := say3596(t, w.lead, page, "Both", map[string]any{"attachments": []string{asString(plan["id"]), costs}})
	files := files3595(events3596(t, w.peer, thread)[0])
	if len(files) != 2 || files[0]["name"] != "Shelf plan" || !strings.HasPrefix(asString(files[0]["mime_type"]), "image/png") {
		t.Fatalf("the comment's files: %v", files)
	}
	browser3724(t, keyPeer2892, "an attached picture is drawn by its type, and a PDF is a link", "COMMENTS_ITEM="+w.at3755(thing))
}

// TestIssue3755_TheToolSaysHowAPictureIsPlaced: in the argument's description,
// which every client reads, and in help.
func TestIssue3755_TheToolSaysHowAPictureIsPlaced(t *testing.T) {
	c := connect(t)
	const how = "![name](mcp:resource:<id>)"
	for _, tool := range c.tools() {
		if tool.Name == "manage_project" {
			props := asMap(asMap(tool.InputSchema)["properties"])
			if said := asString(asMap(props["text"])["description"]); !strings.Contains(said, how) {
				t.Errorf("text says %q", said)
			}
		}
	}
	for _, command := range []string{"work_create", "work_update", "epic_create", "epic_update"} {
		help := c.call("manage_project", map[string]any{"command": "help", "about": command})
		if !strings.Contains(asJSON(help), "mcp:resource:") {
			t.Errorf("help about %s does not say it: %v", command, help)
		}
	}
}
