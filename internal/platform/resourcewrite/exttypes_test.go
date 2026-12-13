package resourcewrite

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func TestExtensionTypes(t *testing.T) {
	got, err := ExtensionTypes(map[string]string{".SVG": "image/svg+xml", ".png": " Image/PNG ", ".yml": "application/yaml"})
	if err != nil {
		t.Fatalf("ExtensionTypes: %v", err)
	}
	if got[".svg"] != "image/svg+xml" || got[".png"] != "image/png" || got[".yml"] != "application/yaml" {
		t.Errorf("got %v", got)
	}

	if empty, err := ExtensionTypes(nil); err != nil || len(empty) != 0 {
		t.Errorf("nil map = %v, %v", empty, err)
	}

	refused := []map[string]string{
		{"svg": "image/svg+xml"},             // no dot
		{".a/b": "text/plain"},               // a path, not an extension
		{".svg": "   "},                      // not a type
		{".png": "image/svg+xml"},            // contradicts the extension
		{".txt": "text/html"},                // active under a passive name
		{".unknownext": "text/html"},         // active under an unknown one
		{".exe": "application/x-msdownload"}, // denied
		{".htm": "image/svg+xml"},            // active under another active's name
	}
	for _, m := range refused {
		if _, err := ExtensionTypes(m); !errors.Is(err, ErrExtractRefused) {
			t.Errorf("ExtensionTypes(%v) err = %v, want ErrExtractRefused", m, err)
		}
	}

	if got, err := ExtensionTypes(map[string]string{".unknownext": "text/plain"}); err != nil || got[".unknownext"] != "text/plain" {
		t.Errorf("a passive type under an unknown extension = %v, %v", got, err)
	}

	many := map[string]string{}
	for i := range maxExtensionTypes + 1 {
		many[fmt.Sprintf(".e%d", i)] = "text/plain"
	}
	if _, err := ExtensionTypes(many); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("too many = %v", err)
	}
}

func TestCopiedName(t *testing.T) {
	src := &resource.Resource{Filename: "report.pdf", OriginalFilename: "Report.pdf"}
	if got := copiedName("", src); got != "Report.pdf" {
		t.Errorf("no name given = %q, want the source's original", got)
	}
	if got := copiedName("New.pdf", src); got != "New.pdf" {
		t.Errorf("given = %q", got)
	}
}
