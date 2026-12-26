package assetbulk

import (
	"encoding/json"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Reason is the sentence a refused single-asset call answered with, taken
// out of the {"error": ...} object a refusal carries it in.
func Reason(result *mcp.CallToolResult) string {
	for _, c := range result.Content {
		text, ok := c.(*mcp.TextContent)
		if !ok || strings.TrimSpace(text.Text) == "" {
			continue
		}
		var refusal struct {
			Error string `json:"error"`
		}
		if json.Unmarshal([]byte(text.Text), &refusal) == nil && refusal.Error != "" {
			return refusal.Error
		}
		return strings.TrimSpace(text.Text)
	}
	return "refused"
}
