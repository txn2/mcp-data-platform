package knowledgebuiltin

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptexamples"
)

// customerWords are what a script says when the message it sends is for an
// application's customer: who it is to, or the words such a mail opens with.
var customerWords = regexp.MustCompile(`(?i)customer|buyer|shopper|subscriber|newsletter|thank(s| you)|your order|we have your`)

// defLine opens a function, and names the code notifyToCustomers reads as one.
var defLine = regexp.MustCompile(`(?m)^def \w+\(`)

// notifyToCustomers is each function in src that calls platform.notify and
// says the message is for a customer. A function is read whole: its docstring
// says who the message is to as often as its arguments do.
func notifyToCustomers(src string) []string {
	starts := defLine.FindAllStringIndex(src, -1)
	bounds := make([]int, 1, len(starts)+2) // the first starts at 0
	for _, s := range starts {
		bounds = append(bounds, s[0])
	}
	bounds = append(bounds, len(src))
	var out []string
	for i := range len(bounds) - 1 {
		body := src[bounds[i]:bounds[i+1]]
		if strings.Contains(body, "platform.notify(") && customerWords.MatchString(body) {
			out = append(out, strings.TrimSpace(body))
		}
	}
	return out
}

// pythonBlock is a fenced script on a page.
var pythonBlock = regexp.MustCompile("(?s)```(?:python|starlark|py)\\n(.*?)```")

// No page, built-in example or docs page teaches platform.notify for mail to
// an application's customers (#3576): notify reaches the people who use the
// platform, and a customer is mailed through the application's own email
// service connection.
func TestNoExampleMailsACustomerWithNotify(t *testing.T) {
	read := 0
	check := func(where, src string) {
		read++
		assert.Empty(t, notifyToCustomers(src), "%s sends a customer's message with platform.notify", where)
	}
	pages, err := Pages()
	require.NoError(t, err)
	for _, p := range pages {
		for _, m := range pythonBlock.FindAllStringSubmatch(p.Body, -1) {
			check(p.Slug, m[1])
		}
	}
	for _, e := range scriptexamples.All {
		check(e.Name, e.Source)
	}
	docs := os.DirFS(filepath.Join("..", "..", "..", "docs"))
	require.NoError(t, fs.WalkDir(docs, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
			return err
		}
		raw, err := fs.ReadFile(docs, path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		for _, m := range pythonBlock.FindAllStringSubmatch(string(raw), -1) {
			check(path, m[1])
		}
		return nil
	}))
	assert.Greater(t, read, 50, "the scripts of the pages, the examples and the docs were not all read")
}

func TestNotifyToCustomers(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want int
	}{
		"the buyer's address in data":   {"def confirm(e):\n    platform.notify(CHANNEL, \"Order 7\", data = {\"customer_email\": e})\n", 1},
		"a docstring that says thanks":  {"def main():\n    \"\"\"Thanks each sender.\"\"\"\n    platform.notify(channel = \"sales\", title = \"New\")\n", 1},
		"the team told of a submission": {"def main():\n    platform.notify(channel = \"sales\", title = \"New request from \" + values[\"email\"])\n", 0},
		"a customer mailed another way beside a team message": {
			"def mail(c):\n    platform.call(\"api_invoke_endpoint\", {\"body\": {\"to\": c[\"customer_email\"]}})\n\ndef tell():\n    platform.notify(\"ops\", \"Sent\")\n", 0,
		},
	} {
		t.Run(name, func(t *testing.T) { assert.Len(t, notifyToCustomers(tc.src), tc.want) })
	}
}
