package toollist

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Titles are what a person reads for the tools, by name.
type Titles map[string]string

// Of is the title of a tool, and its name in words when the server no longer
// has it.
func (t Titles) Of(name string) string {
	if title := t[name]; title != "" {
		return title
	}
	return inWords(name)
}

// Holding are the names of the tools whose title holds a word, in any letters.
func (t Titles) Holding(word string) []string {
	names := []string{}
	for name, title := range t {
		if strings.Contains(strings.ToLower(title), strings.ToLower(word)) {
			names = append(names, name)
		}
	}
	return names
}

// inWords writes old_tool as Old Tool, as formatToolName of the portal does.
// What ran under an address of its own, such as endpoint:orders, keeps it.
func inWords(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '_' })
	if strings.Contains(name, ":") || len(words) == 0 {
		return name
	}
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// Title is what a person reads for a tool.
func Title(t *mcp.Tool) string {
	switch {
	case t.Title != "":
		return t.Title
	case t.Annotations != nil && t.Annotations.Title != "":
		return t.Annotations.Title
	default:
		return t.Name
	}
}

// titlesKept is how long the titles are kept before the server is asked again.
// They change when a connected server does.
const titlesKept = 30 * time.Second

// Names keeps the titles of a server's tools.
type Names struct {
	Server *mcp.Server

	mu   sync.Mutex
	read time.Time
	kept Titles
}

// Titles are the titles now. With none to be had a page shows the names.
func (n *Names) Titles(ctx context.Context) Titles {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.Server == nil || (n.kept != nil && time.Since(n.read) < titlesKept) {
		return n.kept
	}
	tools, err := List(ctx, n.Server)
	if err != nil {
		slog.WarnContext(ctx, "reading the titles of the tools failed", "error", logsan.SanitizeForLog(err.Error()))
		return n.kept
	}
	n.kept, n.read = make(Titles, len(tools)), time.Now()
	for _, t := range tools {
		n.kept[t.Name] = Title(t)
	}
	return n.kept
}
