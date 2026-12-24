package ftsquery

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForPicksTheRuleByRanking(t *testing.T) {
	if got, want := For("$2", true), "plainto_tsquery('english', $2)"; got != want {
		t.Fatalf("For(hybrid) = %q, want %q", got, want)
	}
	if got, want := For("?", false), "replace(plainto_tsquery('english', ?)::text, ' & ', ' | ')::tsquery"; got != want {
		t.Fatalf("For(lexical) = %q, want %q", got, want)
	}
}

// Codes, names and addresses match as they are written.
func TestAllWordsAsWrittenDoesNotStem(t *testing.T) {
	if got, want := AllWordsAsWritten("$4"), "plainto_tsquery('simple', $4)"; got != want {
		t.Fatalf("AllWordsAsWritten = %q, want %q", got, want)
	}
}

// EachWord reads the words as data: a bound parameter whose lexemes are never
// made a tsquery, and no more of them than asked for.
func TestEachWordIsBoundedAndData(t *testing.T) {
	got := EachWord("$3", 7)
	for _, want := range []string{"to_tsvector('english', $3::text)", "ORDER BY positions[1]", "LIMIT 7"} {
		if !strings.Contains(got, want) {
			t.Errorf("EachWord lacks %q: %s", want, got)
		}
	}
	if strings.Contains(got, "tsquery") {
		t.Errorf("EachWord reads a word as tsquery syntax: %s", got)
	}
}

// TestEverySearchBuildsItsQueryHere is the gate behind "one rule" (#2838): a
// search that spells plainto_tsquery itself is how nine searches came to
// require every word of an agent's sentence. The session search spells the
// any-word form out in one constant the statement gate prepares, and its own
// test holds it to AnyWord.
func TestEverySearchBuildsItsQueryHere(t *testing.T) {
	root := filepath.Join("..", "..")
	allowed := map[string]bool{
		filepath.Join("internal", "ftsquery", "ftsquery.go"):              true,
		filepath.Join("internal", "platform", "sessionview", "search.go"): true,
	}
	var offenders []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "ui", "build":
				return filepath.SkipDir
			}
			if rel == filepath.Join("test", "load") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || allowed[rel] {
			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // a file of this repository
		if err != nil {
			return fmt.Errorf("reading %s: %w", rel, err)
		}
		if strings.Contains(string(data), "plainto_tsquery") {
			offenders = append(offenders, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("these files build a tsquery with plainto_tsquery instead of ftsquery.AllWords/AnyWord/For: %v", offenders)
	}
}

// TestPrefixes_ReadsTypedTextAsWords holds #3251: every word becomes a
// prefix, a one-letter word stays whole, and no character the caller types
// is tsquery syntax.
func TestPrefixes_ReadsTypedTextAsWords(t *testing.T) {
	cases := map[string]string{
		"quart":                   "quart:*",
		"Revenue  quart":          "revenue:* & quart:*",
		`"quart" : * & | margin!`: "quart:* & margin:*",
		"a quart":                 "a & quart:*",
		"ACME-2041":               "acme:* & 2041:*",
		"Café":                    "café:*",
		`' : * & | ! ( ) <-> \`:   "",
		"":                        "",
		"o'brien's":               "o & brien:* & s",
	}
	for in, want := range cases {
		if got := Prefixes(in); got != want {
			t.Errorf("Prefixes(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("word ", 40)
	if got := Prefixes(long); len(got) != len("word:*")*32+len(" & ")*31 {
		t.Errorf("Prefixes read more than %d words: %q", maxPrefixWords, got)
	}
	for _, part := range []string{"to_tsquery('english', w)", "to_tsquery('simple', w)", "unnest(string_to_array($3::text, ' & '))"} {
		if !strings.Contains(PrefixQuery("$3"), part) {
			t.Errorf("PrefixQuery does not read %q: %s", part, PrefixQuery("$3"))
		}
	}
}
