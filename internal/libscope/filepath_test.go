package libscope

import (
	"errors"
	"testing"
)

func TestFilePath(t *testing.T) {
	for raw, want := range map[string]string{"": "", " ": "", "/": "", " / ": "", " drafts ": "drafts", "a/b": "a/b", "//": "//", "/a": "/a"} {
		if got := FilePath(raw); got != want {
			t.Errorf("FilePath(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestCheckFilePath(t *testing.T) {
	refuses := func(string) error { return errors.New("no folder") }
	if CheckFilePath("", refuses) != nil {
		t.Error("the top level is refused")
	}
	if CheckFilePath("//", refuses) == nil {
		t.Error("a folder is not checked")
	}
}
