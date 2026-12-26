//go:build integration

package acceptance

import (
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What the criteria of the prompt pages share (#3426 to #3429, #3451).

const (
	promptsAPI      = "/api/v1/portal/prompts"
	adminPromptsAPI = "/api/v1/admin/prompts"
)

// promptMade makes a prompt of this person's through the portal and deletes it
// at the end.
func (c *client) promptMade(name, content string, more map[string]any) map[string]any {
	c.t.Helper()
	body := map[string]any{"name": name, "display_name": "Acceptance " + name, "content": content}
	for k, v := range more {
		body[k] = v
	}
	out := c.does(http.StatusOK, http.MethodPost, promptsAPI+"/create", "", body)
	c.promptGone(asString(out["id"]))
	return out
}

// promptGone deletes a prompt at the end, as an administrator: a prompt of the
// library is not its author's to delete.
func (c *client) promptGone(id string) {
	c.t.Helper()
	admin := connect(c.t)
	c.t.Cleanup(func() { admin.rest(http.MethodDelete, adminPromptsAPI+"/"+id, http.NoBody) })
}

// storeValue is the one value the prompts here ask for.
func storeValue() map[string]any {
	return map[string]any{"arguments": []any{map[string]any{"name": "store", "description": "Which store", "required": true}}}
}

// promptText is what an assistant gets for a prompt.
func (c *client) promptText(name string, values map[string]string) string {
	c.t.Helper()
	res, err := c.session.GetPrompt(c.ctx, &mcp.GetPromptParams{Name: name, Arguments: values})
	if err != nil {
		c.t.Fatalf("prompts/get %s: %v", name, err)
	}
	var b strings.Builder
	for _, m := range res.Messages {
		if text, ok := m.Content.(*mcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}
